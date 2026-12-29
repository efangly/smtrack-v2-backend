package input

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeviceTime(t *testing.T) {
	for in, want := range map[string]string{
		"2026-08-01 10:00:00":      "2026-08-01T10:00:00+07:00",
		"2026-08-01T10:00:00Z":     "2026-08-01T10:00:00+07:00",
		"2026-08-01T10:00:00-0500": "2026-08-01T10:00:00+07:00",
		"2026-08-01 10:00":         "2026-08-01T10:00+07:00",
		"not-a-date":               "not-a-date",
	} {
		assert.Equal(t, want, DeviceTime(in), in)
	}
}

func TestTelemetryMessage(t *testing.T) {
	patch, err := CreateTelemetry.Parse(map[string]any{"sendTime": "2026-08-05 09:06:24", "battery": 4.6, "extra": 1.0})
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 8, 5, 2, 6, 24, 0, time.UTC), patch["SendTime"])
	assert.Equal(t, 5, patch["Battery"])
	assert.NotContains(t, patch, "Extra")
}
