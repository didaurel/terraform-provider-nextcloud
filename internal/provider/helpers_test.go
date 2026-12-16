package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestMapHasUnknownElement(t *testing.T) {
	cases := []struct {
		name string
		m    types.Map
		want bool
	}{
		{"null map", types.MapNull(types.StringType), false},
		{"fully unknown map (caught by IsUnknown instead)", types.MapUnknown(types.StringType), false},
		{"all known", types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringValue("x")}), false},
		{"one unknown element", types.MapValueMust(types.StringType, map[string]attr.Value{
			"a": types.StringValue("x"),
			"b": types.StringUnknown(),
		}), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mapHasUnknownElement(tc.m); got != tc.want {
				t.Errorf("mapHasUnknownElement() = %v, want %v", got, tc.want)
			}
		})
	}
}
