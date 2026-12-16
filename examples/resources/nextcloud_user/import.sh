# The import ID is the user id. The password is not imported (write-only):
# set password_wo + password_wo_version afterwards only if you want
# Terraform to (re)set it.
terraform import nextcloud_user.alice alice
