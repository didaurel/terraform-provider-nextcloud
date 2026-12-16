# Changelog

## 0.1.0 (Unreleased)

FEATURES:

* **New Resource:** `nextcloud_group`
* **New Resource:** `nextcloud_user` (write-only `password_wo`, quota with unit-insensitive comparison)
* **New Resource:** `nextcloud_group_membership` (one resource per group/user pair, non-authoritative)
* Provider configuration: `endpoint`, `username`, `password` (app password recommended), `headers`, each with a `NEXTCLOUD_*` environment variable fallback
