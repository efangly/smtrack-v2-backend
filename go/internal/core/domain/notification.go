package domain

import (
	"strings"
	"time"
)

// Channels of the SSE streams.
var Channels = []string{"telemetry", "notification", "device"}

type NotificationInput struct {
	Serial, Message, Detail, Probe string
	// SourceID and CreateAt come with notifications replayed from elsewhere and
	// make them idempotent.
	SourceID string
	CreateAt *time.Time
}

type NotificationItem struct {
	Notification
	DeviceName *string
}

// NotificationLive is a new notification as the streams show it.
type NotificationLive struct {
	Notification
	DeviceName  *string
	UnreadCount int
}

type DashboardCount struct{ Temp, Door, Internet, Plug, Sdcard int }

// PushMessage is who to push to and what; empty fields are left out.
type PushMessage struct {
	Serial, DeviceName, TenantID, DepartmentID string
	Title, Body                                string
	Data                                       map[string]string
}

// Classify reads the category and severity out of a device's message.
func Classify(message string) (category, severity string) {
	p := strings.Split(message, "/")
	at := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	switch {
	case at(0) == "SD" && at(1) == "OFF":
		return "SDCARD", "warning"
	case at(0) == "AC" && at(1) == "OFF":
		return "PLUG", "warning"
	case at(0) == "INTERNET" && at(1) == "OFF":
		return "INTERNET", "warning"
	case at(1) == "TEMP" && (at(2) == "OVER" || at(2) == "LOWER"):
		return "TEMP", "critical"
	case at(2) == "ON":
		return "DOOR", "warning"
	case strings.Contains(message, "REPORT"):
		return "REPORT", "info"
	}
	return "OTHER", "info"
}
