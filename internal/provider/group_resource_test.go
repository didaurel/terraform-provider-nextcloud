package provider

import (
	"context"
	"fmt"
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
