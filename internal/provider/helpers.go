// helpers.go - small helpers shared across resource/data source implementations
package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

// stringOrEnv returns v's configured value if set, otherwise the given
// environment variable — the standard Terraform provider convention for
// connection/credential attributes, so acceptance tests (and real usage)
// don't need secrets inlined in HCL.
func stringOrEnv(v types.String, envVar string) string {
	if !v.IsNull() && v.ValueString() != "" {
		return v.ValueString()
	}
	return os.Getenv(envVar)
}

// mapHasUnknownElement reports whether any value in m is unknown, even when
// m itself is known (e.g. headers = { "X-Bypass" = random_password.x.result }
// — the map is known at plan time, but that one element isn't). A fully
// unknown map has no elements and returns false: callers check m.IsUnknown()
// separately for that case.
func mapHasUnknownElement(m types.Map) bool {
	for _, v := range m.Elements() {
		if v.IsUnknown() {
			return true
		}
	}
	return false
}

// extractStringMap converts a types.Map of strings to map[string]string.
func extractStringMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if m.IsNull() || m.IsUnknown() {
		return map[string]string{}, diags
	}

	elements := make(map[string]types.String, len(m.Elements()))
	diags.Append(m.ElementsAs(ctx, &elements, false)...)

	values := make(map[string]string, len(elements))
	for k, v := range elements {
		values[k] = v.ValueString()
	}

	return values, diags
}

// clientFromProviderData extracts the configured *client.Client from
// providerData, appending a diagnostic error if it's of the wrong type.
// Every resource/data source's Configure method needs exactly this check.
// kind is "Resource" or "Data Source". A nil providerData (provider not
// configured yet, e.g. during validate) returns a nil client and no error.
func clientFromProviderData(providerData any, kind string) (*client.Client, diag.Diagnostics) {
	var diags diag.Diagnostics

	if providerData == nil {
		return nil, diags
	}

	c, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError(
			fmt.Sprintf("Unexpected %s Configure Type", kind),
			fmt.Sprintf("Expected *client.Client, got: %T", providerData),
		)
		return nil, diags
	}

	return c, diags
}
