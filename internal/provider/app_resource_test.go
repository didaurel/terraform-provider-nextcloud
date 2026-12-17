package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// admin_audit ships with Nextcloud but is disabled by default: enabling it
// needs no app store download, so it is the fast, deterministic subject.
const testAccShippedApp = "admin_audit"

func testAccCheckAppEnabled(id string, want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := testAccClient().IsAppEnabled(context.Background(), id)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("app %s enabled = %t, want %t", id, got, want)
		}
		return nil
	}
}

func testAccAppConfig(enabled, disableOnDestroy bool) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_app" "test" {
  app_id             = %q
  enabled            = %t
  disable_on_destroy = %t
}
`, testAccShippedApp, enabled, disableOnDestroy)
}

func TestAccApp(t *testing.T) {
	const res = "nextcloud_app.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckAppEnabled(testAccShippedApp, false),
		Steps: []resource.TestStep{
			{
				Config: testAccAppConfig(true, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestMatchResourceAttr(res, "version", regexp.MustCompile(`^\d+\.`)),
					resource.TestCheckResourceAttr(res, "restricted_to_groups.#", "0"),
					testAccCheckAppEnabled(testAccShippedApp, true),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"disable_on_destroy"},
			},
			{
				Config: testAccAppConfig(false, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "enabled", "false"),
					testAccCheckAppEnabled(testAccShippedApp, false),
				),
			},
			// Back on, then destroyed with disable_on_destroy (CheckDestroy).
			{
				Config: testAccAppConfig(true, true),
				Check:  testAccCheckAppEnabled(testAccShippedApp, true),
			},
		},
	})
}

// Default disable_on_destroy = false: destroying keeps the app enabled.
func TestAccAppKeptOnDestroy(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckAppEnabled(testAccShippedApp, true)(s); err != nil {
				return err
			}
			return testAccClient().DisableApp(context.Background(), testAccShippedApp)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_app" "test" {
  app_id = %q
}
`, testAccShippedApp),
				Check: resource.TestCheckResourceAttr("nextcloud_app.test", "disable_on_destroy", "false"),
			},
		},
	})
}

func TestAccAppErrors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_app" "test" {
  app_id = "tfacc_no_such_app"
}
`,
				ExpectError: regexp.MustCompile(`(?s)neither installed nor available in the app store`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_app" "test" {
  app_id  = "files"
  enabled = false
}
`,
				ExpectError: regexp.MustCompile(`(?s)can't be disabled`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_app" "test" {
  app_id = "Calendar"
}
`,
				ExpectError: regexp.MustCompile(`must be an app id`),
			},
		},
	})
}
