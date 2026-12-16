terraform {
  required_providers {
    nextcloud = {
      source = "didaurel/nextcloud"
    }
  }
}

# Credentials can also come from NEXTCLOUD_ENDPOINT / NEXTCLOUD_USERNAME /
# NEXTCLOUD_PASSWORD. Prefer an app password (Settings > Security >
# Devices & sessions) over the account's real password.
provider "nextcloud" {
  endpoint = "https://cloud.example.com"
  username = "admin"
  password = var.nextcloud_app_password
}

variable "nextcloud_app_password" {
  type      = string
  sensitive = true
}
