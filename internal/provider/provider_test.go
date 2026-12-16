// provider_test.go - Shared harness for acceptance tests
//
// The provider is served directly in memory (protocol v6), not through a
// compiled binary or dev_overrides — the standard terraform-plugin-testing
// approach. Acceptance tests need a THROWAWAY Nextcloud instance: they
// create and delete real users, groups, folders...
package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

// testAccProtoV6ProviderFactories registers the provider under the name
// "nextcloud", exactly as in a real .tf file's required_providers.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"nextcloud": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck fails fast with a clear message instead of letting the
// first test fail on an opaque connection error.
func testAccPreCheck(t *testing.T) {
	for _, v := range []string{"NEXTCLOUD_ENDPOINT", "NEXTCLOUD_USERNAME", "NEXTCLOUD_PASSWORD"} {
		if os.Getenv(v) == "" {
			t.Fatalf("%s must be set for acceptance tests", v)
		}
	}
}

// testAccProviderConfig generates the "provider" HCL block — prefix every
// test step's config with this. Empty on purpose: the provider reads the
// NEXTCLOUD_* environment variables itself (see provider.go's Configure).
func testAccProviderConfig() string {
	return `
provider "nextcloud" {}
`
}

// testAccClient builds an API client directly, bypassing Terraform — used by
// each resource test's CheckDestroy to verify the object is actually gone
// from the API, not just absent from state.
func testAccClient() *client.Client {
	return client.New(os.Getenv("NEXTCLOUD_ENDPOINT"), os.Getenv("NEXTCLOUD_USERNAME"), os.Getenv("NEXTCLOUD_PASSWORD"))
}
