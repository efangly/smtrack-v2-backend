package mqtt

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFilter(t *testing.T) {
	assert.Equal(t, "$share/g-diag/devices/+/event", Filter("devices/+/event", "g", "-diag"))
	assert.Equal(t, "devices/+/log", Filter("devices/+/log", "none", "-diag"))
}

func TestHandleSurvivesBadMessages(t *testing.T) {
	seen := ""
	h := func(_ context.Context, serial string, _ map[string]any) error { seen = serial; return nil }
	assert.NoError(t, handle(h, "devices/S1/log", []byte(`{}`)))
	assert.Equal(t, "S1", seen)
	assert.Error(t, handle(h, "devices/S1/log", []byte(`nope`)))
	assert.Error(t, handle(func(context.Context, string, map[string]any) error { panic("boom") }, "devices/S1/log", []byte(`{}`)))
}
