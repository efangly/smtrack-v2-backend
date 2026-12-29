package domain

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// ArchiveTable describes a hypertable that is moved to object storage by month.
type ArchiveTable struct {
	Name, TimeColumn, Prefix string
	OrderBy, Columns         []string
}

// LogDayColumns is the order of a log archive's columns. New ones go at the
// end only: files without meta.columns are read by position.
var LogDayColumns = []string{
	"id", "serial", "temp", "temp_display", "humidity", "humidity_display", "send_time", "plug",
	"door1", "door2", "door3", "internet", "probe", "battery", "temp_internal", "ext_memory",
	"create_at", "update_at", "device_id", "probe_id",
}

// LegacyLogDayColumns is what files written before device_id hold.
var LegacyLogDayColumns = LogDayColumns[:18]

const LogDays = "log_days"

var ArchiveTables = []ArchiveTable{
	{Name: LogDays, TimeColumn: "send_time", Prefix: "log-days",
		OrderBy: []string{"serial", "send_time"}, Columns: LogDayColumns},
	{Name: "notifications", TimeColumn: "create_at", Prefix: "notifications",
		OrderBy: []string{"create_at", "id"}, Columns: []string{
			"id", "serial", "message", "detail", "status", "delivered_sse", "delivered_fcm", "is_read",
			"read_at", "category", "severity", "device_id", "probe_id", "probe", "create_at", "update_at",
			"source_id",
		}},
	{Name: "device_audit", TimeColumn: "create_at", Prefix: "device-audit",
		OrderBy: []string{"create_at", "id"}, Columns: []string{
			"id", "device_id", "static_name", "action", "actor_id", "actor_name", "actor_role", "snapshot", "create_at",
		}},
	{Name: "user_audit", TimeColumn: "create_at", Prefix: "user-audit",
		OrderBy: []string{"create_at", "id"}, Columns: []string{
			"id", "entity_type", "entity_id", "action", "actor_id", "actor_name", "actor_role", "snapshot", "create_at",
		}},
}

// ArchiveTableNamed finds a table by name.
func ArchiveTableNamed(name string) (ArchiveTable, bool) {
	i := slices.IndexFunc(ArchiveTables, func(t ArchiveTable) bool { return t.Name == name })
	if i < 0 {
		return ArchiveTable{}, false
	}
	return ArchiveTables[i], true
}

// UnknownColumns lists what a file names that the table does not have.
func (t ArchiveTable) UnknownColumns(columns []string) []string {
	var unknown []string
	for _, c := range columns {
		if !slices.Contains(t.Columns, c) {
			unknown = append(unknown, c)
		}
	}
	return unknown
}

// ObjectKey is where a month ("YYYY-MM") is stored.
func (t ArchiveTable) ObjectKey(month string) string {
	year, mm, _ := strings.Cut(month, "-")
	return t.Prefix + "/" + year + "/" + mm + "/" + t.Prefix + "-" + month + ".csv.gz"
}

func (t ArchiveTable) MetaKey(month string) string {
	return strings.TrimSuffix(t.ObjectKey(month), ".csv.gz") + ".meta.json"
}

var monthFormat = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

func IsMonth(s string) bool { return monthFormat.MatchString(s) }

// MonthStart is the first instant of "YYYY-MM" in UTC; s must be a month.
func MonthStart(s string) time.Time {
	t, _ := time.Parse("2006-01", s)
	return t
}

func MonthOf(t time.Time) string { return t.UTC().Format("2006-01") }

func StartOfMonth(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// MonthsBetween lists the months starting at from and before to.
func MonthsBetween(from, to time.Time) []string {
	var months []string
	for c := from.UTC(); c.Before(to); c = c.AddDate(0, 1, 0) {
		months = append(months, MonthOf(c))
	}
	return months
}

// alwaysHot is how long rows stay in the database at the least.
const alwaysHot = 30 * 24 * time.Hour

// HotWindowStart is the oldest instant the database is sure to hold.
func HotWindowStart(now time.Time) time.Time { return StartOfMonth(now.Add(-alwaysHot)) }

// ArchiveMeta describes one archive file.
type ArchiveMeta struct {
	Month    string
	Table    string
	RowCount int
	// Sha256 is of the CSV before compression.
	Sha256     string
	ExportedAt time.Time
	Columns    []string
}

type ArchiveExport struct {
	SourceTable string
	Month       time.Time
	RowCount    int64
	ObjectKey   string
	Sha256      string
	ExportedAt  time.Time
}

type ArchiveRestore struct {
	Month      time.Time
	RowCount   int64
	ObjectKey  string
	RestoredAt time.Time
}

// RestoredWindow is one box-position month brought back for a while. It is also
// the lock that keeps replicas from restoring it twice.
type RestoredWindow struct {
	Id          string
	SourceTable string
	DeviceId    string
	Month       time.Time
	Status      string
	RowCount    int64
	Error       *string
	RequestedAt time.Time
	RestoredAt  *time.Time
	LastReadAt  time.Time
	ExpiresAt   time.Time
}

type ArchiveJobRun struct {
	Id          string
	Job         string
	SourceTable *string
	Month       *time.Time
	Status      string
	RowCount    *int64
	Sha256      *string
	Error       *string
	StartedAt   time.Time
	FinishedAt  *time.Time
}

// RestoreInProgress is not a failure: the data is coming back and the client
// should ask again.
type RestoreInProgress struct{ RetryAfterSeconds int }

func (e *RestoreInProgress) Error() string {
	return "ข้อมูลช่วงนี้อยู่ใน archive กำลังนำกลับมา กรุณาลองใหม่อีกครั้ง"
}
