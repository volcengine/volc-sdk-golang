package base

import (
	"net/url"
	"reflect"
	"testing"
)

func TestToUrlValuesOptionalFields(t *testing.T) {
	zero := int32(0)
	minutes := int64(15)
	req := struct {
		LegacyNil   *int32
		LegacyValue *int32
		LegacyFlag  bool
		Unset       *int32 `volcform:"optional"`
		Zero        *int32 `volcform:"optional"`
		Minutes     *int64 `volcform:"optional"`
		Internal    bool   `volcform:"-"`
	}{LegacyValue: &zero, Zero: &zero, Minutes: &minutes, Internal: true}
	want := url.Values{"LegacyNil": {""}, "LegacyValue": {""}, "LegacyFlag": {"false"}, "Zero": {"0"}, "Minutes": {"15"}}
	if got := ToUrlValues(&req); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
