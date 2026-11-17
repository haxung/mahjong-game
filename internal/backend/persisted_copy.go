package backend

import "reflect"

// Persisted models are acyclic JSON values. Copy byte slices in bulk rather than
// visiting each event byte; time.Time's unexported immutable state is value-copied.
func copyPersisted[T any](value T) T {
	return copyPersistedValue(reflect.ValueOf(value)).Interface().(T)
}
func copyPersistedValue(value reflect.Value) reflect.Value {
	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.New(value.Type().Elem())
		out.Elem().Set(copyPersistedValue(value.Elem()))
		return out
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.New(value.Type()).Elem()
		out.Set(copyPersistedValue(value.Elem()))
		return out
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		switch value.Type().Elem().Kind() {
		case reflect.Uint8, reflect.String, reflect.Bool, reflect.Int, reflect.Int64, reflect.Uint64:
			reflect.Copy(out, value)
		default:
			for i := 0; i < value.Len(); i++ {
				out.Index(i).Set(copyPersistedValue(value.Index(i)))
			}
		}
		return out
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		it := value.MapRange()
		for it.Next() {
			out.SetMapIndex(it.Key(), copyPersistedValue(it.Value()))
		}
		return out
	case reflect.Struct:
		out := reflect.New(value.Type()).Elem()
		out.Set(value)
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).PkgPath == "" {
				out.Field(i).Set(copyPersistedValue(value.Field(i)))
			}
		}
		return out
	case reflect.Array:
		out := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(copyPersistedValue(value.Index(i)))
		}
		return out
	default:
		return value
	}
}
