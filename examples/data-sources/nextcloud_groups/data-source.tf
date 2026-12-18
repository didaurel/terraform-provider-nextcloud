# One share per project group.
data "nextcloud_groups" "projects" {
  search = "project-"
}

resource "nextcloud_share" "projects" {
  for_each = { for g in data.nextcloud_groups.projects.groups : g.group_id => g }

  path        = "/Projects/${each.key}"
  share_type  = "group"
  share_with  = each.key
  permissions = 15
}
