package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

func TestDiffSnapshots(t *testing.T) {
	diff, err := diffSnapshots(
		json.RawMessage(`{"id":"1","updateAt":"a","name":"old","gone":1,"same":{"x":1}}`),
		json.RawMessage(`{"id":"2","updateAt":"b","name":null,"added":true,"same":{"x":1}}`),
	)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"name":  map[string]any{"from": "old", "to": nil},
		"gone":  map[string]any{"from": 1.0},
		"added": map[string]any{"to": true},
	}, diff)
}

func TestApply(t *testing.T) {
	probe := newProbe("d")
	require.NoError(t, domain.Apply(&probe, domain.Patch{"TempMax": 8.0, "Name": nil, "Position": "top"}))
	assert.Equal(t, 8.0, probe.TempMax)
	assert.Nil(t, probe.Name)
	assert.Equal(t, "top", *probe.Position)

	assert.Error(t, domain.Apply(&probe, domain.Patch{"TempMin": nil}), "a required column cannot be cleared")
}

func TestBusIsolatesSubscribers(t *testing.T) {
	bus := NewBus()
	calls := 0
	bus.Subscribe(func(context.Context, domain.Event) error { return errors.New("down") }, domain.ProbeChanged)
	bus.Subscribe(func(context.Context, domain.Event) error { calls++; return nil }, domain.ProbeChanged)

	bus.Publish(context.Background(), domain.Event{Kind: domain.ProbeChanged})
	bus.Publish(context.Background(), domain.Event{Kind: domain.ConfigChanged})
	assert.Equal(t, 1, calls)
}
