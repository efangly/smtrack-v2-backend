// Package wire turns domain entities into the JSON clients know: field names
// with a lower-case first letter, embedded structs flattened, and times as
// JavaScript writes them. It keeps tags out of the domain.
package wire

import (
	"encoding/json"
	"reflect"
	"time"
	"unicode"

	"github.com/efangly/smtrack-backend/pkg/jsontime"
)

// Value returns v ready for json.Marshal.
func Value(v any) any { return walk(reflect.ValueOf(v)) }

// Encode is Value, marshalled.
func Encode(v any) (json.RawMessage, error) { return json.Marshal(Value(v)) }

var (
	timeType = reflect.TypeFor[time.Time]()
	rawType  = reflect.TypeFor[json.RawMessage]()
)

func walk(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	switch v.Type() {
	case timeType:
		return jsontime.Time(v.Interface().(time.Time))
	case rawType:
		if v.Len() == 0 {
			return nil
		}
		return v.Interface()
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return walk(v.Elem())
	case reflect.Struct:
		out := map[string]any{}
		fields(v, out)
		return out
	case reflect.Slice:
		if v.IsNil() {
			return nil
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = walk(v.Index(i))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return nil
		}
		out := map[string]any{}
		for it := v.MapRange(); it.Next(); {
			out[it.Key().String()] = walk(it.Value())
		}
		return out
	default:
		return v.Interface()
	}
}

func fields(v reflect.Value, out map[string]any) {
	for i := range v.NumField() {
		f := v.Type().Field(i)
		switch {
		case f.Anonymous && f.Type.Kind() == reflect.Struct:
			fields(v.Field(i), out)
		case f.IsExported():
			name := []rune(f.Name)
			name[0] = unicode.ToLower(name[0])
			out[string(name)] = walk(v.Field(i))
		}
	}
}
