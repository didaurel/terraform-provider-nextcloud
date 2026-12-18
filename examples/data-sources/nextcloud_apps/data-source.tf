data "nextcloud_apps" "this" {}

output "groupfolders_enabled" {
  value = contains(data.nextcloud_apps.this.enabled, "groupfolders")
}
