resource "nextcloud_user_oidc_provider" "keycloak" {
  identifier         = "keycloak" # also the login button label
  client_id          = "nextcloud"
  discovery_endpoint = "https://sso.example.com/realms/corp/.well-known/openid-configuration"

  # Write-only (Terraform/OpenTofu >= 1.11): never stored in state, never
  # returned by Nextcloud. Bump the version to re-send it.
  client_secret_wo         = var.oidc_client_secret
  client_secret_wo_version = 1

  end_session_endpoint = "https://sso.example.com/realms/corp/protocol/openid-connect/logout"
  scope                = "openid email profile groups"

  # Readable, predictable user ids (required to reference users by their
  # claim value, e.g. with nextcloud_user_oidc_user).
  unique_uid           = false
  mapping_uid          = "preferred_username"
  mapping_display_name = "name"
  mapping_email        = "email"

  # Business groups come from the identity provider; groups NOT matching the
  # regex ("admin" here) are never touched by the sync and can be managed
  # with nextcloud_group_membership.
  group_provisioning    = true
  mapping_groups        = "groups"
  group_whitelist_regex = "/^(?!(?:admin)$).+$/"
}

variable "oidc_client_secret" {
  type      = string
  sensitive = true
}
