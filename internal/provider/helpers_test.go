package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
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

func TestSameEmail(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"Alice.Martin@Example.com", "alice.martin@example.com", true},
		{"alice@example.com", "bob@example.com", false},
		{"", "alice@example.com", false},
	} {
		if got := sameEmail(tc.a, tc.b); got != tc.want {
			t.Errorf("sameEmail(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSharePermissions(t *testing.T) {
	link, user := client.ShareTypeLink, client.ShareTypeUser
	for _, tc := range []struct {
		name      string
		shareType int
		prior     types.Int64
		api, want int64
	}{
		{"link, share bit added by Nextcloud", link, types.Int64Value(1), 17, 1},
		{"link, federation disabled", link, types.Int64Value(1), 1, 1},
		{"link, real drift", link, types.Int64Value(1), 31, 31},
		{"link, file drop changed to read", link, types.Int64Value(4), 17, 17},
		{"link, file drop never gets the share bit", link, types.Int64Value(4), 20, 20},
		{"link, server default", link, types.Int64Unknown(), 17, 17},
		{"link, import", link, types.Int64Null(), 17, 17},
		{"user, resharing added is drift", user, types.Int64Value(1), 17, 17},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sharePermissions(&client.Share{ShareType: tc.shareType, Permissions: tc.api}, tc.prior)
			if got.ValueInt64() != tc.want {
				t.Errorf("got %s, want %d", got, tc.want)
			}
		})
	}
}

func TestStorageRequestSecret(t *testing.T) {
	model := func(key types.String, version types.Int64) *externalStorageModel {
		return &externalStorageModel{S3: &s3StorageModel{
			AccessKey: key, SecretKeyWO: types.StringValue("new-secret"), SecretKeyWOVersion: version,
		}}
	}
	k1, k2, v1, v2 := types.StringValue("K1"), types.StringValue("K2"), types.Int64Value(1), types.Int64Value(2)
	for _, tc := range []struct {
		name        string
		prior, plan *externalStorageModel
		want        string
	}{
		{"create", nil, model(k1, v1), "new-secret"},
		{"nothing changed", model(k1, v1), model(k1, v1), client.UnmodifiedSecret},
		{"version bumped", model(k1, v1), model(k1, v2), "new-secret"},
		{"access key changed alone", model(k1, v1), model(k2, v1), "new-secret"},
		{"from the default chain", model(types.StringNull(), types.Int64Null()), model(k1, types.Int64Null()), "new-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, diags := storageRequest(context.Background(), tc.plan, tc.plan, tc.prior)
			if diags.HasError() {
				t.Fatal(diags)
			}
			if got := req.BackendOptions["secret"]; got != tc.want {
				t.Errorf("secret = %v, want %q", got, tc.want)
			}
		})
	}
}
