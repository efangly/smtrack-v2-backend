package ports

import (
	"context"
	"io"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// Objects is the archive bucket.
type Objects interface {
	Files
	// Upload stores a stream whose size is not known in advance.
	Upload(ctx context.Context, key string, body io.Reader, contentType string) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Exists(ctx context.Context, key string) (bool, error)
	Copy(ctx context.Context, from, to string) error
	List(ctx context.Context, prefix string) ([]Object, error)
}

type Object struct {
	Key  string
	Size int64
}

// Export says which month to write out as CSV.
type Export struct {
	Table    domain.ArchiveTable
	From, To time.Time
	// Previous, when set, is the file already archived: its rows are merged
	// with the database's, which wins for the same id.
	Previous        io.Reader
	PreviousColumns []string
}

// ArchiveDB is the bulk SQL behind archiving.
type ArchiveDB interface {
	CountRows(ctx context.Context, t domain.ArchiveTable, from, to time.Time) (int, error)
	// CountLate counts rows of the month written after since.
	CountLate(ctx context.Context, t domain.ArchiveTable, from, to, since time.Time) (int, error)
	// FirstTime is the oldest row's time, nil for an empty table.
	FirstTime(ctx context.Context, t domain.ArchiveTable) (*time.Time, error)
	DropChunks(ctx context.Context, t domain.ArchiveTable, olderThan time.Time) (int, error)
	// ExportCSV writes the month to w. When merging it returns how many rows
	// the merge holds, counted in the same snapshot; otherwise -1.
	ExportCSV(ctx context.Context, e Export, w io.Writer) (int, error)
	// RestoreMonth loads a CSV into log_day_archive and records it, in one
	// transaction that check can abort.
	RestoreMonth(ctx context.Context, columns []string, csv io.Reader, check func(rows int) error, record domain.ArchiveRestore) (int, error)
	DeleteArchived(ctx context.Context, from, to time.Time) (int, error)
	// RestoreDevice loads only the rows of one position that are nowhere yet.
	RestoreDevice(ctx context.Context, deviceID string, columns []string, csv io.Reader) (int, error)
	// RemoveWindow deletes an expired or stuck window with its rows, unless
	// another process has just touched it.
	RemoveWindow(ctx context.Context, id string, now, stuckBefore time.Time) (removed bool, rows int, err error)
	// TryLock takes a lock shared by every process on the database.
	TryLock(ctx context.Context, name string) (unlock func(), ok bool, err error)
}

// Reports are the reads that need their own SQL.
type Reports interface {
	DailyRollup(ctx context.Context, deviceID string, days int) ([]domain.DailyRollup, error)
	// LatestPerProbe returns the newest reading of each probe since a time.
	LatestPerProbe(ctx context.Context, probeIDs []string, since time.Time) (map[string]domain.LogDay, error)
	NotificationCounts(ctx context.Context, deviceIDs []string, since time.Time) (map[string]int, error)
}
