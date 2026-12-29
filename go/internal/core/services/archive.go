package services

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Archive moves whole months between the database and object storage.
type Archive struct {
	DB       ports.ArchiveDB
	Objects  ports.Objects
	Exports  ports.Store[domain.ArchiveExport]
	Restores ports.Store[domain.ArchiveRestore]
	Windows  ports.Store[domain.RestoredWindow]
}

// csvStats counts records and hashes a CSV as it passes by.
type csvStats struct {
	lines  int
	quoted bool
	hash   hash.Hash
}

func newCSVStats() *csvStats { return &csvStats{hash: sha256.New()} }

func (s *csvStats) Write(p []byte) (int, error) {
	for _, b := range p {
		switch {
		case b == '"':
			s.quoted = !s.quoted
		case b == '\n' && !s.quoted:
			s.lines++
		}
	}
	return s.hash.Write(p)
}

// rows leaves out the header.
func (s *csvStats) rows() int   { return max(0, s.lines-1) }
func (s *csvStats) sum() string { return hex.EncodeToString(s.hash.Sum(nil)) }

// metaFile is the JSON beside each archive.
type metaFile struct {
	Month      string   `json:"month"`
	Table      string   `json:"table,omitempty"`
	RowCount   int      `json:"rowCount"`
	Sha256     string   `json:"sha256"`
	ExportedAt string   `json:"exportedAt"`
	Columns    []string `json:"columns,omitempty"`
}

// meta reads a month's description, nil when there is none.
func (s *Archive) meta(ctx context.Context, t domain.ArchiveTable, month string) (*metaFile, error) {
	ok, err := s.Objects.Exists(ctx, t.MetaKey(month))
	if err != nil || !ok {
		return nil, err
	}
	body, err := s.Objects.Get(ctx, t.MetaKey(month))
	if err != nil {
		return nil, err
	}
	var m metaFile
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("read %s: %w", t.MetaKey(month), err)
	}
	return &m, nil
}

// openCSV reads an archive file decompressed.
func (s *Archive) openCSV(ctx context.Context, key string) (io.ReadCloser, error) {
	body, err := s.Objects.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(body)
	if err != nil {
		body.Close()
		return nil, fmt.Errorf("read %s: %w", key, err)
	}
	return struct {
		io.Reader
		io.Closer
	}{zr, body}, nil
}

func (s *Archive) export(ctx context.Context, t domain.ArchiveTable, month time.Time) (*domain.ArchiveExport, error) {
	found, err := s.Exports.One(ctx, domain.Query{Where: []domain.Cond{
		domain.Is("SourceTable", t.Name), domain.Is("Month", month),
	}})
	switch {
	case isKind(err, domain.KindNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &found, nil
}

// ExportMonth writes a month to storage and records it. It drops nothing.
func (s *Archive) ExportMonth(ctx context.Context, month, table string) (domain.ArchiveMeta, error) {
	var none domain.ArchiveMeta
	if !domain.IsMonth(month) {
		return none, fmt.Errorf("รูปแบบเดือนไม่ถูกต้อง: \"%s\" (ต้องเป็น YYYY-MM)", month)
	}
	t, ok := domain.ArchiveTableNamed(table)
	if !ok {
		return none, fmt.Errorf("ไม่รู้จักตาราง archive: \"%s\"", table)
	}
	from := domain.MonthStart(month)
	to := from.AddDate(0, 1, 0)
	key := t.ObjectKey(month)
	staging := key + ".staging"

	existing, err := s.export(ctx, t, from)
	if err != nil {
		return none, err
	}
	// An archived month is always merged with its file: once chunks are dropped,
	// late rows can be as many as the file's, so counting cannot tell whether the
	// old ones are still here. Only a lost file, with the database complete, is
	// written afresh.
	merge := false
	if existing != nil {
		if merge, err = s.Objects.Exists(ctx, key); err != nil {
			return none, err
		}
		if !merge {
			n, err := s.DB.CountRows(ctx, t, from, to)
			if err != nil {
				return none, err
			}
			merge = n < int(existing.RowCount)
		}
	}

	// Late rows are found by create_at, so this is taken before reading.
	startedAt := time.Now().UTC().Truncate(time.Millisecond)
	request := ports.Export{Table: t, From: from, To: to}
	if merge {
		columns, err := s.fileColumns(ctx, t, month)
		if err != nil {
			return none, err
		}
		previous, err := s.openCSV(ctx, key)
		if err != nil {
			return none, err
		}
		defer previous.Close()
		request.Previous, request.PreviousColumns = previous, columns
	}
	slog.InfoContext(ctx, "exporting "+t.Name+" "+month, "key", key, "merge", merge)

	stats := newCSVStats()
	expected, err := s.upload(ctx, request, staging, stats)
	if err != nil {
		return none, err
	}
	rows := stats.rows()
	if expected < 0 {
		if expected, err = s.DB.CountRows(ctx, t, from, to); err != nil {
			return none, err
		}
	}
	// The archive in place stays whole: only the temporary file goes.
	if expected != rows {
		s.Objects.Delete(ctx, staging)
		return none, fmt.Errorf("row count mismatch for %s %s: db=%d, file=%d", t.Name, month, expected, rows)
	}
	if existing != nil && rows < int(existing.RowCount) {
		s.Objects.Delete(ctx, staging)
		return none, fmt.Errorf("refusing to replace %s %s: new archive has %d rows, existing has %d", t.Name, month, rows, existing.RowCount)
	}

	meta := domain.ArchiveMeta{Month: month, Table: t.Name, RowCount: rows, Sha256: stats.sum(),
		ExportedAt: time.Now().UTC(), Columns: t.Columns}
	encoded, err := json.MarshalIndent(metaFile{Month: month, Table: t.Name, RowCount: rows, Sha256: meta.Sha256,
		ExportedAt: meta.ExportedAt.Format("2006-01-02T15:04:05.000Z"), Columns: t.Columns}, "", "  ")
	if err != nil {
		return none, err
	}
	// Meta first, then the data, then the record: a failure in between leaves
	// the month pending, never looking done.
	if err := s.Objects.Put(ctx, t.MetaKey(month), encoded, "application/json"); err != nil {
		return none, err
	}
	if err := s.Objects.Copy(ctx, staging, key); err != nil {
		return none, err
	}
	s.Objects.Delete(ctx, staging)

	record := domain.ArchiveExport{SourceTable: t.Name, Month: from, RowCount: int64(rows), ObjectKey: key,
		Sha256: meta.Sha256, ExportedAt: startedAt}
	if existing == nil {
		err = s.Exports.Create(ctx, &record)
	} else {
		_, err = s.Exports.Update(ctx, domain.Patch{"RowCount": record.RowCount, "ObjectKey": key,
			"Sha256": record.Sha256, "ExportedAt": startedAt},
			domain.Is("SourceTable", t.Name), domain.Is("Month", from))
	}
	if err != nil {
		return none, err
	}
	return meta, nil
}

// upload streams the export through gzip into storage.
func (s *Archive) upload(ctx context.Context, request ports.Export, key string, stats *csvStats) (int, error) {
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := s.Objects.Upload(ctx, key, reader, "application/gzip")
		// Unblocks the writer when the upload gives up early.
		reader.CloseWithError(errors.Join(errors.New("upload stopped"), err))
		done <- err
	}()

	zw := gzip.NewWriter(writer)
	expected, err := s.DB.ExportCSV(ctx, request, io.MultiWriter(stats, zw))
	if err == nil {
		err = zw.Close()
	}
	writer.CloseWithError(err)
	uploadErr := <-done
	if err != nil {
		return 0, err
	}
	return expected, uploadErr
}

func (s *Archive) fileColumns(ctx context.Context, t domain.ArchiveTable, month string) ([]string, error) {
	meta, err := s.meta(ctx, t, month)
	if err != nil {
		return nil, err
	}
	var columns []string
	if meta != nil {
		columns = meta.Columns
	}
	if columns == nil && t.Name == domain.LogDays {
		columns = domain.LegacyLogDayColumns
	}
	if columns == nil {
		return nil, fmt.Errorf("ไม่พบ meta.columns ของ %s %s — ผสานไฟล์ไม่ได้", t.Name, month)
	}
	if unknown := t.UnknownColumns(columns); len(unknown) > 0 {
		return nil, fmt.Errorf("meta ของ %s %s ระบุคอลัมน์ที่ไม่รู้จัก: %s", t.Name, month, strings.Join(unknown, ", "))
	}
	return columns, nil
}

// PendingMonths are finished months not archived, or written to since.
func (s *Archive) PendingMonths(ctx context.Context, t domain.ArchiveTable, now time.Time) ([]string, error) {
	first, err := s.DB.FirstTime(ctx, t)
	if err != nil || first == nil {
		return []string{}, err
	}
	firstMonth, current := domain.StartOfMonth(*first), domain.StartOfMonth(now)
	months := domain.MonthsBetween(firstMonth, current)
	pending := []string{}
	if len(months) == 0 {
		return pending, nil
	}
	exports, err := s.Exports.Find(ctx, domain.Query{Where: []domain.Cond{
		domain.Is("SourceTable", t.Name), domain.AtLeast("Month", firstMonth), domain.AtMost("Month", current),
	}})
	if err != nil {
		return nil, err
	}
	exportedAt := map[string]time.Time{}
	for _, e := range exports {
		exportedAt[domain.MonthOf(e.Month)] = e.ExportedAt
	}
	for _, month := range months {
		at, done := exportedAt[month]
		if done {
			from := domain.MonthStart(month)
			late, err := s.DB.CountLate(ctx, t, from, from.AddDate(0, 1, 0), at)
			if err != nil {
				return nil, err
			}
			if late == 0 {
				continue
			}
		}
		pending = append(pending, month)
	}
	return pending, nil
}

// PlanDrop never goes past the oldest month still waiting to be archived.
func (s *Archive) PlanDrop(ctx context.Context, t domain.ArchiveTable, now time.Time) (time.Time, []string, error) {
	pending, err := s.PendingMonths(ctx, t, now)
	if err != nil {
		return time.Time{}, nil, err
	}
	cutoff := domain.HotWindowStart(now)
	if len(pending) > 0 && domain.MonthStart(pending[0]).Before(cutoff) {
		cutoff = domain.MonthStart(pending[0])
	}
	return cutoff, pending, nil
}

// DropArchived frees the chunks whose months are safely archived.
func (s *Archive) DropArchived(ctx context.Context, t domain.ArchiveTable, now time.Time) (int, error) {
	cutoff, pending, err := s.PlanDrop(ctx, t, now)
	if err != nil {
		return 0, err
	}
	dropped, err := s.DB.DropChunks(ctx, t, cutoff)
	if err != nil {
		return 0, err
	}
	slog.InfoContext(ctx, fmt.Sprintf("dropped %d chunk(s) of %s older than %s", dropped, t.Name,
		cutoff.Format("2006-01-02")), "pendingMonths", len(pending))
	return dropped, nil
}

func (s *Archive) CountMonth(ctx context.Context, t domain.ArchiveTable, month string) (int, error) {
	from := domain.MonthStart(month)
	return s.DB.CountRows(ctx, t, from, from.AddDate(0, 1, 0))
}

var logArchiveKey = regexp.MustCompile(`log-days-(\d{4}-\d{2})\.csv\.gz$`)

func logDays() domain.ArchiveTable { return domain.ArchiveTables[0] }

// Months lists the archived log months.
func (s *Archive) Months(ctx context.Context) ([]domain.ArchiveMonth, error) {
	objects, err := s.Objects.List(ctx, logDays().Prefix+"/")
	if err != nil {
		return nil, err
	}
	restores, err := s.Restores.Find(ctx, domain.Query{})
	if err != nil {
		return nil, err
	}
	restored := map[string]bool{}
	for _, r := range restores {
		restored[domain.MonthOf(r.Month)] = true
	}
	out := []domain.ArchiveMonth{}
	for _, o := range objects {
		if m := logArchiveKey.FindStringSubmatch(o.Key); m != nil {
			out = append(out, domain.ArchiveMonth{Month: m[1], SizeBytes: o.Size, Restored: restored[m[1]]})
		}
	}
	slices.SortFunc(out, func(a, b domain.ArchiveMonth) int { return strings.Compare(a.Month, b.Month) })
	return out, nil
}

func invalidMessage(format string, args ...any) error {
	return domain.NewError(domain.KindInvalid, fmt.Sprintf(format, args...))
}

func checkMonth(month string) error {
	if !domain.IsMonth(month) {
		return invalidMessage("รูปแบบเดือนไม่ถูกต้อง: \"%s\" (ต้องเป็น YYYY-MM)", month)
	}
	return nil
}

// RestoreMonth brings a whole month back for an administrator.
func (s *Archive) RestoreMonth(ctx context.Context, month string) (domain.RestoreResult, error) {
	var none domain.RestoreResult
	if err := checkMonth(month); err != nil {
		return none, err
	}
	from := domain.MonthStart(month)
	// Restoring rows that are still in log_days would show them twice.
	if !from.Before(domain.HotWindowStart(time.Now())) {
		return none, invalidMessage("เดือน %s ยังอยู่ใน hot window — query จากตาราง log_days ได้โดยตรง", month)
	}
	already, err := s.Restores.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("Month", from)}})
	switch {
	case err == nil:
		return none, domain.NewError(domain.KindConflict, fmt.Sprintf("เดือน %s ถูก restore ไว้แล้ว (%d rows)", month, already.RowCount))
	case !isKind(err, domain.KindNotFound):
		return none, err
	}
	// Loading the month would collide with what was restored per device.
	perDevice, err := s.Windows.Count(ctx, domain.Is("Month", from))
	if err != nil {
		return none, err
	}
	if perDevice > 0 {
		return none, domain.NewError(domain.KindConflict,
			fmt.Sprintf("เดือน %s มีข้อมูลที่ restore รายอุปกรณ์ค้างอยู่ %d รายการ — รอให้หมดอายุก่อน", month, perDevice))
	}

	t := logDays()
	key := t.ObjectKey(month)
	ok, err := s.Objects.Exists(ctx, key)
	if err != nil {
		return none, err
	}
	if !ok {
		return none, domain.NotFound(fmt.Sprintf("ไม่พบ backup ของเดือน %s (%s)", month, key))
	}
	meta, columns, err := s.logColumns(ctx, month)
	if err != nil {
		return none, err
	}
	csv, err := s.openCSV(ctx, key)
	if err != nil {
		return none, err
	}
	defer csv.Close()
	rows, err := s.DB.RestoreMonth(ctx, columns, csv, func(rows int) error {
		if meta != nil && meta.RowCount != rows {
			return fmt.Errorf("restore %s mismatch: meta=%d, inserted=%d", month, meta.RowCount, rows)
		}
		return nil
	}, domain.ArchiveRestore{Month: from, ObjectKey: key})
	if err != nil {
		return none, err
	}
	return domain.RestoreResult{Month: month, RowCount: rows, ObjectKey: key}, nil
}

// logColumns says how to read a log file: by its meta, or as the old layout.
func (s *Archive) logColumns(ctx context.Context, month string) (*metaFile, []string, error) {
	t := logDays()
	meta, err := s.meta(ctx, t, month)
	if err != nil {
		return nil, nil, err
	}
	columns := domain.LegacyLogDayColumns
	if meta != nil && meta.Columns != nil {
		columns = meta.Columns
	}
	if unknown := t.UnknownColumns(columns); len(unknown) > 0 {
		return nil, nil, invalidMessage("ไฟล์ meta ระบุคอลัมน์ที่ไม่รู้จัก: %s", strings.Join(unknown, ", "))
	}
	return meta, columns, nil
}

// RemoveMonth clears a restored month; the file stays.
func (s *Archive) RemoveMonth(ctx context.Context, month string) (domain.RemoveResult, error) {
	var none domain.RemoveResult
	if err := checkMonth(month); err != nil {
		return none, err
	}
	from := domain.MonthStart(month)
	record := domain.Is("Month", from)
	if _, err := s.Restores.One(ctx, domain.Query{Where: []domain.Cond{record}}); err != nil {
		return none, named(err, "เดือน "+month+" ไม่ได้ถูก restore อยู่")
	}
	rows, err := s.DB.DeleteArchived(ctx, from, from.AddDate(0, 1, 0))
	if err != nil {
		return none, err
	}
	if _, err := s.Restores.Delete(ctx, record); err != nil {
		return none, err
	}
	// The delete above took per-device rows too: their records must not say
	// the data is still there.
	if _, err := s.Windows.Delete(ctx, record); err != nil && !isKind(err, domain.KindNotFound) {
		return none, err
	}
	return domain.RemoveResult{Month: month, RemovedRows: rows}, nil
}
