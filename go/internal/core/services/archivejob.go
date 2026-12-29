package services

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// ArchiveJob is what the scheduled archive-job command runs.
type ArchiveJob struct {
	Archive  *Archive
	Restored *Restored
	Runs     ports.Store[domain.ArchiveJobRun]
}

type JobOptions struct {
	DryRun bool
	// Tables empty = all of them.
	Tables []domain.ArchiveTable
	// From and To limit the months, inclusive; empty = no limit.
	From, To string
}

func (o JobOptions) tables() []domain.ArchiveTable {
	if len(o.Tables) == 0 {
		return domain.ArchiveTables
	}
	return o.Tables
}

func (o JobOptions) includes(month string) bool {
	return (o.From == "" || month >= o.From) && (o.To == "" || month <= o.To)
}

type JobOutcome struct {
	Skipped  bool
	Failures []string
}

type runResult struct {
	rows          *int64
	sha256, error string
}

func count(n int) *int64 { v := int64(n); return &v }

func (s *ArchiveJob) start(ctx context.Context, job, table, month string) (string, error) {
	run := domain.ArchiveJobRun{Job: job, SourceTable: optional(table), Status: "running", StartedAt: time.Now().UTC()}
	if month != "" {
		m := domain.MonthStart(month)
		run.Month = &m
	}
	err := s.Runs.Create(ctx, &run)
	return run.Id, err
}

func (s *ArchiveJob) finish(ctx context.Context, id, status string, r runResult) {
	patch := domain.Patch{"Status": status, "FinishedAt": time.Now().UTC()}
	if r.rows != nil {
		patch["RowCount"] = *r.rows
	}
	if r.sha256 != "" {
		patch["Sha256"] = r.sha256
	}
	if r.error != "" {
		patch["Error"] = r.error
	}
	if _, err := s.Runs.Update(ctx, patch, byID(id)); err != nil {
		slog.WarnContext(ctx, "record job run", "error", err.Error())
	}
}

// locked runs fn unless another instance holds the job's lock.
func (s *ArchiveJob) locked(ctx context.Context, job, lockAs string, dryRun bool, fn func() ([]string, error)) (JobOutcome, error) {
	unlock, ok, err := s.Archive.DB.TryLock(ctx, "archive-job:"+lockAs)
	if err != nil {
		return JobOutcome{}, err
	}
	if !ok {
		slog.WarnContext(ctx, job+": another instance holds the lock — skipping")
		if !dryRun {
			id, err := s.start(ctx, job, "", "")
			if err != nil {
				return JobOutcome{}, err
			}
			s.finish(ctx, id, "skipped", runResult{error: "advisory lock held by another instance"})
		}
		return JobOutcome{Skipped: true}, nil
	}
	defer unlock()
	failures, err := fn()
	return JobOutcome{Failures: failures}, err
}

// exportRecorded archives one month as a run of job, returning its row count.
func (s *ArchiveJob) exportRecorded(ctx context.Context, job string, t domain.ArchiveTable, month string, failures *[]string) (int, error) {
	id, err := s.start(ctx, job, t.Name, month)
	if err != nil {
		return -1, err
	}
	meta, err := s.Archive.ExportMonth(ctx, month, t.Name)
	if err != nil {
		label := "export"
		if job == "backfill" {
			label = job
		}
		failure := fmt.Sprintf("%s %s %s: %s", label, t.Name, month, err.Error())
		slog.ErrorContext(ctx, label+" "+t.Name+" "+month+" failed: "+err.Error())
		s.finish(ctx, id, "failed", runResult{error: err.Error()})
		*failures = append(*failures, failure)
		return -1, nil
	}
	s.finish(ctx, id, "succeeded", runResult{rows: count(meta.RowCount), sha256: meta.Sha256})
	return meta.RowCount, nil
}

// ExportAndDrop archives every pending month, then frees what is archived.
func (s *ArchiveJob) ExportAndDrop(ctx context.Context, o JobOptions) (JobOutcome, error) {
	now := time.Now().UTC()
	return s.locked(ctx, "export-and-drop", "export-and-drop", o.DryRun, func() ([]string, error) {
		var failures []string
		for _, t := range o.tables() {
			if o.DryRun {
				cutoff, pending, err := s.Archive.PlanDrop(ctx, t, now)
				if err != nil {
					return failures, err
				}
				slog.InfoContext(ctx, fmt.Sprintf("[dry-run] %s: pending=%v would drop chunks older than %s",
					t.Name, pending, cutoff.Format("2006-01-02")))
				continue
			}
			pending, err := s.Archive.PendingMonths(ctx, t, now)
			if err != nil {
				return failures, err
			}
			for _, month := range pending {
				if _, err := s.exportRecorded(ctx, "export-and-drop", t, month, &failures); err != nil {
					return failures, err
				}
			}
			// A month that failed is still pending, so the drop stops before it.
			id, err := s.start(ctx, "export-and-drop", t.Name, "")
			if err != nil {
				return failures, err
			}
			dropped, err := s.Archive.DropArchived(ctx, t, now)
			if err != nil {
				s.finish(ctx, id, "failed", runResult{error: err.Error()})
				failures = append(failures, fmt.Sprintf("drop %s: %s", t.Name, err.Error()))
				continue
			}
			s.finish(ctx, id, "succeeded", runResult{rows: count(dropped)})
		}
		return failures, nil
	})
}

// Backfill archives old months and drops nothing.
func (s *ArchiveJob) Backfill(ctx context.Context, o JobOptions) (JobOutcome, error) {
	now := time.Now().UTC()
	return s.locked(ctx, "backfill", "export-and-drop", o.DryRun, func() ([]string, error) {
		var failures []string
		months, rows := 0, 0
		for _, t := range o.tables() {
			pending, err := s.Archive.PendingMonths(ctx, t, now)
			if err != nil {
				return failures, err
			}
			found := false
			for _, month := range pending {
				if !o.includes(month) {
					continue
				}
				found = true
				if o.DryRun {
					n, err := s.Archive.CountMonth(ctx, t, month)
					if err != nil {
						return failures, err
					}
					months, rows = months+1, rows+n
					slog.InfoContext(ctx, fmt.Sprintf("[dry-run] backfill %s %s: %d rows in database", t.Name, month, n))
					continue
				}
				n, err := s.exportRecorded(ctx, "backfill", t, month, &failures)
				if err != nil {
					return failures, err
				}
				if n >= 0 {
					months, rows = months+1, rows+n
				}
			}
			if !found {
				slog.InfoContext(ctx, "backfill "+t.Name+": nothing to archive")
			}
		}
		verb := "archived"
		if o.DryRun {
			verb = "[dry-run] would archive"
		}
		slog.InfoContext(ctx, fmt.Sprintf("%s %d month(s), %d row(s) — nothing was dropped", verb, months, rows))
		return failures, nil
	})
}

// problem says what is wrong with an archived file, empty when it is intact.
func (s *ArchiveJob) problem(ctx context.Context, t domain.ArchiveTable, month string, rec domain.ArchiveExport) string {
	for key, label := range map[string]string{rec.ObjectKey: "object", t.MetaKey(month): "meta"} {
		ok, err := s.Archive.Objects.Exists(ctx, key)
		if err != nil {
			return "unreadable: " + err.Error()
		}
		if !ok {
			return label + " missing: " + key
		}
	}
	csv, err := s.Archive.openCSV(ctx, rec.ObjectKey)
	if err != nil {
		return "unreadable: " + err.Error()
	}
	defer csv.Close()
	stats := newCSVStats()
	if _, err := io.Copy(stats, csv); err != nil {
		return "unreadable: " + err.Error()
	}
	if stats.rows() != int(rec.RowCount) {
		return fmt.Sprintf("row count: file has %d, archive_export says %d", stats.rows(), rec.RowCount)
	}
	if sum := stats.sum(); sum != rec.Sha256 {
		return fmt.Sprintf("sha256 differs: file %.12s…, recorded %.12s…", sum, rec.Sha256)
	}
	return ""
}

// Verify reads every archive back and checks nothing old is left uncovered.
func (s *ArchiveJob) Verify(ctx context.Context, o JobOptions) (JobOutcome, error) {
	now := time.Now().UTC()
	return s.locked(ctx, "verify", "verify", false, func() ([]string, error) {
		var failures []string
		checked := 0
		for _, t := range o.tables() {
			records, err := s.Archive.Exports.Find(ctx, domain.Query{
				Where: []domain.Cond{domain.Is("SourceTable", t.Name)}, OrderBy: "Month"})
			if err != nil {
				return failures, err
			}
			for _, rec := range records {
				month := domain.MonthOf(rec.Month)
				if !o.includes(month) {
					continue
				}
				checked++
				id, err := s.start(ctx, "verify", t.Name, month)
				if err != nil {
					return failures, err
				}
				if problem := s.problem(ctx, t, month, rec); problem != "" {
					slog.ErrorContext(ctx, "verify "+t.Name+" "+month+": "+problem)
					s.finish(ctx, id, "failed", runResult{error: problem})
					failures = append(failures, fmt.Sprintf("verify %s %s: %s", t.Name, month, problem))
					continue
				}
				rows := rec.RowCount
				s.finish(ctx, id, "succeeded", runResult{rows: &rows, sha256: rec.Sha256})
			}
			pending, err := s.Archive.PendingMonths(ctx, t, now)
			if err != nil {
				return failures, err
			}
			for _, month := range pending {
				if o.includes(month) && domain.MonthStart(month).Before(domain.HotWindowStart(now)) {
					failure := fmt.Sprintf("coverage %s %s: still in database with no usable archive", t.Name, month)
					slog.ErrorContext(ctx, failure)
					failures = append(failures, failure)
				}
			}
		}
		if len(failures) == 0 {
			slog.InfoContext(ctx, fmt.Sprintf("verify: %d archive(s) intact, every month older than the hot window is archived — CUT-OVER READY", checked))
		} else {
			slog.InfoContext(ctx, fmt.Sprintf("verify: %d problem(s) — NOT ready to remove add_retention_policy", len(failures)))
		}
		return failures, nil
	})
}

func (s *ArchiveJob) CleanupRestored(ctx context.Context, o JobOptions) (JobOutcome, error) {
	return s.locked(ctx, "cleanup-restored", "cleanup-restored", o.DryRun, func() ([]string, error) {
		if o.DryRun {
			slog.InfoContext(ctx, "[dry-run] cleanup-restored: would remove expired restored windows")
			return nil, nil
		}
		id, err := s.start(ctx, "cleanup-restored", domain.LogDays, "")
		if err != nil {
			return nil, err
		}
		windows, rows, err := s.Restored.Cleanup(ctx, time.Now().UTC())
		if err != nil {
			s.finish(ctx, id, "failed", runResult{error: err.Error()})
			return []string{"cleanup-restored: " + err.Error()}, nil
		}
		slog.InfoContext(ctx, fmt.Sprintf("cleanup-restored: removed %d window(s), %d row(s)", windows, rows))
		s.finish(ctx, id, "succeeded", runResult{rows: count(rows)})
		return nil, nil
	})
}
