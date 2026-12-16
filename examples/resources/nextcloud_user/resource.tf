resource "nextcloud_user" "alice" {
  user_id      = "alice"
  display_name = "Alice Martin"
  email        = "alice@example.com"

  # Write-only (Terraform/OpenTofu >= 1.11): never stored in state.
  # Bump password_wo_version to apply a new value.
  password_wo         = var.alice_password
  password_wo_version = 1

  quota    = "50 GB"
  language = "fr"
  locale   = "fr_FR"
  timezone = "Europe/Paris"
}

# Email only: Nextcloud sends the user a link to set their own password.
resource "nextcloud_user" "bob" {
  user_id = "bob"
  email   = "bob@example.com"
}

variable "alice_password" {
  type      = string
  sensitive = true
}
