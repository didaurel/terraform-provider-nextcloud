package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// user_oidc fetches and validates the discovery document on every
// create/update, so tests need a real, publicly reachable one; no valid
// client credentials are needed just to register a provider.
const testAccOIDCDiscovery = "https://accounts.google.com/.well-known/openid-configuration"

func testAccOIDCProviderConfig(name, identifier, body string) string {
	return fmt.Sprintf(`
resource "nextcloud_user_oidc_provider" %q {
  identifier         = %q
  discovery_endpoint = %q
%s
}
`, name, identifier, testAccOIDCDiscovery, body)
}

func testAccCheckOIDCProviderDestroy(s *terraform.State) error {
	c := testAccClient()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "nextcloud_user_oidc_provider" {
			continue
		}
		p, err := c.GetOIDCProviderByIdentifier(context.Background(), rs.Primary.Attributes["identifier"])
		if err != nil {
			return err
		}
		if p != nil {
			return fmt.Errorf("OIDC provider %q still exists", p.Identifier)
		}
	}
	return nil
}

func TestAccUserOIDCProviderResource(t *testing.T) {
	identifier := acctest.RandomWithPrefix("tfacc")
	const res = "nextcloud_user_oidc_provider.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckOIDCProviderDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccOIDCProviderConfig("test", identifier, `
  client_id                = "tfacc-client"
  client_secret_wo         = "tfacc-secret-1"
  client_secret_wo_version = 1
  unique_uid               = false
  mapping_uid              = "preferred_username"
  group_provisioning       = true
  mapping_groups           = "groups"
  group_whitelist_regex    = "/^(?!(?:admin)$).+$/"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "provider_id"),
					resource.TestCheckResourceAttr(res, "client_id", "tfacc-client"),
					resource.TestCheckResourceAttr(res, "unique_uid", "false"),
					resource.TestCheckResourceAttr(res, "mapping_uid", "preferred_username"),
					resource.TestCheckResourceAttr(res, "group_provisioning", "true"),
					resource.TestCheckResourceAttr(res, "group_whitelist_regex", "/^(?!(?:admin)$).+$/"),
					resource.TestCheckResourceAttr(res, "scope", defaultOIDCScope),
					resource.TestCheckResourceAttr(res, "check_bearer", "false"),
					resource.TestCheckNoResourceAttr(res, "end_session_endpoint"),
					resource.TestCheckNoResourceAttr(res, "client_secret_wo"),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateId:           identifier,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret_wo_version"},
			},
			// In-place update, including a secret rotation.
			{
				Config: testAccProviderConfig() + testAccOIDCProviderConfig("test", identifier, `
  client_id                = "tfacc-client-2"
  client_secret_wo         = "tfacc-secret-2"
  client_secret_wo_version = 2
  end_session_endpoint     = "https://idp.example.com/logout"
  scope                    = "openid email profile groups"
  unique_uid               = false
  mapping_uid              = "preferred_username"
  mapping_email            = "email"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "client_id", "tfacc-client-2"),
					resource.TestCheckResourceAttr(res, "end_session_endpoint", "https://idp.example.com/logout"),
					resource.TestCheckResourceAttr(res, "scope", "openid email profile groups"),
					resource.TestCheckResourceAttr(res, "mapping_email", "email"),
					resource.TestCheckResourceAttr(res, "group_provisioning", "false"),
				),
			},
			// Removing every optional attribute reverts to the API defaults.
			{
				Config: testAccProviderConfig() + testAccOIDCProviderConfig("test", identifier, `
  client_id                = "tfacc-client-2"
  client_secret_wo         = "tfacc-secret-2"
  client_secret_wo_version = 2
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "unique_uid", "true"),
					resource.TestCheckResourceAttr(res, "mapping_uid", ""),
					resource.TestCheckResourceAttr(res, "mapping_email", ""),
					resource.TestCheckResourceAttr(res, "scope", defaultOIDCScope),
					resource.TestCheckNoResourceAttr(res, "end_session_endpoint"),
				),
			},
		},
	})
}

func testAccOIDCUserConfig(identifier, groupID, userID string, retain bool) string {
	return testAccProviderConfig() +
		testAccOIDCProviderConfig("readable", identifier+"-r", `
  client_id        = "tfacc"
  client_secret_wo = "tfacc-secret"
  unique_uid       = false
  mapping_uid      = "preferred_username"
`) +
		testAccOIDCProviderConfig("hashed", identifier+"-h", `
  client_id        = "tfacc"
  client_secret_wo = "tfacc-secret"
`) + fmt.Sprintf(`
resource "nextcloud_user_oidc_user" "readable" {
  provider_id       = nextcloud_user_oidc_provider.readable.provider_id
  user_id           = %[2]q
  retain_on_destroy = %[3]t
}

resource "nextcloud_user_oidc_user" "hashed" {
  provider_id       = nextcloud_user_oidc_provider.hashed.provider_id
  user_id           = %[2]q
  retain_on_destroy = %[3]t
}

# A pre-provisioned user is usable right away, e.g. for a membership.
resource "nextcloud_group" "test" {
  group_id = %[1]q
}

resource "nextcloud_group_membership" "test" {
  group_id = nextcloud_group.test.group_id
  user_id  = nextcloud_user_oidc_user.readable.nextcloud_user_id
}
`, groupID, userID, retain)
}

func TestAccUserOIDCUserResource(t *testing.T) {
	identifier := acctest.RandomWithPrefix("tfacc")
	groupID := acctest.RandomWithPrefix("tfacc")
	userID := acctest.RandomWithPrefix("tfacc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			// retain_on_destroy = false: the accounts must really be gone.
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "nextcloud_user_oidc_user" {
					continue
				}
				u, err := testAccClient().GetUser(context.Background(), rs.Primary.Attributes["nextcloud_user_id"])
				if err != nil {
					return err
				}
				if u != nil {
					return fmt.Errorf("OIDC user %q still exists", u.ID)
				}
			}
			return testAccCheckOIDCProviderDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccOIDCUserConfig(identifier, groupID, userID, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					// unique_uid = false: the Nextcloud id IS the claim value.
					resource.TestCheckResourceAttr("nextcloud_user_oidc_user.readable", "nextcloud_user_id", userID),
					// unique_uid = true (default): a sha256 hash.
					resource.TestMatchResourceAttr("nextcloud_user_oidc_user.hashed", "nextcloud_user_id", regexp.MustCompile(`^[0-9a-f]{64}$`)),
					testAccCheckMember(groupID, userID, true),
				),
			},
		},
	})
}

// Default retain_on_destroy = true: destroy must leave the account in place.
func TestAccUserOIDCUserResourceRetain(t *testing.T) {
	identifier := acctest.RandomWithPrefix("tfacc")
	userID := acctest.RandomWithPrefix("tfacc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			c := testAccClient()
			ctx := context.Background()
			u, err := c.GetUser(ctx, userID)
			if err != nil {
				return err
			}
			if u == nil {
				return fmt.Errorf("retained OIDC user %q was deleted on destroy", userID)
			}
			// Clean up the retained account ourselves.
			return c.DeleteOIDCUser(ctx, userID)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccOIDCProviderConfig("test", identifier, `
  client_id        = "tfacc"
  client_secret_wo = "tfacc-secret"
  unique_uid       = false
`) + fmt.Sprintf(`
resource "nextcloud_user_oidc_user" "test" {
  provider_id = nextcloud_user_oidc_provider.test.provider_id
  user_id     = %q
}
`, userID),
				Check: resource.TestCheckResourceAttr("nextcloud_user_oidc_user.test", "retain_on_destroy", "true"),
			},
		},
	})
}
