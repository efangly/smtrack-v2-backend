package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Archive is the bulk SQL of archiving. COPY needs pgx itself, taken from the
// same pool GORM uses. Column names only ever come from the domain's lists.
type Archive struct{ db *gorm.DB }

var _ ports.ArchiveDB = Archive{}

func NewArchive(db *gorm.DB) Archive { return Archive{db} }

// conn lends one connection of the pool.
func (a Archive) conn(ctx context.Context, fn func(*pgx.Conn) error) error {
	pool, err := a.db.DB()
	if err != nil {
		return err
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driver any) error {
		c, ok := driver.(*stdlib.Conn)
		if !ok {
			return errors.New("the database driver is not pgx")
		}
		return fn(c.Conn())
	})
}

func (a Archive) tx(ctx context.Context, options pgx.TxOptions, fn func(pgx.Tx) error) error {
	return a.conn(ctx, func(c *pgx.Conn) error { return pgx.BeginTxFunc(ctx, c, options, fn) })
}

func quoted(columns []string, prefix string) string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = prefix + `"` + c + `"`
	}
	return strings.Join(out, ", ")
}

func ident(name string) string { return `"` + name + `"` }

// literal is for COPY, which takes no parameters.
func literal(t time.Time) string { return "'" + t.UTC().Format("2006-01-02T15:04:05.000Z") + "'" }

func inMonth(t domain.ArchiveTable, from, to time.Time) string {
	col := ident(t.TimeColumn)
	return col + " >= " + literal(from) + " AND " + col + " < " + literal(to)
}

func (a Archive) count(ctx context.Context, query string, args ...any) (int, error) {
	var n int64
	err := a.db.WithContext(ctx).Raw(query, args...).Row().Scan(&n)
	return int(n), err
}

func (a Archive) CountRows(ctx context.Context, t domain.ArchiveTable, from, to time.Time) (int, error) {
	return a.count(ctx, "SELECT count(*) FROM "+ident(t.Name)+" WHERE "+inMonth(t, from, to))
}

func (a Archive) CountLate(ctx context.Context, t domain.ArchiveTable, from, to, since time.Time) (int, error) {
	return a.count(ctx, "SELECT count(*) FROM "+ident(t.Name)+" WHERE "+inMonth(t, from, to)+` AND "create_at" > `+literal(since))
}

func (a Archive) FirstTime(ctx context.Context, t domain.ArchiveTable) (*time.Time, error) {
	var first sql.NullTime
	err := a.db.WithContext(ctx).Raw("SELECT min(" + ident(t.TimeColumn) + ") FROM " + ident(t.Name)).Row().Scan(&first)
	if err != nil || !first.Valid {
		return nil, err
	}
	return &first.Time, nil
}

func (a Archive) DropChunks(ctx context.Context, t domain.ArchiveTable, olderThan time.Time) (int, error) {
	// Table names come from the domain's fixed list.
	return a.count(ctx, "SELECT count(*) FROM drop_chunks('"+ident(t.Name)+"'::regclass, older_than => "+literal(olderThan)+"::timestamp)")
}

func copyIn(ctx context.Context, tx pgx.Tx, table string, columns []string, csv io.Reader) (int, error) {
	tag, err := tx.Conn().PgConn().CopyFrom(ctx, csv,
		"COPY "+ident(table)+" ("+quoted(columns, "")+") FROM STDIN WITH (FORMAT csv, HEADER)")
	return int(tag.RowsAffected()), err
}

func copyOut(ctx context.Context, c *pgx.Conn, query string, w io.Writer) error {
	_, err := c.PgConn().CopyTo(ctx, w, "COPY ("+query+") TO STDOUT WITH (FORMAT csv, HEADER)")
	return err
}

func (a Archive) ExportCSV(ctx context.Context, e ports.Export, w io.Writer) (int, error) {
	t := e.Table
	columns := quoted(t.Columns, "")
	where := inMonth(t, e.From, e.To)
	order := quoted(t.OrderBy, "")
	if e.Previous == nil {
		return -1, a.conn(ctx, func(c *pgx.Conn) error {
			return copyOut(ctx, c, "SELECT "+columns+" FROM "+ident(t.Name)+" WHERE "+where+" ORDER BY "+order, w)
		})
	}

	// One snapshot for counting and writing, or late arrivals would not match.
	expected := 0
	err := a.tx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE "_merge_tmp" (LIKE `+ident(t.Name)+` INCLUDING DEFAULTS) ON COMMIT DROP`); err != nil {
			return err
		}
		if _, err := copyIn(ctx, tx, "_merge_tmp", e.PreviousColumns, e.Previous); err != nil {
			return err
		}
		// The database's row is the newer one.
		merged := `SELECT DISTINCT ON ("id") ` + columns + ` FROM (
			SELECT 1 AS "_pri", ` + columns + ` FROM ` + ident(t.Name) + ` WHERE ` + where + `
			UNION ALL
			SELECT 2 AS "_pri", ` + columns + ` FROM "_merge_tmp" WHERE ` + where + `
		) u ORDER BY "id", "_pri"`
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM ("+merged+") m").Scan(&expected); err != nil {
			return err
		}
		return copyOut(ctx, tx.Conn(), "SELECT "+columns+" FROM ("+merged+") m ORDER BY "+order, w)
	})
	return expected, err
}

func (a Archive) RestoreMonth(ctx context.Context, columns []string, csv io.Reader, check func(int) error, record domain.ArchiveRestore) (int, error) {
	rows := 0
	err := a.tx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var err error
		if rows, err = copyIn(ctx, tx, "log_day_archive", columns, csv); err != nil {
			return err
		}
		if err := check(rows); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO "archive_restore" ("month", "row_count", "object_key") VALUES ($1, $2, $3)`,
			record.Month, rows, record.ObjectKey)
		return err
	})
	return rows, TranslateError(err)
}

func (a Archive) DeleteArchived(ctx context.Context, from, to time.Time) (int, error) {
	res := a.db.WithContext(ctx).Exec(`DELETE FROM "log_day_archive" WHERE "send_time" >= ? AND "send_time" < ?`, from, to)
	return int(res.RowsAffected), res.Error
}

func (a Archive) RestoreDevice(ctx context.Context, deviceID string, columns []string, csv io.Reader) (int, error) {
	all := domain.LogDayColumns
	insert, selected := quoted(all, ""), quoted(all, "t.")
	source := `FROM "_restore_tmp" t WHERE t."device_id" = $1`
	// A file from before device_id: the box's installation history says which
	// position each row belongs to. Rows older than the first recorded one
	// belong to the first position, rows between installations to none.
	if !contains(columns, "device_id") {
		selected = strings.Replace(selected, `t."device_id"`, `m."device_id"`, 1)
		source = `FROM "_restore_tmp" t
			JOIN LATERAL (
				SELECT a."device_id" FROM "device_assignments" a
				WHERE a."serial" = t."serial"
					AND (a."started_at" <= t."send_time"
						OR a."started_at" = (SELECT min(f."started_at") FROM "device_assignments" f WHERE f."serial" = t."serial"))
					AND (a."ended_at" IS NULL OR t."send_time" < a."ended_at")
				ORDER BY a."started_at" DESC
				LIMIT 1
			) m ON m."device_id" = $1
			WHERE TRUE`
	}

	rows := 0
	err := a.tx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE "_restore_tmp" (LIKE "log_day_archive" INCLUDING DEFAULTS) ON COMMIT DROP`); err != nil {
			return err
		}
		if _, err := copyIn(ctx, tx, "_restore_tmp", columns, csv); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO "log_day_archive" (`+insert+`)
			SELECT `+selected+`
			`+source+`
				AND NOT EXISTS (SELECT 1 FROM "log_days" l WHERE l."id" = t."id" AND l."send_time" = t."send_time")
				AND NOT EXISTS (SELECT 1 FROM "log_day_archive" x WHERE x."id" = t."id" AND x."send_time" = t."send_time")`, deviceID)
		rows = int(tag.RowsAffected())
		return err
	})
	return rows, TranslateError(err)
}

func contains(items []string, s string) bool {
	for _, item := range items {
		if item == s {
			return true
		}
	}
	return false
}

func (a Archive) RemoveWindow(ctx context.Context, id string, now, stuckBefore time.Time) (removed bool, rows int, err error) {
	err = a.tx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var device string
		var month time.Time
		err := tx.QueryRow(ctx, `SELECT "device_id", "month" FROM "restored_window"
			WHERE "id" = $1
				AND (("status" = 'done' AND "expires_at" < $2::timestamp)
					OR ("status" <> 'done' AND "requested_at" < $3::timestamp))
			FOR UPDATE`, id, now.UTC(), stuckBefore.UTC()).Scan(&device, &month)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM "log_day_archive"
			WHERE "device_id" = $1 AND "send_time" >= $2::timestamp AND "send_time" < $3::timestamp`,
			device, month, month.AddDate(0, 1, 0))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM "restored_window" WHERE "id" = $1`, id); err != nil {
			return err
		}
		removed, rows = true, int(tag.RowsAffected())
		return nil
	})
	return removed, rows, err
}

// TryLock holds a session lock on a connection of its own until unlock.
func (a Archive) TryLock(ctx context.Context, name string) (func(), bool, error) {
	pool, err := a.db.DB()
	if err != nil {
		return nil, false, err
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	var locked bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtext($1))", name).Scan(&locked); err != nil || !locked {
		_ = conn.Close()
		return nil, false, err
	}
	return func() {
		if _, err := conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock(hashtext($1))", name); err != nil {
			slog.Warn("advisory unlock failed", "lock", name, "error", fmt.Sprint(err))
		}
		_ = conn.Close()
	}, true, nil
}
