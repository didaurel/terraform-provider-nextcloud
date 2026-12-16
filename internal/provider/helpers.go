// helpers.go - small helpers shared across resource/data source implementations
package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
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

// defaultsToAttribute plans a string attribute as the value of another
// top-level string attribute (source) whenever it is omitted from the
// configuration — e.g. a display name that defaults to the object's id,
// which is what Nextcloud itself does. A static Default can't express "same
// as another attribute", and Optional+Computed with no default at all would
// silently keep a stale value forever after the attribute is removed from
// the config (Terraform carries the prior state value forward).
type defaultsToAttribute struct {
	source string
}

func (m defaultsToAttribute) Description(ctx context.Context) string {
	return fmt.Sprintf("Defaults to %s when not configured.", m.source)
}

func (m defaultsToAttribute) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m defaultsToAttribute) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var source types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(m.source), &source)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = source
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
