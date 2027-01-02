package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

// terraform-plugin-testing can't check warnings, so these call ModifyPlan
// directly.

// testModifyPlan runs r's ModifyPlan; a nil state or plan is a null one.
func testModifyPlan(t *testing.T, r resource.ResourceWithModifyPlan, state, plan map[string]any) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()
	var s resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &s)
	null := tftypes.NewValue(s.Schema.Type().TerraformType(ctx), nil)

	st := tfsdk.State{Schema: s.Schema, Raw: null}
	for k, v := range state {
		if d := st.SetAttribute(ctx, path.Root(k), v); d.HasError() {
			t.Fatal(d)
		}
	}
	pl := tfsdk.Plan{Schema: s.Schema, Raw: null}
	for k, v := range plan {
		if d := pl.SetAttribute(ctx, path.Root(k), v); d.HasError() {
			t.Fatal(d)
		}
	}
	resp := resource.ModifyPlanResponse{Plan: pl}
	r.ModifyPlan(ctx, resource.ModifyPlanRequest{State: st, Plan: pl}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.Diagnostics
}

func TestOIDCProviderIdentityWarnings(t *testing.T) {
	const claim, format = "User identity claim change", "User id format change"
	id := func(uid string, unique, based bool) map[string]any {
		return map[string]any{"mapping_uid": uid, "unique_uid": unique, "provider_based_id": based}
	}
	for _, tc := range []struct {
		name        string
		state, plan map[string]any
		want        []string
	}{
		{"create", nil, id("email", false, false), nil},
		{"destroy", id("email", false, false), nil, nil},
		{"unchanged", id("email", false, false), id("email", false, false), nil},
		{"claim", id("sub", true, false), id("email", true, false), []string{claim}},
		{"empty claim is sub", id("", true, false), id("sub", true, false), nil},
		{"unique_uid", id("email", true, false), id("email", false, false), []string{format}},
		{"provider_based_id", id("email", false, false), id("email", false, true), []string{format}},
		{"provider_based_id has no effect with unique_uid", id("email", true, false), id("email", true, true), nil},
		{"both", id("", true, false), id("email", false, false), []string{claim, format}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, d := range testModifyPlan(t, &userOIDCProviderResource{}, tc.state, tc.plan) {
				got = append(got, d.Summary())
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("warnings = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAppConfigTakeoverWarning(t *testing.T) {
	cfg := map[string]any{"app_id": "core", "key": "shareapi_allow_links", "value": "no"}
	for _, tc := range []struct {
		name    string
		current string
		status  int
		state   map[string]any
		want    int
	}{
		{"already set", "s3cret-value", http.StatusOK, nil, 1},
		{"not set", "", http.StatusOK, nil, 0},
		{"already managed", "s3cret-value", http.StatusOK, cfg, 0},
		{"unreadable doesn't block the plan", "", http.StatusForbidden, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("%s during plan", r.Method)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"data":"`+tc.current+`"}}}`)
			}))
			defer srv.Close()
			diags := testModifyPlan(t, &appConfigResource{client: client.New(srv.URL, "admin", "x")}, tc.state, cfg)
			if len(diags) != tc.want {
				t.Fatalf("got %d warnings, want %d: %v", len(diags), tc.want, diags)
			}
			if tc.want > 0 && strings.Contains(diags[0].Detail(), tc.current) {
				t.Errorf("the warning leaks the current value: %s", diags[0].Detail())
			}
		})
	}
	// Provider not configured yet (e.g. unknown endpoint): no crash.
	testModifyPlan(t, &appConfigResource{}, nil, cfg)
}
