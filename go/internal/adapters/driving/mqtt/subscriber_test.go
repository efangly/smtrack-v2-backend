package mqtt

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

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

func TestPoolTakesABurstWithoutWaitingAndFinishesItOnClose(t *testing.T) {
	p := newPool(2, 100)
	release, done := make(chan struct{}), atomic.Int32{}
	added := make(chan struct{})
	go func() {
		for range 100 {
			p.add(func() { <-release; done.Add(1) })
		}
		close(added)
	}()
	select {
	case <-added:
	case <-time.After(time.Second):
		t.Fatal("the broker was made to wait though the backlog had room")
	}
	close(release)
	p.drain()
	assert.Equal(t, int32(100), done.Load())
}
