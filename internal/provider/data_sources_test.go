package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccDataSourcesUsersAndGroups(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_user" "u" {
  user_id      = "%[1]s-u"
  display_name = "Data Source User"
  email        = "%[1]s@example.com"
  quota        = "1 GB"
}

resource "nextcloud_group" "g" {
  group_id     = %[1]q
  display_name = "Data Source Group"
}

resource "nextcloud_group_membership" "m" {
  group_id = nextcloud_group.g.group_id
  user_id  = nextcloud_user.u.user_id
}

data "nextcloud_user" "u" {
  user_id    = nextcloud_user.u.user_id
  depends_on = [nextcloud_group_membership.m]
}

data "nextcloud_users" "search" {
  search     = %[1]q
  depends_on = [nextcloud_user.u]
}

data "nextcloud_group" "g" {
  group_id   = nextcloud_group.g.group_id
  depends_on = [nextcloud_group_membership.m]
}

data "nextcloud_groups" "search" {
  search     = %[1]q
  depends_on = [nextcloud_group.g]
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "display_name", "Data Source User"),
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "email", name+"@example.com"),
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "enabled", "true"),
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "quota", "1073741824"),
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "backend", "Database"),
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "groups.#", "1"),
					resource.TestCheckResourceAttr("data.nextcloud_user.u", "groups.0", name),
					resource.TestCheckNoResourceAttr("data.nextcloud_user.u", "last_login"),

					resource.TestCheckResourceAttr("data.nextcloud_users.search", "users.#", "1"),
					resource.TestCheckResourceAttr("data.nextcloud_users.search", "users.0.user_id", name+"-u"),

					resource.TestCheckResourceAttr("data.nextcloud_group.g", "display_name", "Data Source Group"),
					resource.TestCheckResourceAttr("data.nextcloud_group.g", "user_count", "1"),
					resource.TestCheckResourceAttr("data.nextcloud_group.g", "members.#", "1"),
					resource.TestCheckResourceAttr("data.nextcloud_group.g", "members.0", name+"-u"),
					resource.TestCheckResourceAttr("data.nextcloud_group.g", "disabled", "false"),

					resource.TestCheckResourceAttr("data.nextcloud_groups.search", "groups.#", "1"),
					resource.TestCheckResourceAttr("data.nextcloud_groups.search", "groups.0.group_id", name),
				),
			},
		},
	})
}

func TestAccDataSourcesNotFound(t *testing.T) {
	step := func(cfg, wantErr string) resource.TestStep {
		return resource.TestStep{Config: testAccProviderConfig() + cfg, ExpectError: regexp.MustCompile(wantErr)}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			step(`data "nextcloud_user" "x" { user_id = "tfacc-no-such-user" }`, `User not found`),
			step(`data "nextcloud_group" "x" { group_id = "tfacc-no-such-group" }`, `Group not found`),
			step(`data "nextcloud_user_oidc_provider" "x" { identifier = "tfacc-no-such-provider" }`, `OIDC provider not found`),
			step(`data "nextcloud_external_storage" "x" { mount_point = "/tfacc-no-such-mount" }`, `External storage not found`),
			step(`data "nextcloud_shares" "x" { path = "/tfacc-no-such-path" }`, `doesn't exist for the provider's account`),
			step(`data "nextcloud_external_storage" "x" {}`, `(?s)Invalid Attribute Combination|Missing Attribute`),
		},
	})
}

func TestAccDataSourcesConfigAndShares(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	sub := name + "-sub"
	admin := os.Getenv("NEXTCLOUD_USERNAME")

	base := testAccProviderConfig() + testAccShareRecipients(name) + fmt.Sprintf(`
resource "nextcloud_external_storage" "mount" {
  mount_point      = "/%[1]s"
  local            = { datadir = "/tmp" }
  applicable_users = [%[2]q]
  enable_sharing   = true
}

resource "nextcloud_user_oidc_provider" "p" {
  identifier         = %[1]q
  discovery_endpoint = %[3]q
  client_id          = "tfacc"
  client_secret_wo   = "tfacc-secret"
  unique_uid         = false
  mapping_uid        = "preferred_username"
}
`, name, admin, testAccOIDCDiscovery)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: base},
			{
				PreConfig: func() { testAccFolder(t, "/"+name+"/"+sub) },
				Config: base + fmt.Sprintf(`
resource "nextcloud_share" "s" {
  path        = "${nextcloud_external_storage.mount.mount_point}/%[1]s"
  share_type  = "group"
  share_with  = nextcloud_group.g.group_id
  permissions = 15
}

data "nextcloud_external_storage" "by_mount" {
  mount_point = nextcloud_external_storage.mount.mount_point
}

data "nextcloud_external_storage" "by_id" {
  storage_id = nextcloud_external_storage.mount.storage_id
}

data "nextcloud_user_oidc_provider" "p" {
  identifier = nextcloud_user_oidc_provider.p.identifier
}

data "nextcloud_shares" "s" {
  path       = nextcloud_share.s.path
  depends_on = [nextcloud_share.s]
}
`, sub),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.nextcloud_external_storage.by_mount", "storage_id", "nextcloud_external_storage.mount", "storage_id"),
					resource.TestCheckResourceAttr("data.nextcloud_external_storage.by_mount", "backend", "local"),
					resource.TestCheckResourceAttr("data.nextcloud_external_storage.by_mount", "enable_sharing", "true"),
					resource.TestCheckResourceAttr("data.nextcloud_external_storage.by_mount", "applicable_users.0", admin),
					resource.TestCheckResourceAttrPair("data.nextcloud_external_storage.by_id", "mount_point", "nextcloud_external_storage.mount", "mount_point"),

					resource.TestCheckResourceAttrPair("data.nextcloud_user_oidc_provider.p", "provider_id", "nextcloud_user_oidc_provider.p", "provider_id"),
					resource.TestCheckResourceAttr("data.nextcloud_user_oidc_provider.p", "unique_uid", "false"),
					resource.TestCheckResourceAttr("data.nextcloud_user_oidc_provider.p", "mapping_uid", "preferred_username"),
					resource.TestMatchResourceAttr("data.nextcloud_user_oidc_provider.p", "settings_json", regexp.MustCompile(`"mappingUid":"preferred_username"`)),

					resource.TestCheckResourceAttr("data.nextcloud_shares.s", "shares.#", "1"),
					resource.TestCheckResourceAttrPair("data.nextcloud_shares.s", "shares.0.id", "nextcloud_share.s", "id"),
					resource.TestCheckResourceAttr("data.nextcloud_shares.s", "shares.0.share_type", "group"),
					resource.TestCheckResourceAttr("data.nextcloud_shares.s", "shares.0.share_with", name),
					resource.TestCheckResourceAttr("data.nextcloud_shares.s", "shares.0.permissions", "15"),
				),
			},
		},
	})
}

func TestAccDataSourcesServer(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
data "nextcloud_server_info" "this" {}
data "nextcloud_apps" "this" {}

output "sharing_api_enabled" {
  value = jsondecode(data.nextcloud_server_info.this.capabilities_json).files_sharing.api_enabled
}

output "files_enabled" {
  value = contains(data.nextcloud_apps.this.enabled, "files")
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("data.nextcloud_server_info.this", "version", regexp.MustCompile(`^\d+\.\d+\.\d+`)),
					resource.TestMatchResourceAttr("data.nextcloud_server_info.this", "version_major", regexp.MustCompile(`^[3-9]\d$`)),
					resource.TestCheckOutput("sharing_api_enabled", "true"),
					resource.TestCheckOutput("files_enabled", "true"),
				),
			},
		},
	})
}
