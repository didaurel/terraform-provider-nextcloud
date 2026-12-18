# Changelog

## 0.2.0 (December 18, 2026)

FEATURES:

* **New Resource:** `nextcloud_app` (install from the app store and enable, or keep disabled; `disable_on_destroy` defaults to false; group restrictions reported read-only)
* **New Resource:** `nextcloud_app_config` (one app config value, e.g. core sharing policies; Nextcloud's value normalization isn't reported as drift)
* **New Data Sources:** `nextcloud_user`, `nextcloud_users`, `nextcloud_group` (with members), `nextcloud_groups`, `nextcloud_user_oidc_provider` (by identifier), `nextcloud_external_storage` (by id or mount point), `nextcloud_shares` (shares of a path), `nextcloud_server_info` (version and capabilities), `nextcloud_apps`

## 0.1.0 (December 17, 2026)

FEATURES:

* **New Resource:** `nextcloud_group`
* **New Resource:** `nextcloud_user` (write-only `password_wo`, quota with unit-insensitive comparison)
* **New Resource:** `nextcloud_group_membership` (one resource per group/user pair, non-authoritative)
* **New Resource:** `nextcloud_user_oidc_provider` (user_oidc app: all provider settings, write-only client secret, group provisioning with whitelist regex)
* **New Resource:** `nextcloud_user_oidc_user` (pre-provision OIDC users, e.g. to grant admin rights before their first login; keeps the account on destroy by default)
* **New Resource:** `nextcloud_external_storage` (files_external global mounts: S3 with static or default-chain/IRSA credentials, local; write-only secrets; plan-time warning when a change would break the mount's shares)
* **New Resource:** `nextcloud_share` (user, group and public-link shares of the provider account's files, external storages included; write-only link password; refuses to silently adopt an existing share)
* Provider configuration: `endpoint`, `username`, `password` (app password recommended), `headers`, each with a `NEXTCLOUD_*` environment variable fallback
