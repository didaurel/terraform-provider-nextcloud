# The import ID is the provider's identifier. The client secret is never
# returned by Nextcloud: keep client_secret_wo in the configuration, and bump
# client_secret_wo_version only if you want Terraform to re-send it.
terraform import nextcloud_user_oidc_provider.keycloak keycloak
