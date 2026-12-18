data "nextcloud_shares" "project_a" {
  path = "/Projects/project-a"
}

output "public_links" {
  value = [for s in data.nextcloud_shares.project_a.shares : s.url if s.share_type == "link"]
}
