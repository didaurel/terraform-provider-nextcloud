# Installed from the app store if needed, then enabled.
resource "nextcloud_app" "calendar" {
  app_id = "calendar"
}

# Shipped apps can be enabled the same way...
resource "nextcloud_app" "files_external" {
  app_id = "files_external"
}

# ...or kept disabled.
resource "nextcloud_app" "dashboard" {
  app_id  = "dashboard"
  enabled = false
}

# By default, removing a nextcloud_app resource leaves the app enabled.
# Opt in to disabling it on destroy:
resource "nextcloud_app" "tasks" {
  app_id             = "tasks"
  disable_on_destroy = true
}
