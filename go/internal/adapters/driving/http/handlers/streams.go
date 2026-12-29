package handlers

import (
	"bufio"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/stream"
	"github.com/efangly/smtrack-backend/internal/core/domain"
)

const heartbeat = 30 * time.Second

type Streams struct{ Hub *stream.Hub }

func (h *Streams) Telemetry(c fiber.Ctx) error {
	return h.open(c, []string{"telemetry"}, "telemetry")
}

func (h *Streams) Notifications(c fiber.Ctx) error {
	return h.open(c, []string{"notification"}, "notification")
}

func (h *Streams) Devices(c fiber.Ctx) error { return h.open(c, []string{"device"}, "device") }

// Multi carries several channels over one connection, because browsers allow
// only a few per host.
func (h *Streams) Multi(c fiber.Ctx) error {
	var requested, unknown []string
	for _, name := range strings.Split(c.Query("channels"), ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		requested = append(requested, name)
		if !slices.Contains(domain.Channels, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return domain.NewError(domain.KindInvalid, fmt.Sprintf("channel ไม่ถูกต้อง: %s (รองรับ: %s)",
			strings.Join(unknown, ", "), strings.Join(domain.Channels, ", ")))
	}
	if len(requested) == 0 {
		requested = domain.Channels
	}
	return h.open(c, requested, "multi")
}

func (h *Streams) open(c fiber.Ctx, channels []string, label string) error {
	c.Set(fiber.HeaderContentType, "text/event-stream")
	c.Set(fiber.HeaderConnection, "keep-alive")
	c.Set(fiber.HeaderCacheControl, "private, no-cache, no-store, must-revalidate, max-age=0, no-transform")
	c.Set(fiber.HeaderPragma, "no-cache")
	c.Set("Expire", "0")
	// Nginx buffers responses otherwise.
	c.Set("X-Accel-Buffering", "no")

	scope := scope(c)
	// Subscribe before answering, so nothing is lost after the headers.
	client := h.Hub.Subscribe(scope, channels, label)

	// The writer runs after this handler returned: it must not touch c.
	return c.SendStreamWriter(func(w *bufio.Writer) {
		defer h.Hub.Unsubscribe(client)
		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()

		id := 0
		send := func(e stream.Event) bool {
			data, err := json.Marshal(e.Data)
			if err != nil {
				return true
			}
			id++
			fmt.Fprintf(w, "event: %s\nid: %d\ndata: %s\n\n", e.Name, id, data)
			return w.Flush() == nil
		}
		if _, err := w.WriteString("\n"); err != nil || w.Flush() != nil {
			return
		}
		for {
			select {
			case <-h.Hub.Done():
				return
			case e := <-client.Events():
				if !send(h.Hub.Render(client, e)) {
					return
				}
			case <-ticker.C:
				if !send(stream.Event{Name: "heartbeat", Data: map[string]int64{"ts": time.Now().UnixMilli()}}) {
					return
				}
			}
		}
	})
}
