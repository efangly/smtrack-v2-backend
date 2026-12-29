// Package database is the GORM/pgx adapter.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open connects without touching the schema: cmd/migrate does that.
func Open(databaseURL string) (*gorm.DB, error) {
	sqlDB, err := openSQL(databaseURL)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		Logger:  logger.Default.LogMode(logger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
		// Prisma does not wrap single writes either.
		SkipDefaultTransaction: true,
		DisableAutomaticPing:   true,
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return db, nil
}

func openSQL(databaseURL string) (*sql.DB, error) {
	cfg, err := parseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	db := stdlib.OpenDB(*cfg, stdlib.OptionAfterConnect(func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{Name: "timestamp", OID: pgtype.TimestampOID, Codec: utcTimestamp{
			&pgtype.TimestampCodec{ScanLocation: time.UTC},
		}})
		return nil
	}))
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(time.Hour)
	return db, nil
}

// parseConfig accepts the DATABASE_URL Prisma uses: its `schema` parameter is
// not a Postgres setting and pgx would pass it through to the server.
func parseConfig(databaseURL string) (*pgx.ConnConfig, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		// The URL holds a password: never repeat it in the error.
		return nil, fmt.Errorf("DATABASE_URL is not a valid URL")
	}
	q := u.Query()
	schema := q.Get("schema")
	q.Del("schema")
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if schema != "" && schema != "public" {
		cfg.RuntimeParams["search_path"] = schema
	}
	cfg.RuntimeParams["timezone"] = "UTC"
	return cfg, nil
}

// utcTimestamp stores every time as UTC wall clock. Columns are `timestamp`
// without a zone, and pgx would otherwise drop the offset and keep local time.
type utcTimestamp struct{ *pgtype.TimestampCodec }

func (c utcTimestamp) PlanEncode(m *pgtype.Map, oid uint32, format int16, value any) pgtype.EncodePlan {
	next := c.TimestampCodec.PlanEncode(m, oid, format, value)
	if next == nil {
		return nil
	}
	return utcPlan{next}
}

type utcPlan struct{ next pgtype.EncodePlan }

func (p utcPlan) Encode(value any, buf []byte) ([]byte, error) {
	if v, ok := value.(pgtype.TimestampValuer); ok {
		ts, err := v.TimestampValue()
		if err != nil {
			return nil, err
		}
		ts.Time = ts.Time.UTC()
		return p.next.Encode(ts, buf)
	}
	return p.next.Encode(value, buf)
}

// Pinger checks the database for GET /health.
type Pinger struct{ db *gorm.DB }

func NewPinger(db *gorm.DB) Pinger { return Pinger{db} }

func (p Pinger) Ping(ctx context.Context) error {
	sqlDB, err := p.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}
