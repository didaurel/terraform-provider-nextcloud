# Changelog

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
