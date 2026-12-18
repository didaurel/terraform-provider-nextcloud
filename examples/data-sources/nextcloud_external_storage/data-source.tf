# A mount created by an `occ files_external:create` script.
data "nextcloud_external_storage" "projects" {
  mount_point = "/Projects"
}

resource "nextcloud_share" "project_a" {
  path       = "${data.nextcloud_external_storage.projects.mount_point}/project-a"
  share_type = "group"
  share_with = "project-a"
}
