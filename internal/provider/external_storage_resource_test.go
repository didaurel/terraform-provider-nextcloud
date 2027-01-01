package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These tests need the files_external app enabled and, for the local
// backend, the files_external_allow_create_new_local system setting (see
// the CI acceptance job). The S3 storages point at hosts that
// don't resolve: Nextcloud still saves them (with a status the provider
// turns into a warning), which is enough to test the whole round trip.

func testAccCheckExternalStorageDestroy(s *terraform.State) error {
	c := testAccClient()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "nextcloud_external_storage" {
			continue
		}
		id, err := strconv.ParseInt(rs.Primary.Attributes["storage_id"], 10, 64)
		if err != nil {
			return err
		}
		st, err := c.GetExternalStorage(context.Background(), id)
		if err != nil {
			return err
		}
		if st != nil {
			return fmt.Errorf("external storage %d (%s) still exists", st.ID, st.MountPoint)
		}
	}
	return nil
}

func TestAccExternalStorageLocal(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	const res = "nextcloud_external_storage.test"
	admin := os.Getenv("NEXTCLOUD_USERNAME")

	group := fmt.Sprintf(`
resource "nextcloud_group" "test" {
  group_id = %q
}
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckExternalStorageDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + group + fmt.Sprintf(`
resource "nextcloud_external_storage" "test" {
  mount_point       = "/%s"
  local             = { datadir = "/tmp" }
  applicable_groups = [nextcloud_group.test.group_id]
  enable_sharing    = true
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "storage_id"),
					resource.TestCheckResourceAttrPair(res, "id", res, "storage_id"),
					resource.TestCheckResourceAttr(res, "local.datadir", "/tmp"),
					resource.TestCheckResourceAttr(res, "applicable_groups.#", "1"),
					resource.TestCheckResourceAttr(res, "applicable_users.#", "0"),
					resource.TestCheckResourceAttr(res, "enable_sharing", "true"),
					resource.TestCheckResourceAttr(res, "read_only", "false"),
					resource.TestCheckResourceAttr(res, "previews", "true"),
					resource.TestCheckResourceAttr(res, "encrypt", "true"),
					resource.TestCheckResourceAttr(res, "check_for_changes", "true"),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// In place: rename, every mount option flipped, users added.
			{
				Config: testAccProviderConfig() + group + fmt.Sprintf(`
resource "nextcloud_external_storage" "test" {
  mount_point            = "/%s-renamed"
  local                  = { datadir = "/tmp" }
  applicable_users       = [%q]
  applicable_groups      = [nextcloud_group.test.group_id]
  read_only              = true
  enable_sharing         = false
  previews               = false
  encrypt                = false
  check_for_changes      = false
  encoding_compatibility = true
}
`, name, admin),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "mount_point", "/"+name+"-renamed"),
					resource.TestCheckResourceAttr(res, "applicable_users.#", "1"),
					resource.TestCheckResourceAttr(res, "read_only", "true"),
					resource.TestCheckResourceAttr(res, "enable_sharing", "false"),
					resource.TestCheckResourceAttr(res, "previews", "false"),
					resource.TestCheckResourceAttr(res, "encrypt", "false"),
					resource.TestCheckResourceAttr(res, "check_for_changes", "false"),
					resource.TestCheckResourceAttr(res, "encoding_compatibility", "true"),
				),
			},
			// Removing the options must revert them (the API keeps any
			// option that isn't sent, so this proves all are always sent).
			{
				Config: testAccProviderConfig() + group + fmt.Sprintf(`
resource "nextcloud_external_storage" "test" {
  mount_point       = "/%s-renamed"
  local             = { datadir = "/tmp" }
  applicable_groups = [nextcloud_group.test.group_id]
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "applicable_users.#", "0"),
					resource.TestCheckResourceAttr(res, "read_only", "false"),
					resource.TestCheckResourceAttr(res, "previews", "true"),
					resource.TestCheckResourceAttr(res, "encrypt", "true"),
					resource.TestCheckResourceAttr(res, "check_for_changes", "true"),
					resource.TestCheckResourceAttr(res, "encoding_compatibility", "false"),
				),
			},
		},
	})
}

func testAccS3StorageConfig(name, s3Body string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_external_storage" "test" {
  mount_point = "/%s"
  s3 = {
    hostname = "s3.invalid.example"
%s
  }
}
`, name, s3Body)
}

func TestAccExternalStorageS3(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	const res = "nextcloud_external_storage.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckExternalStorageDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccS3StorageConfig(name, `
    bucket                = "tfacc"
    port                  = 443
    region                = "eu-west-1"
    timeout               = 60
    upload_part_size      = 104857600
    access_key            = "AKIATFACC"
    secret_key_wo         = "tfacc-secret-1"
    secret_key_wo_version = 1
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "s3.bucket", "tfacc"),
					resource.TestCheckResourceAttr(res, "s3.port", "443"),
					resource.TestCheckResourceAttr(res, "s3.region", "eu-west-1"),
					resource.TestCheckResourceAttr(res, "s3.timeout", "60"),
					resource.TestCheckResourceAttr(res, "s3.upload_part_size", "104857600"),
					resource.TestCheckResourceAttr(res, "s3.use_ssl", "true"),
					resource.TestCheckResourceAttr(res, "s3.use_path_style", "false"),
					resource.TestCheckResourceAttr(res, "s3.use_multipart_copy", "true"),
					resource.TestCheckResourceAttr(res, "s3.access_key", "AKIATFACC"),
					resource.TestCheckNoResourceAttr(res, "s3.secret_key_wo"),
					resource.TestCheckNoResourceAttr(res, "s3.storage_class"),
					// Nobody can see it: empty lists mean every user.
					resource.TestCheckResourceAttr(res, "applicable_groups.#", "0"),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"s3.secret_key_wo_version"},
			},
			// Secret rotation + bucket change, in place.
			{
				Config: testAccS3StorageConfig(name, `
    bucket                = "tfacc2"
    port                  = 443
    region                = "eu-west-1"
    timeout               = 60
    upload_part_size      = 104857600
    access_key            = "AKIATFACC"
    secret_key_wo         = "tfacc-secret-2"
    secret_key_wo_version = 2
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "s3.bucket", "tfacc2"),
					resource.TestCheckResourceAttr(res, "s3.secret_key_wo_version", "2"),
				),
			},
			// Default credential chain (IRSA): no key, defaults back.
			{
				Config: testAccS3StorageConfig(name, `
    bucket = "tfacc2"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(res, "s3.access_key"),
					resource.TestCheckNoResourceAttr(res, "s3.port"),
					resource.TestCheckNoResourceAttr(res, "s3.region"),
					resource.TestCheckResourceAttr(res, "s3.timeout", "15"),
					resource.TestCheckResourceAttr(res, "s3.upload_part_size", "524288000"),
				),
			},
			// Back to static credentials: the secret must be sent, or the
			// API would keep "nothing" — a 422 would fail this step.
			{
				Config: testAccS3StorageConfig(name, `
    bucket                = "tfacc2"
    access_key            = "AKIATFACC"
    secret_key_wo         = "tfacc-secret-3"
    secret_key_wo_version = 3
`),
				Check: resource.TestCheckResourceAttr(res, "s3.access_key", "AKIATFACC"),
			},
			// Another backend is another storage.
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_external_storage" "test" {
  mount_point = "/%s"
  local       = { datadir = "/tmp" }
}
`, name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr(res, "local.datadir", "/tmp"),
			},
		},
	})
}

func TestAccExternalStorageValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_external_storage" "test" {
  mount_point = "/tfacc-none"
}
`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_external_storage" "test" {
  mount_point = "/tfacc-two"
  local       = { datadir = "/tmp" }
  s3          = { bucket = "b", hostname = "h" }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_external_storage" "test" {
  mount_point = "/tfacc-key"
  s3 = {
    bucket     = "b"
    hostname   = "h"
    access_key = "AKIA"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)secret_key_wo`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_external_storage" "test" {
  mount_point = "/tfacc-version"
  s3 = {
    bucket        = "b"
    hostname      = "h"
    access_key    = "AKIA"
    secret_key_wo = "secret"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)secret_key_wo_version`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_external_storage" "test" {
  mount_point = "/tfacc-sse"
  s3 = {
    bucket       = "b"
    hostname     = "h"
    sse_c_key_wo = "key"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)sse_c_key_wo_version`),
			},
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_external_storage" "test" {
  mount_point = "no-slash"
  local       = { datadir = "/tmp" }
}
`,
				ExpectError: regexp.MustCompile(`must start with "/"`),
			},
		},
	})
}
