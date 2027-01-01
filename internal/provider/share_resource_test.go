package provider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

// The provider has no resource for plain folders (that's file content, not
// configuration), so tests create the folders they share over WebDAV, as
// the provider's account.
func testAccDAV(t *testing.T, method, folder string) int {
	t.Helper()
	u := strings.TrimRight(os.Getenv("NEXTCLOUD_ENDPOINT"), "/") +
		"/remote.php/dav/files/" + os.Getenv("NEXTCLOUD_USERNAME") + folder
	req, err := http.NewRequest(method, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(os.Getenv("NEXTCLOUD_USERNAME"), os.Getenv("NEXTCLOUD_PASSWORD"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// testAccFolder creates folder (e.g. "/tfacc-x") in the provider account's
// files and deletes it at the end of the test.
func testAccFolder(t *testing.T, folder string) {
	t.Helper()
	if code := testAccDAV(t, "MKCOL", folder); code != http.StatusCreated {
		t.Fatalf("MKCOL %s: HTTP %d", folder, code)
	}
	t.Cleanup(func() { testAccDAV(t, http.MethodDelete, folder) })
}

func testAccCheckShareDestroy(s *terraform.State) error {
	c := testAccClient()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "nextcloud_share" {
			continue
		}
		sh, err := c.GetShare(context.Background(), rs.Primary.ID)
		if err != nil {
			return err
		}
		if sh != nil {
			return fmt.Errorf("share %s (%s) still exists", sh.ID, sh.Path)
		}
	}
	return nil
}

func testAccShareRecipients(name string) string {
	return fmt.Sprintf(`
resource "nextcloud_user" "u1" {
  user_id = "%[1]s-u1"
  email   = "%[1]s-u1@example.com"
}

resource "nextcloud_user" "u2" {
  user_id = "%[1]s-u2"
  email   = "%[1]s-u2@example.com"
}

resource "nextcloud_group" "g" {
  group_id = %[1]q
}
`, name)
}

func TestAccShareUserAndGroup(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	folder := "/" + name
	const userShare = "nextcloud_share.user"
	const groupShare = "nextcloud_share.group"

	config := func(userBody string) string {
		return testAccProviderConfig() + testAccShareRecipients(name) + fmt.Sprintf(`
resource "nextcloud_share" "user" {
  path       = %[1]q
  share_type = "user"
%[2]s
}

resource "nextcloud_share" "group" {
  path       = %[1]q
  share_type = "group"
  share_with = nextcloud_group.g.group_id
}
`, folder, userBody)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckShareDestroy,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { testAccFolder(t, folder) },
				Config: config(`
  share_with  = nextcloud_user.u1.user_id
  permissions = 1
  expire_date = "2099-12-31"
  note        = "read only"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(userShare, "id"),
					resource.TestCheckResourceAttr(userShare, "path", folder),
					resource.TestCheckResourceAttr(userShare, "share_with", name+"-u1"),
					resource.TestCheckResourceAttr(userShare, "permissions", "1"),
					resource.TestCheckResourceAttr(userShare, "expire_date", "2099-12-31"),
					resource.TestCheckResourceAttr(userShare, "note", "read only"),
					resource.TestCheckResourceAttr(userShare, "owner", os.Getenv("NEXTCLOUD_USERNAME")),
					resource.TestCheckNoResourceAttr(userShare, "token"),
					// No permissions given: the server default.
					resource.TestCheckResourceAttr(groupShare, "permissions", "31"),
					resource.TestCheckNoResourceAttr(groupShare, "expire_date"),
				),
			},
			{
				ResourceName:      userShare,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      groupShare,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// In place: permissions, expiration and note.
			{
				Config: config(`
  share_with  = nextcloud_user.u1.user_id
  permissions = 15
  expire_date = "2098-01-15"
  note        = "read write"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(userShare, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userShare, "permissions", "15"),
					resource.TestCheckResourceAttr(userShare, "expire_date", "2098-01-15"),
					resource.TestCheckResourceAttr(userShare, "note", "read write"),
				),
			},
			// Removing the note clears it.
			{
				Config: config(`
  share_with  = nextcloud_user.u1.user_id
  permissions = 15
  expire_date = "2098-01-15"
`),
				Check: resource.TestCheckNoResourceAttr(userShare, "note"),
			},
			// The API can't change a recipient: a new share.
			{
				Config: config(`
  share_with  = nextcloud_user.u2.user_id
  permissions = 15
  expire_date = "2098-01-15"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(userShare, plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr(userShare, "share_with", name+"-u2"),
			},
		},
	})
}

func TestAccShareLink(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	folder := "/" + name
	const res = "nextcloud_share.link"
	// Random, so it passes the password policy's compromised-list check.
	password := "Tfacc-" + acctest.RandString(20)

	config := func(body string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_share" "link" {
  path       = %q
  share_type = "link"
%s
}
`, folder, body)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckShareDestroy,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { testAccFolder(t, folder) },
				Config: config(fmt.Sprintf(`
  label               = "clients"
  hide_download       = true
  expire_date         = "2099-06-30"
  password_wo         = %q
  password_wo_version = 1
`, password)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(res, "token", regexp.MustCompile(`^\w+$`)),
					resource.TestMatchResourceAttr(res, "url", regexp.MustCompile(`/s/\w+$`)),
					resource.TestCheckResourceAttr(res, "label", "clients"),
					resource.TestCheckResourceAttr(res, "hide_download", "true"),
					resource.TestCheckResourceAttr(res, "expire_date", "2099-06-30"),
					resource.TestCheckResourceAttr(res, "permissions", "17"),
					resource.TestCheckNoResourceAttr(res, "share_with"),
					resource.TestCheckNoResourceAttr(res, "password_wo"),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo_version"},
			},
			// In place: label, hide_download, password rotation.
			{
				Config: config(fmt.Sprintf(`
  label               = "partners"
  hide_download       = false
  expire_date         = "2099-06-30"
  password_wo         = %q
  password_wo_version = 2
`, password+"x")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "label", "partners"),
					resource.TestCheckResourceAttr(res, "hide_download", "false"),
					resource.TestCheckResourceAttr(res, "password_wo_version", "2"),
				),
			},
			// Read only: Nextcloud stores 17, which must not show as drift.
			{
				Config: config(`
  permissions = 1
`),
				Check: resource.TestCheckResourceAttr(res, "permissions", "1"),
			},
			{
				Config: config(`
  permissions = 15
`),
				Check: resource.TestCheckResourceAttr(res, "permissions", "15"),
			},
		},
	})
}

// Same as the permissions steps of TestAccShareLink, but at creation, where
// a mismatch taints the share.
func TestAccShareLinkReadOnly(t *testing.T) {
	folder := "/" + acctest.RandomWithPrefix("tfacc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckShareDestroy,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { testAccFolder(t, folder) },
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_share" "link" {
  path        = %q
  share_type  = "link"
  permissions = 1
}
`, folder),
				Check: resource.TestCheckResourceAttr("nextcloud_share.link", "permissions", "1"),
			},
		},
	})
}

// The production scenario: an external storage, and a share of one of its
// sub-folders.
func TestAccShareOnExternalStorage(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	sub := name + "-sub"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckShareDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccShareRecipients(name) + fmt.Sprintf(`
resource "nextcloud_external_storage" "mount" {
  mount_point      = "/%[1]s"
  local            = { datadir = "/tmp" }
  applicable_users = [%[3]q]
  enable_sharing   = true
}
`, name, sub, os.Getenv("NEXTCLOUD_USERNAME")),
			},
			{
				// The sub-folder lives on the mount (i.e. in /tmp on the server).
				PreConfig: func() { testAccFolder(t, "/"+name+"/"+sub) },
				Config: testAccProviderConfig() + testAccShareRecipients(name) + fmt.Sprintf(`
resource "nextcloud_external_storage" "mount" {
  mount_point      = "/%[1]s"
  local            = { datadir = "/tmp" }
  applicable_users = [%[3]q]
  enable_sharing   = true
}

resource "nextcloud_share" "sub" {
  path        = "${nextcloud_external_storage.mount.mount_point}/%[2]s"
  share_type  = "group"
  share_with  = nextcloud_group.g.group_id
  permissions = 15
}
`, name, sub, os.Getenv("NEXTCLOUD_USERNAME")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("nextcloud_share.sub", "path", "/"+name+"/"+sub),
					resource.TestCheckResourceAttr("nextcloud_share.sub", "permissions", "15"),
				),
			},
		},
	})
}

func TestAccShareAlreadyExists(t *testing.T) {
	name := acctest.RandomWithPrefix("tfacc")
	folder := "/" + name
	recipients := testAccProviderConfig() + testAccShareRecipients(name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { testAccFolder(t, folder) },
				Config:    recipients,
			},
			{
				// Shared outside Terraform first: creating it must fail
				// rather than silently adopt the old settings.
				PreConfig: func() {
					s, err := testAccClient().CreateShare(context.Background(), client.CreateShareRequest{
						Path: folder, ShareType: client.ShareTypeUser, ShareWith: name + "-u1", Permissions: 1,
					})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = testAccClient().DeleteShare(context.Background(), s.ID) })
				},
				Config: recipients + fmt.Sprintf(`
resource "nextcloud_share" "dup" {
  path        = %q
  share_type  = "user"
  share_with  = nextcloud_user.u1.user_id
  permissions = 15
}
`, folder),
				ExpectError: regexp.MustCompile(`(?s)Share already exists.*terraform\s+import`),
			},
		},
	})
}

func TestAccShareValidation(t *testing.T) {
	step := func(body, wantErr string) resource.TestStep {
		return resource.TestStep{
			Config: testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_share" "test" {
  path = "/tfacc-validation"
%s
}
`, body),
			ExpectError: regexp.MustCompile(wantErr),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			step(`  share_type = "link"
  share_with = "alice"`, `share_with not allowed for links`),
			step(`  share_type = "user"`, `Missing share_with`),
			step(`  share_type = "group"
  share_with = "g"
  label      = "x"`, `label is for links only`),
			step(`  share_type  = "user"
  share_with  = "alice"
  permissions = 0`, `(?s)permissions.*between 1 and 31`),
			step(`  share_type  = "user"
  share_with  = "alice"
  permissions = 4`, `Missing read permission`),
			step(`  share_type  = "link"
  password_wo = "Some-Long-Pass-123"`, `(?s)password_wo.*password_wo_version`),
			step(`  share_type  = "link"
  expire_date = "31/12/2099"`, `YYYY-MM-DD`),
			step(`  share_type = "team"`, `(?s)share_type.*value must be one of`),
		},
	})
}
