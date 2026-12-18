# A provider created by `occ user_oidc:provider`, outside Terraform.
data "nextcloud_user_oidc_provider" "gitlab" {
  identifier = "GitLab"
}

resource "nextcloud_user_oidc_user" "admin" {
  provider_id = data.nextcloud_user_oidc_provider.gitlab.provider_id
  user_id     = "alice"
}
