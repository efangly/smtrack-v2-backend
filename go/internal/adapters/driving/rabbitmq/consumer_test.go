package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"syscall"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/assert"
)

type acks struct{ acked, nacked, requeued int }

func (a *acks) Ack(uint64, bool) error { a.acked++; return nil }
func (a *acks) Nack(_ uint64, _, requeue bool) error {
	a.nacked++
	if requeue {
		a.requeued++
	}
	return nil
}
func (a *acks) Reject(uint64, bool) error { return nil }

func TestDispatch(t *testing.T) {
	delays := []time.Duration{0, 0, 0}
	for name, c := range map[string]struct {
		body          string
		failures      []error
		calls         int
		acked, nacked int
	}{
		"success":          {body: `{"pattern":"p","data":{}}`, calls: 1, acked: 1},
		"bad message":      {body: `{"pattern":"p","data":{}}`, failures: []error{errors.New("invalid")}, calls: 1, nacked: 1},
		"transient":        {body: `{"pattern":"p","data":{}}`, failures: []error{syscall.ECONNRESET}, calls: 2, acked: 1},
		"transient always": {body: `{"pattern":"p","data":{}}`, failures: []error{syscall.ECONNRESET, syscall.ECONNRESET, syscall.ECONNRESET, syscall.ECONNRESET}, calls: 4, nacked: 1},
		"unknown pattern":  {body: `{"pattern":"other","data":{}}`, nacked: 1},
		"not JSON":         {body: `nope`, nacked: 1},
	} {
		calls, got := 0, &acks{}
		handlers := map[string]Handler{"p": func(context.Context, json.RawMessage) error {
			calls++
			if calls <= len(c.failures) {
				return c.failures[calls-1]
			}
			return nil
		}}
		dispatch(context.Background(), "q", handlers, amqp.Delivery{Acknowledger: got, Body: []byte(c.body)}, delays)
		assert.Equal(t, c.calls, calls, name)
		assert.Equal(t, c.acked, got.acked, name)
		assert.Equal(t, c.nacked, got.nacked, name)
		assert.Zero(t, got.requeued, name)
	}
}

func TestRedact(t *testing.T) {
	assert.JSONEq(t, `{"a":[{"Password":"[redacted]","ok":1}],"token":null}`,
		Redact(json.RawMessage(`{"a":[{"Password":"x","ok":1}],"token":null}`)))
}

func TestProbeChannel(t *testing.T) {
	for message, want := range map[string]string{
		"PROBE1/TEMP/OVER": "1", "2/DOOR/ON": "2", "TEMP/OVER": "", "AC/OFF": "", "": "",
	} {
		assert.Equal(t, want, ProbeChannel(message), message)
	}
}
