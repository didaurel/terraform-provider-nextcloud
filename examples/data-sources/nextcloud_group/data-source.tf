# A group synced from the identity provider: fails at plan time if it
# doesn't exist (yet), instead of creating a share for a missing group.
data "nextcloud_group" "project_a" {
  group_id = "project-a"
}

resource "nextcloud_share" "project_a" {
  path       = "/Projects/project-a"
  share_type = "group"
  share_with = data.nextcloud_group.project_a.group_id
}
