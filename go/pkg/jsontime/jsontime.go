// Package jsontime writes times the way the API always has: JavaScript's
// Date.toJSON, UTC with exactly three fraction digits.
package jsontime

import "time"

const Layout = "2006-01-02T15:04:05.000Z"

// Time is a response field. Use *Time for nullable ones.
type Time time.Time

func (t Time) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, len(Layout)+2)
	b = append(b, '"')
	b = time.Time(t).UTC().AppendFormat(b, Layout)
	return append(b, '"'), nil
}

func Format(t time.Time) string { return t.UTC().Format(Layout) }

// Ptr converts a nullable time.
func Ptr(t *time.Time) *Time {
	if t == nil {
		return nil
	}
	v := Time(*t)
	return &v
}
