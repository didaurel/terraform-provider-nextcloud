package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func testAccCheckAppConfigDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "nextcloud_app_config" {
			continue
		}
		v, err := testAccClient().GetAppConfigValue(context.Background(), rs.Primary.Attributes["app_id"], rs.Primary.Attributes["key"])
		if err != nil {
			return err
		}
		if v != "" {
			return fmt.Errorf("%s still set to %q", rs.Primary.ID, v)
		}
	}
	return nil
}

func testAccAppConfigConfig(plain, typed string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
# Untyped key: stored as sent.
resource "nextcloud_app_config" "plain" {
  app_id = "core"
  key    = "shareapi_allow_links"
  value  = %q
}

# Boolean-typed key: "yes" is stored as "1".
resource "nextcloud_app_config" "typed" {
  app_id = "core"
  key    = "shareapi_default_expire_date"
  value  = %q
}
`, plain, typed)
}

func TestAccAppConfig(t *testing.T) {
	const plain = "nextcloud_app_config.plain"
	const typed = "nextcloud_app_config.typed"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckAppConfigDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccAppConfigConfig("no", "yes"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(plain, "id", "core/shareapi_allow_links"),
					resource.TestCheckResourceAttr(plain, "stored_value", "no"),
					resource.TestCheckResourceAttr(typed, "value", "yes"),
					resource.TestCheckResourceAttr(typed, "stored_value", "1"),
				),
			},
			// The normalization must not show as a change.
			{
				Config: testAccAppConfigConfig("no", "yes"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      plain,
				ImportState:       true,
				ImportStateId:     "core/shareapi_allow_links",
				ImportStateVerify: true,
			},
			// Changed outside Terraform: detected and reverted.
			{
				PreConfig: func() {
					if err := testAccClient().SetAppConfigValue(context.Background(), "core", "shareapi_allow_links", "yes"); err != nil {
						t.Fatal(err)
					}
				},
				Config: testAccAppConfigConfig("no", "yes"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(plain, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(plain, "stored_value", "no"),
			},
		},
	})
}

func TestAccAppConfigValidation(t *testing.T) {
	step := func(app, key, value, wantErr string) resource.TestStep {
		return resource.TestStep{
			Config: testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_app_config" "test" {
  app_id = %q
  key    = %q
  value  = %q
}
`, app, key, value),
			ExpectError: regexp.MustCompile(wantErr),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			step("calendar", "enabled", "yes", `Key managed by Nextcloud`),
			step("core", "public_files", "x", `Key refused by the API`),
			step("core", "encryption_enabled", "no", `Encryption can't be disabled`),
		},
	})
}
