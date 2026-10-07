package outbound

import (
	"reflect"
	"strconv"
	"strings"
)

// The internal capacity budgets of NFR-CAP-001, as ADR-0003 clause 7 records
// them. They are the budgets this adapter holds itself to, not the service
// maxima, and the in-memory repository refuses a write that exceeds one, so a
// shape that would not fit the table fails here first.
const (
	// MaxItemBytes is the item budget: 256 KiB.
	MaxItemBytes = 262_144
	// MaxTransactionItems is the action budget of one transaction.
	MaxTransactionItems = 50
	// MaxTransactionBytes is the byte budget of one transaction: 2 MiB.
	MaxTransactionBytes = 2 * 1024 * 1024
)

// ItemBytes estimates the stored size of one record the way DynamoDB counts
// an item: for every attribute, the UTF-8 length of its name plus the size of
// its value. A string counts its UTF-8 bytes; a number counts one byte per
// decimal digit plus one, which is at least what DynamoDB charges; a boolean
// or null one byte; a map or list three bytes plus one per element plus its
// elements. Attributes are named by their dynamodbav tag; an omitempty
// attribute holding its zero value, and one tagged "-", are not stored and
// not counted.
//
// It is deliberately an upper-bound estimate: a record it admits fits, and
// WP-2.1 repeats the measurement against the service.
func ItemBytes(record any) int {
	v := reflect.ValueOf(record)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return valueBytes(v)
	}
	total := 0
	for name, field := range storedAttributes(v) {
		total += len(name) + valueBytes(field)
	}
	return total
}

// storedAttributes yields the attributes a struct stores, by name.
func storedAttributes(v reflect.Value) func(func(string, reflect.Value) bool) {
	return func(yield func(string, reflect.Value) bool) {
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := f.Tag.Get("dynamodbav")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" {
				name = f.Name
			}
			value := v.Field(i)
			if strings.Contains(opts, "omitempty") && value.IsZero() {
				continue
			}
			if !yield(name, value) {
				return
			}
		}
	}
}

func valueBytes(v reflect.Value) int {
	switch v.Kind() {
	case reflect.String:
		return len(v.String())
	case reflect.Bool:
		return 1
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return len(strconv.FormatInt(v.Int(), 10)) + 1
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return len(strconv.FormatUint(v.Uint(), 10)) + 1
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return 1
		}
		return valueBytes(v.Elem())
	case reflect.Struct:
		total := 3
		for name, field := range storedAttributes(v) {
			total += len(name) + valueBytes(field) + 1
		}
		return total
	case reflect.Slice, reflect.Array:
		total := 3
		for i := 0; i < v.Len(); i++ {
			total += valueBytes(v.Index(i)) + 1
		}
		return total
	default:
		// A kind no record uses. Counting it as the budget makes the write
		// fail loudly rather than pass unmeasured.
		return MaxItemBytes + 1
	}
}
