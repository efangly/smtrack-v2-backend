package database

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type Reports struct{ db *gorm.DB }

var _ ports.Reports = Reports{}

func NewReports(db *gorm.DB) Reports { return Reports{db} }

func (r Reports) DailyRollup(ctx context.Context, deviceID string, days int) ([]domain.DailyRollup, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT time_bucket('1 day', l."send_time") AS day,
			l."device_id", l."probe_id", l."probe", p."name",
			AVG(l."temp"), MIN(l."temp"), MAX(l."temp"), COUNT(*)::int
		FROM "log_days" l
		LEFT JOIN "probes" p ON p."id" = l."probe_id"
		WHERE l."device_id" = ?
			AND l."send_time" >= (NOW() AT TIME ZONE 'UTC') - (? || ' days')::interval
		GROUP BY day, l."device_id", l."probe_id", l."probe", p."name"
		ORDER BY day DESC, l."probe" ASC`, deviceID, strconv.Itoa(days)).Rows()
	if err != nil {
		return nil, TranslateError(err)
	}
	defer rows.Close()
	out := []domain.DailyRollup{}
	for rows.Next() {
		var d domain.DailyRollup
		if err := rows.Scan(&d.Day, &d.DeviceId, &d.ProbeId, &d.Channel, &d.Name, &d.AvgTemp, &d.MinTemp, &d.MaxTemp, &d.Samples); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r Reports) LatestPerProbe(ctx context.Context, probeIDs []string, since time.Time) (map[string]domain.LogDay, error) {
	out := map[string]domain.LogDay{}
	if len(probeIDs) == 0 {
		return out, nil
	}
	var rows []LogDaysRow
	err := r.db.WithContext(ctx).Raw(`SELECT DISTINCT ON ("probe_id") * FROM "log_days"
		WHERE "probe_id" IN ? AND "send_time" >= ?
		ORDER BY "probe_id", "send_time" DESC`, probeIDs, since).Scan(&rows).Error
	for _, row := range rows {
		out[*row.ProbeId] = domain.LogDay(row)
	}
	return out, TranslateError(err)
}

func (r Reports) NotificationCounts(ctx context.Context, deviceIDs []string, since time.Time) (map[string]int, error) {
	var rows []struct {
		DeviceID string `gorm:"column:device_id"`
		N        int
	}
	err := r.db.WithContext(ctx).Raw(`SELECT "device_id", count(*) AS n FROM "notifications"
		WHERE "device_id" IN ? AND "create_at" >= ? GROUP BY "device_id"`, deviceIDs, since).Scan(&rows).Error
	out := map[string]int{}
	for _, row := range rows {
		out[row.DeviceID] = row.N
	}
	return out, TranslateError(err)
}
