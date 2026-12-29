package services

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

const (
	// windowTTL slides: every read renews it.
	windowTTL         = 24 * time.Hour
	restoreWait       = 10 * time.Second
	restorePoll       = 250 * time.Millisecond
	retryAfterSeconds = 5
	maxRestoreMonths  = 6
	staleAfter        = 10 * time.Minute
	failedCooldown    = 30 * time.Second
	stuckAfter        = time.Hour
	// MaxRestores is how many months one process restores at once.
	MaxRestores = 2
)

// Restored brings archived logs back for one position, on demand.
type Restored struct {
	Archive *Archive
	slots   chan struct{}
}

func NewRestored(archive *Archive) *Restored {
	return &Restored{Archive: archive, slots: make(chan struct{}, MaxRestores)}
}

func inProgress() error { return &domain.RestoreInProgress{RetryAfterSeconds: retryAfterSeconds} }

// EnsureRange makes the archived part of from..to readable, or answers
// RestoreInProgress when that takes too long.
func (s *Restored) EnsureRange(ctx context.Context, deviceID string, from, to time.Time) error {
	boundary := domain.HotWindowStart(time.Now())
	if !from.Before(boundary) {
		return nil
	}
	end := to
	if !end.Before(boundary) {
		end = boundary
	}
	if !end.After(from) {
		return nil
	}
	last := domain.StartOfMonth(end.Add(-time.Millisecond))
	months := domain.MonthsBetween(domain.StartOfMonth(from), last.AddDate(0, 1, 0))
	if len(months) > maxRestoreMonths {
		return invalidMessage("ช่วงเวลาที่ขอข้อมูลย้อนหลังจาก archive ได้ไม่เกิน %d เดือนต่อคำขอ", maxRestoreMonths)
	}

	// A month without an archive has nothing to restore.
	starts := make([]time.Time, len(months))
	for i, m := range months {
		starts[i] = domain.MonthStart(m)
	}
	archived, err := s.Archive.Exports.Find(ctx, domain.Query{Where: []domain.Cond{
		domain.Is("SourceTable", domain.LogDays), domain.OneOf("Month", starts),
	}})
	if err != nil || len(archived) == 0 {
		return err
	}

	deadline := time.Now().Add(restoreWait)
	// A restore that has started finishes even if nobody waits for it, so the
	// next request finds the data.
	background := context.WithoutCancel(ctx)
	results := make(chan error, len(archived))
	for _, e := range archived {
		go func() { results <- s.acquire(background, deviceID, domain.MonthOf(e.Month), deadline) }()
	}
	timeout := time.NewTimer(restoreWait)
	defer timeout.Stop()
	for range archived {
		select {
		case err := <-results:
			if err != nil {
				return err
			}
		case <-timeout.C:
			return inProgress()
		}
	}
	return nil
}

// slot waits for a free restore slot until the deadline.
func (s *Restored) slot(deadline time.Time) bool {
	wait := time.NewTimer(time.Until(deadline))
	defer wait.Stop()
	select {
	case s.slots <- struct{}{}:
		return true
	case <-wait.C:
		return false
	}
}

func (s *Restored) acquire(ctx context.Context, deviceID, month string, deadline time.Time) error {
	start := domain.MonthStart(month)
	windows := s.Archive.Windows
	for {
		row, err := windows.One(ctx, domain.Query{Where: []domain.Cond{
			domain.Is("SourceTable", domain.LogDays), domain.Is("DeviceId", deviceID), domain.Is("Month", start),
		}})
		now := time.Now().UTC()
		switch {
		case isKind(err, domain.KindNotFound):
			// The caller has its 202 already: start nothing new in its name.
			if !now.Before(deadline) || !s.slot(deadline) {
				return inProgress()
			}
			row = domain.RestoredWindow{SourceTable: domain.LogDays, DeviceId: deviceID, Month: start,
				Status: "pending", RequestedAt: now, LastReadAt: now, ExpiresAt: now.Add(windowTTL)}
			if err := windows.Create(ctx, &row); err != nil {
				<-s.slots
				if isKind(err, domain.KindConflict) {
					continue // another one got there first: wait for it
				}
				return err
			}
			return s.run(ctx, row.Id, deviceID, month)
		case err != nil:
			return err
		}

		if row.Status == "done" {
			// Renewing finds nothing if cleanup just removed the row.
			n, err := windows.UpdateAll(ctx, domain.Patch{"LastReadAt": now, "ExpiresAt": now.Add(windowTTL)},
				byID(row.Id), domain.Is("Status", "done"))
			if err != nil || n == 1 {
				return err
			}
			continue
		}

		age := now.Sub(row.RequestedAt)
		if row.Status == "failed" && age < failedCooldown {
			reason := "unknown error"
			if row.Error != nil {
				reason = *row.Error
			}
			return domain.NewError(domain.KindUnavailable,
				fmt.Sprintf("นำข้อมูลเดือน %s กลับจาก archive ไม่สำเร็จ: %s", month, reason))
		}
		if row.Status == "failed" || age > staleAfter {
			if !now.Before(deadline) || !s.slot(deadline) {
				return inProgress()
			}
			// Compare and set: one winner.
			n, err := windows.UpdateAll(ctx, domain.Patch{"Status": "pending", "RequestedAt": now, "Error": nil},
				byID(row.Id), domain.Is("Status", row.Status), domain.Is("RequestedAt", row.RequestedAt))
			if err != nil || n != 1 {
				<-s.slots
				if err != nil {
					return err
				}
				continue
			}
			return s.run(ctx, row.Id, deviceID, month)
		}

		// Being restored elsewhere.
		if !now.Before(deadline) {
			return inProgress()
		}
		time.Sleep(restorePoll)
	}
}

// run restores one claimed window and frees its slot.
func (s *Restored) run(ctx context.Context, id, deviceID, month string) error {
	defer func() { <-s.slots }()
	windows := s.Archive.Windows
	rows, err := func() (int, error) {
		if _, err := windows.Update(ctx, domain.Patch{"Status": "running"}, byID(id)); err != nil {
			return 0, err
		}
		rows, err := s.restore(ctx, deviceID, month)
		if err != nil {
			return 0, err
		}
		now := time.Now().UTC()
		_, err = windows.Update(ctx, domain.Patch{"Status": "done", "RowCount": int64(rows), "RestoredAt": now,
			"LastReadAt": now, "ExpiresAt": now.Add(windowTTL), "Error": nil}, byID(id))
		return rows, err
	}()
	if err != nil {
		slog.ErrorContext(ctx, "restore failed", "month", month, "deviceId", deviceID, "error", err.Error())
		reason := []rune(err.Error())
		if _, uerr := windows.Update(ctx, domain.Patch{"Status": "failed", "Error": string(reason[:min(len(reason), 500)])}, byID(id)); uerr != nil {
			slog.WarnContext(ctx, "record restore failure", "error", uerr.Error())
		}
		return err
	}
	slog.InfoContext(ctx, "restored log_days", "month", month, "deviceId", deviceID, "rows", rows)
	return nil
}

func (s *Restored) restore(ctx context.Context, deviceID, month string) (int, error) {
	a := s.Archive
	key := logDays().ObjectKey(month)
	ok, err := a.Objects.Exists(ctx, key)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, domain.NotFound(fmt.Sprintf("ไม่พบ backup ของเดือน %s (%s)", month, key))
	}
	_, columns, err := a.logColumns(ctx, month)
	if err != nil {
		return 0, err
	}
	csv, err := a.openCSV(ctx, key)
	if err != nil {
		return 0, err
	}
	defer csv.Close()
	return a.DB.RestoreDevice(ctx, deviceID, columns, csv)
}

// Cleanup removes windows nobody has read for a day, and stuck ones.
func (s *Restored) Cleanup(ctx context.Context, now time.Time) (windows, rows int, err error) {
	stuckBefore := now.Add(-stuckAfter)
	expired, err := s.Archive.Windows.Find(ctx, domain.Query{Where: []domain.Cond{
		domain.Is("Status", "done"), domain.AtMost("ExpiresAt", now),
	}, Limit: 500})
	if err != nil {
		return 0, 0, err
	}
	stuck, err := s.Archive.Windows.Find(ctx, domain.Query{Where: []domain.Cond{
		domain.Not("Status", "done"), domain.AtMost("RequestedAt", stuckBefore),
	}, Limit: 500})
	if err != nil {
		return 0, 0, err
	}
	for _, w := range append(expired, stuck...) {
		removed, n, err := s.Archive.DB.RemoveWindow(ctx, w.Id, now, stuckBefore)
		if err != nil {
			return windows, rows, err
		}
		if removed {
			windows++
			rows += n
		}
	}
	return windows, rows, nil
}
