data "nextcloud_users" "contractors" {
  search = "@contractor.example.com"
}

output "contractor_ids" {
  value = data.nextcloud_users.contractors.users[*].user_id
}
