package domain

import (
	"fmt"
	"reflect"
)

// Apply writes a patch over an entity, for rows about to be created.
func Apply(entity any, patch Patch) error {
	v := reflect.ValueOf(entity).Elem()
	for name, value := range patch {
		field := v.FieldByName(name)
		if !field.IsValid() {
			return fmt.Errorf("%s has no field %s", v.Type().Name(), name)
		}
		if value == nil {
			if field.Kind() != reflect.Pointer {
				return fmt.Errorf("%s cannot be null", name)
			}
			field.SetZero()
			continue
		}
		rv := reflect.ValueOf(value)
		if field.Kind() == reflect.Pointer && rv.Kind() != reflect.Pointer {
			p := reflect.New(field.Type().Elem())
			p.Elem().Set(rv.Convert(field.Type().Elem()))
			field.Set(p)
			continue
		}
		field.Set(rv.Convert(field.Type()))
	}
	return nil
}
