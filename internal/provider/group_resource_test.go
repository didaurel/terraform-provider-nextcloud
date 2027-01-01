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

func testAccGroupConfig(groupID, displayName string) string {
	dn := ""
	if displayName != "" {
		dn = fmt.Sprintf("display_name = %q", displayName)
	}
	return testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_group" "test" {
  group_id = %q
  %s
}
`, groupID, dn)
}

func testAccCheckGroupDestroy(s *terraform.State) error {
	c := testAccClient()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "nextcloud_group" {
			continue
		}
		g, err := c.GetGroup(context.Background(), rs.Primary.Attributes["group_id"])
		if err != nil {
			return err
		}
		if g != nil {
			return fmt.Errorf("group %q still exists", g.ID)
		}
	}
	return nil
}

func TestAccGroupResource(t *testing.T) {
	groupID := acctest.RandomWithPrefix("tfacc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGroupDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccGroupConfig(groupID, "TF Acc Group"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("nextcloud_group.test", "id", groupID),
					resource.TestCheckResourceAttr("nextcloud_group.test", "group_id", groupID),
					resource.TestCheckResourceAttr("nextcloud_group.test", "display_name", "TF Acc Group"),
				),
			},
			{
				ResourceName:      "nextcloud_group.test",
				ImportState:       true,
				ImportStateId:     groupID,
				ImportStateVerify: true,
			},
			{
				Config: testAccGroupConfig(groupID, "TF Acc Group Renamed"),
				Check:  resource.TestCheckResourceAttr("nextcloud_group.test", "display_name", "TF Acc Group Renamed"),
			},
			// Removing display_name must revert it to group_id (Nextcloud's own
			// default), not silently keep the previous value. The framework's
			// post-apply plan check then proves this converges (empty plan).
			{
				Config: testAccGroupConfig(groupID, ""),
				Check:  resource.TestCheckResourceAttr("nextcloud_group.test", "display_name", groupID),
			},
		},
	})
}

// A group id with a space and a non-ASCII character exercises path escaping
// end to end (create, read, rename, delete, import).
func TestAccGroupResourceSpecialCharacters(t *testing.T) {
	groupID := "Équipe " + acctest.RandString(8)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGroupDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccGroupConfig(groupID, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("nextcloud_group.test", "group_id", groupID),
					resource.TestCheckResourceAttr("nextcloud_group.test", "display_name", groupID),
				),
			},
			{
				Config: testAccGroupConfig(groupID, "Équipe renommée"),
				Check:  resource.TestCheckResourceAttr("nextcloud_group.test", "display_name", "Équipe renommée"),
			},
			{
				ResourceName:      "nextcloud_group.test",
				ImportState:       true,
				ImportStateId:     groupID,
				ImportStateVerify: true,
			},
		},
	})
}

// Nextcloud decodes the id twice on /cloud/groups/{id}: destroying "R+D"
// used to delete "R D" instead, and "a/b" couldn't be deleted at all.
func TestAccGroupResourceDoubleDecodedID(t *testing.T) {
	suffix := acctest.RandString(8)
	plus, space, slash := "R+D "+suffix, "R D "+suffix, "a/b "+suffix
	userID := acctest.RandomWithPrefix("tfacc")

	config := testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_user" "test" {
  user_id = %q
  email   = "tfacc-plus@example.com"
}
`, userID)
	groups := func(displayName string) string {
		cfg := config
		// No for_each: terraform-plugin-testing doesn't support it.
		for name, id := range map[string]string{"plus": plus, "slash": slash} {
			cfg += fmt.Sprintf(`
resource "nextcloud_group" %[1]q {
  group_id     = %[2]q
  display_name = %[3]q
}

resource "nextcloud_group_membership" %[1]q {
  group_id = nextcloud_group.%[1]s.group_id
  user_id  = nextcloud_user.test.user_id
}
`, name, id, displayName)
		}
		return cfg
	}
	// The bystander, created outside Terraform, must survive untouched.
	checkBystander := func(*terraform.State) error {
		g, err := testAccClient().GetGroup(context.Background(), space)
		if err != nil {
			return err
		}
		if g == nil || g.DisplayName != space {
			return fmt.Errorf("group %q was deleted or renamed: %+v", space, g)
		}
		return nil
	}
	checkGone := func(*terraform.State) error {
		for _, id := range []string{plus, slash} {
			if g, err := testAccClient().GetGroup(context.Background(), id); err != nil || g != nil {
				return fmt.Errorf("group %q still exists (%v)", id, err)
			}
		}
		return nil
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGroupDestroy,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					if err := testAccClient().CreateGroup(context.Background(), space, ""); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = testAccClient().DeleteGroup(context.Background(), space) })
				},
				// The post-apply empty plan check covers the memberships,
				// which used to be planned for re-creation every time.
				Config: groups("First"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckMember(plus, userID, true),
					testAccCheckMember(slash, userID, true),
					testAccCheckMember(space, userID, false),
				),
			},
			{
				Config: groups("Renamed"),
				Check:  checkBystander,
			},
			{
				Config: config,
				Check:  resource.ComposeAggregateTestCheckFunc(checkBystander, checkGone),
			},
		},
	})
}

func TestAccGroupResourceEmptyDisplayName(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "nextcloud_group" "test" {
  group_id     = "tfacc-empty"
  display_name = ""
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)display_name.*at least 1`),
			},
		},
	})
}
