package provider

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestParseMembershipID(t *testing.T) {
	cases := []struct {
		in          string
		group, user string
		ok          bool
	}{
		{"family/alice", "family", "alice", true},
		{"Équipe Test/bob", "Équipe Test", "bob", true},
		{"a/b/carol", "a/b", "carol", true}, // last "/" wins: a group id may contain one
		{"noslash", "", "", false},
		{"/alice", "", "", false},
		{"family/", "", "", false},
	}
	for _, tc := range cases {
		g, u, ok := parseMembershipID(tc.in)
		if ok != tc.ok || g != tc.group || u != tc.user {
			t.Errorf("parseMembershipID(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.in, g, u, ok, tc.group, tc.user, tc.ok)
		}
	}
}

func testAccMembershipConfig(groupID, userID string, withMembership bool) string {
	membership := ""
	if withMembership {
		membership = `
resource "nextcloud_group_membership" "test" {
  group_id = nextcloud_group.test.group_id
  user_id  = nextcloud_user.test.user_id
}
`
	}
	return testAccProviderConfig() + fmt.Sprintf(`
resource "nextcloud_group" "test" {
  group_id = %q
}

resource "nextcloud_user" "test" {
  user_id = %q
  email   = "tfacc-member@example.com"
}
%s`, groupID, userID, membership)
}

// testAccCheckMember checks membership directly against the API.
func testAccCheckMember(groupID, userID string, want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		members, found, err := testAccClient().GetGroupMembers(context.Background(), groupID)
		if err != nil {
			return err
		}
		if got := found && slices.Contains(members, userID); got != want {
			return fmt.Errorf("member(%q in %q) = %v, want %v", userID, groupID, got, want)
		}
		return nil
	}
}

func TestAccGroupMembershipResource(t *testing.T) {
	groupID := "tfacc Équipe " + acctest.RandString(6)
	userID := acctest.RandomWithPrefix("tfacc")
	const res = "nextcloud_group_membership.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			// group and user are destroyed too; both checks must hold.
			if err := testAccCheckGroupDestroy(s); err != nil {
				return err
			}
			return testAccCheckUserDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccMembershipConfig(groupID, userID, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", groupID+"/"+userID),
					testAccCheckMember(groupID, userID, true),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateId:     groupID + "/" + userID,
				ImportStateVerify: true,
			},
			// Membership removed outside Terraform: the refresh drops it from
			// state and the same config adds it back.
			{
				PreConfig: func() {
					if err := testAccClient().RemoveUserFromGroup(context.Background(), userID, groupID); err != nil {
						t.Fatalf("out-of-band removal failed: %v", err)
					}
				},
				Config: testAccMembershipConfig(groupID, userID, true),
				Check:  testAccCheckMember(groupID, userID, true),
			},
			// Destroying only the membership keeps the group and the user.
			{
				Config: testAccMembershipConfig(groupID, userID, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckMember(groupID, userID, false),
					resource.TestCheckResourceAttr("nextcloud_group.test", "group_id", groupID),
					resource.TestCheckResourceAttr("nextcloud_user.test", "user_id", userID),
				),
			},
		},
	})
}
