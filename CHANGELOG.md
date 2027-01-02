# Changelog

## Unreleased

UPGRADE NOTES:

* `nextcloud_share`: `password_wo` now requires `password_wo_version`, and a user or group share's `permissions` must include 1 (read)
* `nextcloud_external_storage`: `s3.secret_key_wo` now requires `s3.secret_key_wo_version`, and `s3.sse_c_key_wo` requires `s3.sse_c_key_wo_version`. If one was missing, set it to 1: the secret is simply sent again

ENHANCEMENTS:

* `nextcloud_app_config`: plan-time warning when creating the resource would take over a value already set in Nextcloud
* `nextcloud_user_oidc_provider`: plan-time warning when changing `mapping_uid`, `unique_uid` or `provider_based_id` affects which account users log in to

BUG FIXES:

* `nextcloud_group`, `nextcloud_group_membership`: a group id containing `+`, `/` or `%` now reaches the right group. Destroying or renaming `R+D` used to act on the group `R D` instead; deleting `a/b` failed, and memberships of such groups were re-created on every plan
* All resources: a 404 that doesn't come from Nextcloud saying the object is missing (web server or proxy page, app not enabled) is now an error, instead of removing the resource from the state or reporting a deletion as successful
* `nextcloud_user`: a quota that Nextcloud rounds (`"1500 MB"` -> 1.5 GB) or an `email` with uppercase letters no longer fails the apply and taints the user
* `nextcloud_share`: `permissions` without 16 (share) on a link no longer fails the apply when Nextcloud adds it by itself
* `nextcloud_group`, `nextcloud_user`: an empty `display_name` is now rejected at plan time instead of failing the apply
* `nextcloud_external_storage`: changing `s3.access_key` now always sends the configured secret; the mount used to keep the previous key's secret
* `nextcloud_share`, `nextcloud_external_storage`: a link password, S3 secret key or SSE-C key set without its `_version` is now a plan-time error instead of being silently ignored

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
