package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

// testAccUserConfig renders a nextcloud_user with the given raw HCL
// attribute assignments (values already HCL-encoded).
func testAccUserConfig(userID string, attrs map[string]string) string {
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "  %s = %s\n", k, attrs[k])
	}
	return testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_user" "test" {
  user_id = %q
%s}
`, userID, b.String())
}

// testAccPassword returns a random password that satisfies the default
// Nextcloud policy (length >= 10, not a common/compromised password).
func testAccPassword() string {
	return acctest.RandString(16) + "-Aa1"
}

func testAccCheckUserDestroy(s *terraform.State) error {
	c := testAccClient()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "nextcloud_user" {
			continue
		}
		u, err := c.GetUser(context.Background(), rs.Primary.Attributes["user_id"])
		if err != nil {
			return err
		}
		if u != nil {
			return fmt.Errorf("user %q still exists", u.ID)
		}
	}
	return nil
}

// testAccCheckUserLogin proves a password is (or is not) actually usable,
// rather than trusting that the API returned 200 for the change.
func testAccCheckUserLogin(userID, password string, wantOK bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		err := client.New(os.Getenv("NEXTCLOUD_ENDPOINT"), userID, password).CheckCredentials(context.Background())
		switch {
		case wantOK && err != nil:
			return fmt.Errorf("expected %q to log in with this password: %w", userID, err)
		case !wantOK && err == nil:
			return fmt.Errorf("expected %q NOT to log in with this (rotated-out) password", userID)
		}
		return nil
	}
}

func TestAccUserResource(t *testing.T) {
	userID := acctest.RandomWithPrefix("tfacc")
	pass1, pass2 := testAccPassword(), testAccPassword()
	const res = "nextcloud_user.test"

	full := map[string]string{
		"password_wo":         fmt.Sprintf("%q", pass1),
		"password_wo_version": "1",
		"email":               `"tfacc@example.com"`,
		"display_name":        `"TF Acc User"`,
		"quota":               `"1 GB"`,
		"language":            `"fr"`,
		"locale":              `"fr_FR"`,
		"timezone":            `"Europe/Paris"`,
	}
	with := func(overrides map[string]string) map[string]string {
		m := make(map[string]string, len(full))
		for k, v := range full {
			m[k] = v
		}
		for k, v := range overrides {
			if v == "" {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccUserConfig(userID, full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", userID),
					resource.TestCheckResourceAttr(res, "display_name", "TF Acc User"),
					resource.TestCheckResourceAttr(res, "email", "tfacc@example.com"),
					resource.TestCheckResourceAttr(res, "quota", "1 GB"),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckResourceAttr(res, "language", "fr"),
					resource.TestCheckResourceAttr(res, "locale", "fr_FR"),
					resource.TestCheckResourceAttr(res, "timezone", "Europe/Paris"),
					resource.TestCheckNoResourceAttr(res, "password_wo"),
					testAccCheckUserLogin(userID, pass1, true),
				),
			},
			// The imported quota is the canonical byte count; semantic equality
			// makes it a no-op against "1 GB" on the next plan, but the raw
			// ImportStateVerify comparison can't know that.
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateId:           userID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo_version", "quota"},
			},
			// Another spelling of the same quota must not produce a diff.
			{
				Config: testAccUserConfig(userID, with(map[string]string{"quota": `"1GB"`})),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			// Real password rotation: new one works, old one no longer does.
			{
				Config: testAccUserConfig(userID, with(map[string]string{
					"password_wo":         fmt.Sprintf("%q", pass2),
					"password_wo_version": "2",
				})),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "password_wo_version", "2"),
					testAccCheckUserLogin(userID, pass2, true),
					testAccCheckUserLogin(userID, pass1, false),
				),
			},
			{
				Config: testAccUserConfig(userID, with(map[string]string{
					"password_wo": fmt.Sprintf("%q", pass2), "password_wo_version": "2",
					"enabled": "false", "quota": `"5 GB"`, "display_name": `"Renamed"`,
				})),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "enabled", "false"),
					resource.TestCheckResourceAttr(res, "quota", "5 GB"),
					resource.TestCheckResourceAttr(res, "display_name", "Renamed"),
				),
			},
			// Removing optional attributes reverts them to their defaults
			// (display_name -> user_id, quota -> none, enabled -> true, email
			// cleared). language/locale/timezone can't be cleared (documented)
			// and must simply stay as they were, without a diff.
			{
				Config: testAccUserConfig(userID, map[string]string{
					"password_wo":         fmt.Sprintf("%q", pass2),
					"password_wo_version": "2",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "display_name", userID),
					resource.TestCheckResourceAttr(res, "quota", "none"),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckNoResourceAttr(res, "email"),
					resource.TestCheckResourceAttr(res, "language", "fr"),
				),
			},
		},
	})
}

// Confirmed empirically: an email alone is enough to create a user (Nextcloud
// tries to email a password-setup link and still creates the account when
// the instance can't send mail).
func TestAccUserResourceEmailOnly(t *testing.T) {
	userID := acctest.RandomWithPrefix("tfacc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccUserConfig(userID, map[string]string{"email": `"tfacc-invite@example.com"`}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("nextcloud_user.test", "email", "tfacc-invite@example.com"),
					resource.TestCheckResourceAttr("nextcloud_user.test", "quota", "none"),
					resource.TestCheckNoResourceAttr("nextcloud_user.test", "password_wo_version"),
				),
			},
		},
	})
}

// Plan-time validation: nothing reaches the API.
func TestAccUserResourceValidation(t *testing.T) {
	userID := acctest.RandomWithPrefix("tfacc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccUserConfig(userID, map[string]string{"display_name": `"x"`}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)password_wo.*email`),
			},
			{
				Config:      testAccUserConfig(userID, map[string]string{"email": `"a@example.com"`, "quota": `"default"`}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Unsupported quota`),
			},
			{
				Config:      testAccUserConfig(userID, map[string]string{"email": `"a@example.com"`, "quota": `"5 XB"`}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid quota`),
			},
			{
				Config:      testAccUserConfig(userID, map[string]string{"password_wo": `"Some-Long-Pass-123"`}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)password_wo.*password_wo_version`),
			},
		},
	})
}

// Values Nextcloud rewrites: quotas are rounded, emails lowercased. The
// configured spelling must stay in state, and never show as drift.
func TestAccUserResourceNormalizedValues(t *testing.T) {
	userID := acctest.RandomWithPrefix("tfacc")
	const res = "nextcloud_user.test"
	step := func(email, quota string) resource.TestStep {
		return resource.TestStep{
			Config: testAccUserConfig(userID, map[string]string{"email": fmt.Sprintf("%q", email), "quota": fmt.Sprintf("%q", quota)}),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(res, "email", email),
				resource.TestCheckResourceAttr(res, "quota", quota),
			),
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserDestroy,
		Steps: []resource.TestStep{
			step("Alice.Martin@Example.com", "1500 MB"),
			step("alice.MARTIN@example.com", "5000000000"),
			step("Alice.Other@Example.com", "1234567 KB"),
		},
	})
}
