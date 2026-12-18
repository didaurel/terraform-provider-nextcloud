# An account provisioned by single sign-on, not by Terraform.
data "nextcloud_user" "alice" {
  user_id = "alice"
}

output "alice_groups" {
  value = data.nextcloud_user.alice.groups
}
