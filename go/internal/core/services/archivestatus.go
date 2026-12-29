package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

const (
	overdueGrace   = 3 * 24 * time.Hour
	statusCacheFor = time.Minute
)

// ArchiveStatus tells monitoring whether the archive job keeps up.
type ArchiveStatus struct {
	Job *ArchiveJob

	mu     sync.Mutex
	cached *domain.ArchiveStatus
}

func (s *ArchiveStatus) Get(ctx context.Context) (domain.ArchiveStatus, error) {
	var none domain.ArchiveStatus
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if s.cached != nil && now.Sub(s.cached.CheckedAt) < statusCacheFor {
		return *s.cached, nil
	}

	status := domain.ArchiveStatus{CheckedAt: now, Reasons: []string{}, Tables: []domain.ArchiveTableStatus{}}
	for _, t := range domain.ArchiveTables {
		pending, err := s.Job.Archive.PendingMonths(ctx, t, now)
		if err != nil {
			return none, err
		}
		row := domain.ArchiveTableStatus{Table: t.Name, PendingMonths: pending, OverdueMonths: []string{}}
		last, err := s.Job.Archive.Exports.One(ctx, domain.Query{
			Where: []domain.Cond{domain.Is("SourceTable", t.Name)}, OrderBy: "Month", Desc: true})
		switch {
		case err == nil:
			month := domain.MonthOf(last.Month)
			row.LastExportedMonth = &month
		case !isKind(err, domain.KindNotFound):
			return none, err
		}
		for _, m := range pending {
			if domain.MonthStart(m).AddDate(0, 1, 0).Add(overdueGrace).Before(now) {
				row.OverdueMonths = append(row.OverdueMonths, m)
			}
		}
		status.Tables = append(status.Tables, row)
		if len(row.OverdueMonths) > 0 {
			status.Reasons = append(status.Reasons,
				fmt.Sprintf("%s: ยังไม่ได้ archive เกินกำหนด %s", t.Name, strings.Join(row.OverdueMonths, ", ")))
		}
	}

	job := domain.Is("Job", "export-and-drop")
	succeeded, err := s.Job.Runs.One(ctx, domain.Query{
		Where: []domain.Cond{job, domain.Is("Status", "succeeded"), domain.Present("FinishedAt")}, OrderBy: "FinishedAt", Desc: true})
	failedSince := []domain.Cond{job, domain.Is("Status", "failed")}
	switch {
	case err == nil:
		status.LastSuccessfulRunAt = succeeded.FinishedAt
		failedSince = append(failedSince, domain.After("StartedAt", *succeeded.FinishedAt))
	case !isKind(err, domain.KindNotFound):
		return none, err
	}
	failed, err := s.Job.Runs.Count(ctx, failedSince...)
	if err != nil {
		return none, err
	}
	if failed > 0 {
		status.Reasons = append(status.Reasons, fmt.Sprintf("export-and-drop ล้มเหลว %d ครั้งนับจากรอบที่สำเร็จล่าสุด", failed))
	}
	status.Healthy = len(status.Reasons) == 0
	s.cached = &status
	return status, nil
}
