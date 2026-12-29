package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

var down = errors.New("down")

// The fakes embed their interface: a call the test did not expect panics.
type notificationRows struct {
	ports.Store[domain.Notification]
	created   []domain.Notification
	patch     domain.Patch
	createErr error
	updateErr error
}

func (r *notificationRows) Create(_ context.Context, n *domain.Notification) error {
	if r.createErr != nil {
		return r.createErr
	}
	n.Id = "n1"
	r.created = append(r.created, *n)
	return nil
}

func (r *notificationRows) One(context.Context, domain.Query) (domain.Notification, error) {
	return domain.Notification{Id: "first"}, nil
}

func (r *notificationRows) Count(context.Context, ...domain.Cond) (int, error) { return 1, nil }

func (r *notificationRows) Update(_ context.Context, p domain.Patch, _ ...domain.Cond) (domain.Notification, error) {
	r.patch = p
	return domain.Notification{Id: "n1", DeliveredSse: p["DeliveredSse"].(bool), DeliveredFcm: p["DeliveredFcm"].(bool)}, r.updateErr
}

type oneDevice struct{ ports.Store[domain.Device] }

func (oneDevice) One(context.Context, domain.Query) (domain.Device, error) {
	tenant := "t1"
	return domain.Device{Id: "d1", TenantId: &tenant, DepartmentId: "OPD", StaticName: "Fridge"}, nil
}

type noCache struct{ ports.Cache }

func (noCache) Get(context.Context, string, any) bool { return false }
func (noCache) Set(context.Context, string, any, int) {}
func (noCache) DelPattern(context.Context, string)    {}

type outputs struct {
	mqttErr, pushErr   error
	published, streams int
	pushed             []domain.PushMessage
}

func (o *outputs) PublishNotification(context.Context, string, domain.Notification) error {
	o.published++
	return o.mqttErr
}

func (o *outputs) Push(_ context.Context, m domain.PushMessage) error {
	o.pushed = append(o.pushed, m)
	return o.pushErr
}

func (o *outputs) Broadcast(string, any, domain.Location) { o.streams++ }

func notifications(rows *notificationRows, out *outputs) *Notifications {
	return &Notifications{
		Rows: rows, Devices: oneDevice{}, Cache: noCache{}, PushEnabled: true,
		Assign:    &Assignments{Devices: oneDevice{}, Cache: noCache{}},
		Publisher: out, Pusher: out, Streams: out,
	}
}

var alarm = domain.NotificationInput{Serial: "S1", Message: "PROBE1/TEMP/OVER", Detail: "hot"}

func TestFanOutChannelsAreIndependent(t *testing.T) {
	out := &outputs{mqttErr: down, pushErr: down}
	n, err := notifications(&notificationRows{}, out).Create(context.Background(), alarm)
	require.NoError(t, err)
	assert.Equal(t, 1, out.streams, "SSE still gets it")
	assert.Len(t, out.pushed, 1, "FCM is still tried")
	assert.True(t, n.DeliveredSse)
	assert.False(t, n.DeliveredFcm)
}

func TestFanOutPayload(t *testing.T) {
	rows, out := &notificationRows{}, &outputs{}
	n, err := notifications(rows, out).Create(context.Background(), alarm)
	require.NoError(t, err)
	assert.True(t, n.DeliveredFcm)
	assert.Equal(t, "TEMP", rows.created[0].Category)
	assert.Equal(t, "critical", rows.created[0].Severity)
	assert.Equal(t, domain.PushMessage{
		Serial: "S1", DeviceName: "Fridge", TenantID: "t1", DepartmentID: "OPD",
		Title: "PROBE1/TEMP/OVER", Body: "hot",
		Data: map[string]string{"serial": "S1", "notificationId": "n1"},
	}, out.pushed[0])
}

func TestPushDisabledOnlyStreams(t *testing.T) {
	out := &outputs{}
	s := notifications(&notificationRows{}, out)
	s.PushEnabled = false
	n, err := s.Create(context.Background(), alarm)
	require.NoError(t, err)
	assert.Zero(t, out.published)
	assert.Empty(t, out.pushed)
	assert.Equal(t, 1, out.streams)
	assert.False(t, n.DeliveredFcm)
}

// Failing after the fan-out would make a consumer send everything again.
func TestFlagUpdateFailureIsSwallowed(t *testing.T) {
	out := &outputs{}
	n, err := notifications(&notificationRows{updateErr: down}, out).Create(context.Background(), alarm)
	require.NoError(t, err)
	assert.Equal(t, "n1", n.Id)
	assert.True(t, n.DeliveredSse)
}

func TestReplayIsNotSentAgain(t *testing.T) {
	at := time.Now()
	replay := alarm
	replay.SourceID, replay.CreateAt = "src", &at
	out := &outputs{}
	rows := &notificationRows{createErr: domain.NewError(domain.KindConflict, "duplicate")}
	n, err := notifications(rows, out).Create(context.Background(), replay)
	require.NoError(t, err)
	assert.Equal(t, "first", n.Id)
	assert.Zero(t, out.published+out.streams+len(out.pushed))
}

func TestClassify(t *testing.T) {
	for message, want := range map[string]string{
		"SD/OFF": "SDCARD", "AC/OFF": "PLUG", "AC/ON": "OTHER", "INTERNET/OFF": "INTERNET",
		"PROBE1/TEMP/LOWER": "TEMP", "PROBE1/DOOR1/ON": "DOOR", "DAILY REPORT": "REPORT", "x": "OTHER",
	} {
		got, _ := domain.Classify(message)
		assert.Equal(t, want, got, message)
	}
}
