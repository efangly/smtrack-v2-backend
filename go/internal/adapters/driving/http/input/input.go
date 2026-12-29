// Package input validates requests the way the NestJS ValidationPipe did:
// unknown fields are dropped and every failed rule adds its message.
package input

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

type Type int

const (
	String Type = iota
	Number
	Int
	Bool
	// ISODate is a string that must hold a date, stored as a time.
	ISODate
	// Date is converted the way `new Date(value)` is.
	Date
	// FormInt and FormBool come from multipart, where everything is text.
	FormInt
	FormBool
)

type Field struct {
	Name     string
	Type     Type
	Required bool
	NotEmpty bool
	MaxLen   int
	Enum     []string
}

// Fields derived with Partial are all optional.
type Schema []Field

func Partial(s Schema) Schema {
	out := slices.Clone(s)
	for i := range out {
		out[i].Required = false
	}
	return out
}

func goName(name string) string {
	r := []rune(name)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// Parse returns the accepted fields under their entity names.
func (s Schema) Parse(body map[string]any) (domain.Patch, error) {
	patch := domain.Patch{}
	var failures []string
	for _, f := range s {
		raw, present := body[f.Name]
		// An empty date means "not given".
		if f.Type == Date && !f.Required && (raw == nil || raw == "") {
			continue
		}
		if !f.Required && raw == nil {
			if present {
				patch[goName(f.Name)] = nil
			}
			continue
		}
		value, messages := f.check(raw)
		if len(messages) > 0 {
			failures = append(failures, messages...)
			continue
		}
		patch[goName(f.Name)] = value
	}
	if len(failures) > 0 {
		return nil, domain.Invalid(failures...)
	}
	return patch, nil
}

var isoLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04Z07:00", "2006-01-02T15:04", "2006-01-02"}

func parseDate(s string) (time.Time, bool) {
	for _, layout := range isoLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// check converts one value; messages come in class-validator's order, which is
// the reverse of the order the decorators are written in.
func (f Field) check(raw any) (any, []string) {
	var messages []string
	fail := func(format string, args ...any) { messages = append(messages, f.Name+" "+fmt.Sprintf(format, args...)) }
	if f.MaxLen > 0 {
		if s, ok := raw.(string); !ok || utf8.RuneCountInString(s) > f.MaxLen {
			fail("must be shorter than or equal to %d characters", f.MaxLen)
		}
	}
	if f.NotEmpty && (raw == nil || raw == "") {
		fail("should not be empty")
	}
	value := raw
	switch {
	case f.Enum != nil:
		if s, ok := raw.(string); !ok || !slices.Contains(f.Enum, s) {
			fail("must be one of the following values: %s", strings.Join(f.Enum, ", "))
		}
	case f.Type == String:
		if _, ok := raw.(string); !ok {
			fail("must be a string")
		}
	case f.Type == Bool:
		if _, ok := raw.(bool); !ok {
			fail("must be a boolean value")
		}
	case f.Type == FormBool:
		// "true" or true; anything else sent is false, but not sending it fails.
		if raw == nil {
			fail("must be a boolean value")
		}
		value = raw == true || raw == "true"
	case f.Type == Number:
		if _, ok := raw.(float64); !ok {
			fail("must be a number conforming to the specified constraints")
		}
	case f.Type == Int, f.Type == FormInt:
		n, ok := raw.(float64)
		if f.Type == FormInt {
			n, ok = toNumber(raw)
		}
		if !ok || n != math.Trunc(n) || math.IsInf(n, 0) {
			fail("must be an integer number")
		}
		value = int(n)
	case f.Type == ISODate:
		s, ok := raw.(string)
		t, valid := parseDate(s)
		if !ok || !valid {
			fail("must be a valid ISO 8601 date string")
		}
		value = t
	case f.Type == Date:
		var t time.Time
		var valid bool
		switch v := raw.(type) {
		case string:
			t, valid = parseDate(v)
		case float64:
			t, valid = time.UnixMilli(int64(v)).UTC(), true
		}
		if !valid {
			fail("must be a Date instance")
		}
		value = t
	}
	return value, messages
}

// toNumber is JavaScript's Number().
func toNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, true
		}
		n, err := strconv.ParseFloat(s, 64)
		return n, err == nil && !math.IsNaN(n)
	}
	return 0, false
}

// PageRules reads ?page and ?limit, appending to failures.
func PageRequest(query map[string]string) (domain.PageRequest, []string) {
	p := domain.PageRequest{Page: 1, Limit: 20}
	var failures []string
	read := func(name string, into *int, max int) {
		raw, ok := query[name]
		if !ok {
			return
		}
		n, ok := toNumber(raw)
		integer := ok && n == math.Trunc(n)
		if max > 0 && !(ok && n <= float64(max)) {
			failures = append(failures, fmt.Sprintf("%s must not be greater than %d", name, max))
		}
		if !(ok && n >= 1) {
			failures = append(failures, name+" must not be less than 1")
		}
		if !integer {
			failures = append(failures, name+" must be an integer number")
			return
		}
		*into = int(n)
	}
	read("page", &p.Page, 0)
	read("limit", &p.Limit, 100)
	return p, failures
}
