# terraform-provider-nextcloud

Terraform/OpenTofu provider for managing Nextcloud through its APIs.
Acceptance tests run in CI against Nextcloud 35 with both Terraform and
OpenTofu (>= 1.11, for write-only secrets).

Resources:

| Resource | Manages |
|---|---|
| `nextcloud_user` | Local accounts (write-only password, quota, ...) |
| `nextcloud_group` | Groups |
| `nextcloud_group_membership` | One user in one group (non-authoritative) |
| `nextcloud_user_oidc_provider` | OpenID Connect providers of the user_oidc app |
| `nextcloud_user_oidc_user` | OIDC users pre-provisioned before their first login |
| `nextcloud_external_storage` | External storage mounts (S3 incl. IRSA, local) |
| `nextcloud_share` | User, group and public-link shares |
| `nextcloud_app` | Apps: installed from the app store and enabled, or disabled |
| `nextcloud_app_config` | One app config value (like `occ config:app:set`) |

Data sources:

| Data source | Reads |
|---|---|
| `nextcloud_user`, `nextcloud_users` | One account, or a list |
| `nextcloud_group`, `nextcloud_groups` | One group with its members, or a list |
| `nextcloud_user_oidc_provider` | An OpenID Connect provider, by identifier |
| `nextcloud_external_storage` | A mount, by id or mount point |
| `nextcloud_shares` | The shares of a path |
| `nextcloud_apps` | Installed apps |
| `nextcloud_server_info` | Server version and capabilities |

See the [documentation on the registry](https://registry.terraform.io/providers/didaurel/nextcloud/latest/docs).

## Usage

```hcl
terraform {
  required_providers {
    nextcloud = {
      source = "didaurel/nextcloud"
    }
  }
}

provider "nextcloud" {
  endpoint = "https://cloud.example.com"
  username = "admin"
  password = var.nextcloud_app_password # an app password, not the real one
}
```

`endpoint`, `username` and `password` can also be provided through
`NEXTCLOUD_ENDPOINT`, `NEXTCLOUD_USERNAME` and `NEXTCLOUD_PASSWORD`.

## Development

Requirements: Go (see `go.mod`), OpenTofu or Terraform >= 1.11.

```sh
make build    # build the provider binary
make test     # unit tests, no Nextcloud needed
make docs     # regenerate docs/ after any schema/example change
```

Acceptance tests create and delete real objects: run them **only against a
throwaway instance**.

```sh
export NEXTCLOUD_ENDPOINT=https://nextcloud-test.example.com
export NEXTCLOUD_USERNAME=admin
export NEXTCLOUD_PASSWORD=...
make testacc
```

## License

[MPL-2.0](LICENSE)
