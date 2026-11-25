package review

import (
	"reflect"
	"strings"
	"testing"
)

// A tiny stand-in for the testify subset the column tests use (the module has
// no testify dependency).
type asserter struct{ fatal bool }

var (
	assert  = asserter{}
	require = asserter{fatal: true}
)

func (a asserter) fail(t *testing.T, format string, args ...any) {
	t.Helper()
	if a.fatal {
		t.Fatalf(format, args...)
	}
	t.Errorf(format, args...)
}

func (a asserter) Equal(t *testing.T, want, got any, _ ...any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		a.fail(t, "not equal\nwant: %#v\n got: %#v", want, got)
	}
}

func (a asserter) True(t *testing.T, v bool, _ ...any) {
	t.Helper()
	if !v {
		a.fail(t, "expected true")
	}
}

func (a asserter) False(t *testing.T, v bool, _ ...any) {
	t.Helper()
	if v {
		a.fail(t, "expected false")
	}
}

func isEmptyVal(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map, reflect.String:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

func (a asserter) Empty(t *testing.T, v any, _ ...any) {
	t.Helper()
	if !isEmptyVal(v) {
		a.fail(t, "expected empty, got %#v", v)
	}
}

func (a asserter) NotEmpty(t *testing.T, v any, _ ...any) {
	t.Helper()
	if isEmptyVal(v) {
		a.fail(t, "expected non-empty")
	}
}

func (a asserter) Nil(t *testing.T, v any, _ ...any) {
	t.Helper()
	if !isEmptyVal(v) {
		a.fail(t, "expected nil, got %#v", v)
	}
}

func (a asserter) NotNil(t *testing.T, v any, _ ...any) {
	t.Helper()
	if v == nil || (reflect.ValueOf(v).Kind() == reflect.Pointer && reflect.ValueOf(v).IsNil()) {
		a.fail(t, "expected non-nil")
	}
}

func (a asserter) NoError(t *testing.T, err error, _ ...any) {
	t.Helper()
	if err != nil {
		a.fail(t, "unexpected error: %v", err)
	}
}

func (a asserter) Len(t *testing.T, v any, n int, _ ...any) {
	t.Helper()
	if l := reflect.ValueOf(v).Len(); l != n {
		a.fail(t, "len %d, want %d", l, n)
	}
}

func (a asserter) contains(v, item any) bool {
	if sv, ok := v.(string); ok {
		return strings.Contains(sv, item.(string))
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		return rv.MapIndex(reflect.ValueOf(item)).IsValid()
	case reflect.Slice:
		for i := 0; i < rv.Len(); i++ {
			if reflect.DeepEqual(rv.Index(i).Interface(), item) {
				return true
			}
		}
	}
	return false
}

func (a asserter) Contains(t *testing.T, v, item any, _ ...any) {
	t.Helper()
	if !a.contains(v, item) {
		a.fail(t, "%#v does not contain %#v", v, item)
	}
}

func (a asserter) NotContains(t *testing.T, v, item any, _ ...any) {
	t.Helper()
	if a.contains(v, item) {
		a.fail(t, "%#v contains %#v", v, item)
	}
}
