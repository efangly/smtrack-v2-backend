package wire

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

func TestEncode(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got, err := Encode(domain.DeviceView{Device: domain.Device{Id: "d", CreateAt: at, UpdateAt: at}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"d","serial":null,"staticName":"","tenantId":null,"departmentId":"","name":null,
		"status":false,"seq":0,"location":null,"position":null,"positionPic":null,"remark":null,"online":false,
		"tag":null,"createAt":"2026-01-02T03:04:05.000Z","updateAt":"2026-01-02T03:04:05.000Z","hardware":null}`, string(got))
}

func TestFieldNamesWithAcronyms(t *testing.T) {
	m := Value(domain.Config{}).(map[string]any)
	for _, key := range []string{"simSP", "ipEth", "dhcpEth", "ssid", "dns", "macEth"} {
		assert.Contains(t, m, key)
	}
}
