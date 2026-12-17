# terraform-provider-nextcloud

Terraform/OpenTofu provider for managing Nextcloud through its APIs.
Tested against Nextcloud 35 with both Terraform and OpenTofu (>= 1.11,
for write-only secrets).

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
