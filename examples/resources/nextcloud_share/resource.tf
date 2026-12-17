# Share a sub-folder of an S3 bucket mounted for the provider's account
# (enable_sharing = true on the mount) with a team, read-write.
resource "nextcloud_share" "project_a" {
  path        = "${nextcloud_external_storage.projects.mount_point}/project-a"
  share_type  = "group"
  share_with  = "project-a"
  permissions = 15 # read + update + create + delete, no resharing
}

# A read-only public link for a partner, password-protected and expiring.
resource "nextcloud_share" "deliverables" {
  path          = "/Projects/project-a/deliverables"
  share_type    = "link"
  label         = "ACME"
  hide_download = false
  expire_date   = "2027-06-30"

  password_wo         = var.deliverables_link_password
  password_wo_version = 1 # bump to change the password
}

output "deliverables_url" {
  value = nextcloud_share.deliverables.url
}
