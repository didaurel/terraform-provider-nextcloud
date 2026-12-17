// apps.go - Apps (provisioning API) and app config values
//
// Behaviors confirmed against Nextcloud 35.0.3:
//   - POST /cloud/apps/{id} INSTALLS the app from the app store when it
//     isn't installed (≈6s, a download), then enables it for everyone —
//     also resetting any restriction to groups;
//   - DELETE /cloud/apps/{id} only disables: there is no uninstall API;
//   - GET /cloud/apps/{id} returns the app's info.xml data (version...) but
//     NOT whether it is enabled — that comes from ?filter=enabled; an app
//     that isn't installed is HTTP 404 / OCS 998;
//   - disabling an always-enabled app (e.g. "files") is HTTP 500;
//   - config values: a key never set reads as ""; DELETE restores the
//     default; typed keys are normalized on write (a boolean key sent
//     "yes" reads back "1"); the API refuses installed_version, enabled and
//     types for every app, and core's public_*/remote_* keys, but accepts
//     anything else — including keys of apps that don't exist.
package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const (
	appsPath      = "/cloud/apps"
	appConfigPath = "/apps/provisioning_api/api/v1/config/apps"
)

// appInstallTimeout covers an app store download on enable.
const appInstallTimeout = 3 * time.Minute

// AppInfo is the subset of an app's info used here.
type AppInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// GetAppInfo returns nil, nil when the app isn't installed.
func (c *Client) GetAppInfo(ctx context.Context, id string) (*AppInfo, error) {
	var info AppInfo
	err := c.ocs(ctx, http.MethodGet, appsPath+"/"+url.PathEscape(id), nil, &info)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &info, nil
}

// ListApps lists app ids; filter is "enabled", "disabled" (installed but
// disabled) or "" for both.
func (c *Client) ListApps(ctx context.Context, filter string) ([]string, error) {
	p := appsPath
	if filter != "" {
		p += "?" + url.Values{"filter": {filter}}.Encode()
	}
	var out struct {
		Apps []string `json:"apps"`
	}
	if err := c.ocs(ctx, http.MethodGet, p, nil, &out); err != nil {
		return nil, err
	}
	return out.Apps, nil
}

// IsAppEnabled reports whether id is enabled (for everyone or for groups).
func (c *Client) IsAppEnabled(ctx context.Context, id string) (bool, error) {
	enabled, err := c.ListApps(ctx, "enabled")
	if err != nil {
		return false, err
	}
	for _, a := range enabled {
		if a == id {
			return true, nil
		}
	}
	return false, nil
}

// EnableApp installs the app from the store if needed, then enables it for
// everyone.
func (c *Client) EnableApp(ctx context.Context, id string) error {
	return c.ocsWithTimeout(ctx, http.MethodPost, appsPath+"/"+url.PathEscape(id), nil, nil, appInstallTimeout)
}

// DisableApp disables the app (its files stay installed).
func (c *Client) DisableApp(ctx context.Context, id string) error {
	return c.ocs(ctx, http.MethodDelete, appsPath+"/"+url.PathEscape(id), nil, nil)
}

func appConfigKeyPath(app, key string) string {
	return appConfigPath + "/" + url.PathEscape(app) + "/" + url.PathEscape(key)
}

// GetAppConfigValue returns the stored value, "" when the key isn't set.
func (c *Client) GetAppConfigValue(ctx context.Context, app, key string) (string, error) {
	var out struct {
		Data string `json:"data"`
	}
	if err := c.ocs(ctx, http.MethodGet, appConfigKeyPath(app, key), nil, &out); err != nil {
		return "", err
	}
	return out.Data, nil
}

func (c *Client) SetAppConfigValue(ctx context.Context, app, key, value string) error {
	return c.ocs(ctx, http.MethodPost, appConfigKeyPath(app, key), map[string]string{"value": value}, nil)
}

// DeleteAppConfigValue removes the value, restoring the app's default.
func (c *Client) DeleteAppConfigValue(ctx context.Context, app, key string) error {
	return c.ocs(ctx, http.MethodDelete, appConfigKeyPath(app, key), nil, nil)
}
