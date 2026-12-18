data "nextcloud_server_info" "this" {}

locals {
  capabilities           = jsondecode(data.nextcloud_server_info.this.capabilities_json)
  link_password_enforced = local.capabilities.files_sharing.public.password.enforced
}

output "nextcloud_version" {
  value = data.nextcloud_server_info.this.version
}
