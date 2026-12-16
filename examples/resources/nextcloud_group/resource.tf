resource "nextcloud_group" "family" {
  group_id     = "family"
  display_name = "Family"
}

# display_name defaults to group_id when omitted.
resource "nextcloud_group" "media" {
  group_id = "media"
}
