package services

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

func TestCSVStatsCountsRecordsNotLines(t *testing.T) {
	stats := newCSVStats()
	// Written in two parts, split inside a quoted newline.
	for _, part := range []string{"id,detail\n1,\"two\n", "lines, \"\"quoted\"\"\"\n2,x\n"} {
		_, err := io.WriteString(stats, part)
		require.NoError(t, err)
	}
	assert.Equal(t, 2, stats.rows())
	assert.Len(t, stats.sum(), 64)
}

func TestArchiveMonths(t *testing.T) {
	logs, ok := domain.ArchiveTableNamed(domain.LogDays)
	require.True(t, ok)
	assert.Equal(t, "log-days/2026/02/log-days-2026-02.csv.gz", logs.ObjectKey("2026-02"))
	assert.Equal(t, "log-days/2026/02/log-days-2026-02.meta.json", logs.MetaKey("2026-02"))
	assert.False(t, domain.IsMonth("2026-13"))
	assert.Len(t, domain.LegacyLogDayColumns, 18)
	assert.NotContains(t, domain.LegacyLogDayColumns, "device_id")
	// Whole months, reaching back at least 30 days.
	for now, want := range map[time.Time]string{
		time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC):  "2026-07",
		time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC): "2026-08",
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC):  "2026-01",
	} {
		assert.Equal(t, want, domain.MonthOf(domain.HotWindowStart(now)), now)
	}
	assert.Equal(t, []string{"2025-12", "2026-01"}, domain.MonthsBetween(domain.MonthStart("2025-12"), domain.MonthStart("2026-02")))
}

func TestDownsampleKeepsSpikes(t *testing.T) {
	points := make([]domain.LogDay, 2000)
	for i := range points {
		points[i].Battery = i
	}
	points[777].TempDisplay, points[1500].HumidityDisplay = 99, -5

	out := downsample(points, maxMobilePoints)
	assert.LessOrEqual(t, len(out), maxMobilePoints)
	kept := map[int]bool{}
	for i, p := range out {
		kept[p.Battery] = true
		if i > 0 {
			assert.Greater(t, p.Battery, out[i-1].Battery, "order is kept")
		}
	}
	assert.True(t, kept[0] && kept[1999] && kept[777] && kept[1500])
	assert.Len(t, downsample(points[:300], maxMobilePoints), 300)
}
