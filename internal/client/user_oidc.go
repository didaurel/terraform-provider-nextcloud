// user_oidc.go - the user_oidc app's OCS API (/apps/user_oidc/api/v1):
// OpenID Connect providers and pre-provisioned OIDC users.
//
// Behavior confirmed on user_oidc 8.13.0 (Nextcloud 35.0.3), both by
// reading the app's controllers in a running instance and by curl:
//   - errors carry their text in data.message (meta.message is ""), which
//     ocs() already falls back to;
//   - the discovery endpoint is fetched and validated on create AND update
//     (an unreachable one -> HTTP 400 "The discovery endpoint is not
//     reachable."), so it must be reachable from the Nextcloud server;
//   - the client secret is never returned by any endpoint.
package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

const userOIDCBasePath = "/apps/user_oidc/api/v1"

// OIDCProvider is a provider as returned by GET/POST .../provider.
type OIDCProvider struct {
	ID                 int64          `json:"id"`
	Identifier         string         `json:"identifier"`
	ClientID           string         `json:"clientId"`
	DiscoveryEndpoint  string         `json:"discoveryEndpoint"`
	EndSessionEndpoint *string        `json:"endSessionEndpoint"`
	PostLogoutURI      *string        `json:"postLogoutUri"`
	Scope              string         `json:"scope"`
	Settings           map[string]any `json:"settings"`
}

// OIDCProviderRequest is the body of POST .../provider and PUT
// .../provider/{id} (parameter names from SettingsController). ClientSecret
// is required on create; on update, nil leaves the stored secret unchanged.
type OIDCProviderRequest struct {
	Identifier         string         `json:"identifier"`
	ClientID           string         `json:"clientId"`
	ClientSecret       *string        `json:"clientSecret,omitempty"`
	DiscoveryEndpoint  string         `json:"discoveryEndpoint"`
	Settings           map[string]any `json:"settings"`
	Scope              string         `json:"scope"`
	EndSessionEndpoint *string        `json:"endSessionEndpoint"`
	PostLogoutURI      *string        `json:"postLogoutUri"`
}

// CreateOIDCProvider creates a provider and returns it (the response is the
// full provider object, settings defaults included). A duplicate identifier
// answers HTTP 409.
func (c *Client) CreateOIDCProvider(ctx context.Context, req OIDCProviderRequest) (*OIDCProvider, error) {
	var p OIDCProvider
	if err := c.ocs(ctx, http.MethodPost, userOIDCBasePath+"/provider", req, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// ListOIDCProviders returns every provider, with its settings.
func (c *Client) ListOIDCProviders(ctx context.Context) ([]OIDCProvider, error) {
	var out []OIDCProvider
	if err := c.ocs(ctx, http.MethodGet, userOIDCBasePath+"/provider", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetOIDCProvider returns the provider with this id, or (nil, nil). There
// is no single-provider GET, so this filters the list.
func (c *Client) GetOIDCProvider(ctx context.Context, id int64) (*OIDCProvider, error) {
	providers, err := c.ListOIDCProviders(ctx)
	if err != nil {
		return nil, err
	}
	for i := range providers {
		if providers[i].ID == id {
			return &providers[i], nil
		}
	}
	return nil, nil
}

// GetOIDCProviderByIdentifier returns the provider with this identifier, or
// (nil, nil). Identifiers are unique (a duplicate create answers 409).
func (c *Client) GetOIDCProviderByIdentifier(ctx context.Context, identifier string) (*OIDCProvider, error) {
	providers, err := c.ListOIDCProviders(ctx)
	if err != nil {
		return nil, err
	}
	for i := range providers {
		if providers[i].Identifier == identifier {
			return &providers[i], nil
		}
	}
	return nil, nil
}

// UpdateOIDCProvider updates a provider. The identifier can't be changed:
// updateProvider looks the provider up by the identifier in the body and
// answers 404 if it doesn't exist. The response body isn't relied on —
// callers re-read with GetOIDCProvider.
func (c *Client) UpdateOIDCProvider(ctx context.Context, id int64, req OIDCProviderRequest) error {
	return c.ocs(ctx, http.MethodPut, userOIDCBasePath+"/provider/"+strconv.FormatInt(id, 10), req, nil)
}

// DeleteOIDCProvider deletes a provider; an already-deleted one (confirmed:
// HTTP 404) is treated as success.
func (c *Client) DeleteOIDCProvider(ctx context.Context, id int64) error {
	err := c.ocs(ctx, http.MethodDelete, userOIDCBasePath+"/provider/"+strconv.FormatInt(id, 10), nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// CreateOIDCUser pre-provisions a user for a provider, as if they had
// logged in through it, and returns their REAL Nextcloud user id. That id
// is the claim value as-is only when the provider's uniqueUid setting is
// off; with uniqueUid on (the API's default) it is a sha256 hash
// (confirmed: "tfoidc1" -> "f80399...51ae"). Idempotent (getOrCreate,
// confirmed: a second identical call returns the same id) — so it also
// silently adopts a user who already logged in.
func (c *Client) CreateOIDCUser(ctx context.Context, providerID int64, userID string) (string, error) {
	body := map[string]any{"providerId": providerID, "userId": userID}
	var out struct {
		UserID string `json:"user_id"`
	}
	if err := c.ocs(ctx, http.MethodPost, userOIDCBasePath+"/user", body, &out); err != nil {
		return "", err
	}
	if out.UserID == "" {
		return "", fmt.Errorf("user_oidc returned no user_id for %q", userID)
	}
	return out.UserID, nil
}

// DeleteOIDCUser deletes a user_oidc user AND their files, by their REAL
// Nextcloud id. Answers HTTP 404 both when the user doesn't exist and when
// it isn't a user_oidc user (confirmed on the local "admin" account), so a
// local account can never be deleted through this call; 404 is treated as
// success.
func (c *Client) DeleteOIDCUser(ctx context.Context, nextcloudUserID string) error {
	err := c.ocs(ctx, http.MethodDelete, userOIDCBasePath+"/user/"+url.PathEscape(nextcloudUserID), nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}
