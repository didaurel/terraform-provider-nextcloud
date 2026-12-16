resource "nextcloud_group" "family" {
  group_id = "family"
}

resource "nextcloud_user" "alice" {
  user_id = "alice"
  email   = "alice@example.com"
}

resource "nextcloud_group_membership" "alice_family" {
  group_id = nextcloud_group.family.group_id
  user_id  = nextcloud_user.alice.user_id
}

# Several members: one resource per pair.
resource "nextcloud_group_membership" "media" {
  for_each = toset(["alice", "bob"])

  group_id = "media"
  user_id  = each.value
}
