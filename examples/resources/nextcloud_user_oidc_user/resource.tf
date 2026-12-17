# Make alice an administrator before her first SSO login. "admin" must be
# excluded from the provider's group_whitelist_regex, otherwise user_oidc's
# group sync would remove her from it on login.
resource "nextcloud_user_oidc_user" "alice" {
  provider_id = nextcloud_user_oidc_provider.keycloak.provider_id
  user_id     = "alice" # her preferred_username at the identity provider

  # Default: destroying this resource keeps alice's account and files.
  # retain_on_destroy = false
}

resource "nextcloud_group_membership" "alice_admin" {
  group_id = "admin"
  user_id  = nextcloud_user_oidc_user.alice.nextcloud_user_id
}
