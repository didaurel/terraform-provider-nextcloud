package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// TestResourceSchemasAreValid catches schema mistakes the compiler can't
// (e.g. a write-only attribute under a computed or set-nested parent),
// which the framework otherwise only reports once Terraform plans against
// the resource — i.e. not before an acceptance test.
func TestResourceSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	p := &NextcloudProvider{}
	for _, newResource := range p.Resources(ctx) {
		r := newResource()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "nextcloud"}, &meta)

		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		resp.Diagnostics.Append(resp.Schema.ValidateImplementation(ctx)...)
		for _, d := range resp.Diagnostics.Errors() {
			t.Errorf("%s: %s: %s", meta.TypeName, d.Summary(), d.Detail())
		}
	}
}
