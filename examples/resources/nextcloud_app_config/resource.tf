# Sharing policies (Administration settings > Sharing).
resource "nextcloud_app_config" "enforce_link_password" {
  app_id = "core"
  key    = "shareapi_enforce_links_password"
  value  = "yes" # stored as "1" by Nextcloud: not reported as a change
}

resource "nextcloud_app_config" "default_expire" {
  app_id = "core"
  key    = "shareapi_default_expire_date"
  value  = "yes"
}

resource "nextcloud_app_config" "expire_days" {
  app_id = "core"
  key    = "shareapi_expire_after_n_days"
  value  = "30"
}

# Any app's settings, once the app is enabled.
resource "nextcloud_app_config" "user_oidc_single_backend" {
  app_id = "user_oidc"
  key    = "allow_multiple_user_backends"
  value  = "0"

  depends_on = [nextcloud_app.user_oidc]
}
