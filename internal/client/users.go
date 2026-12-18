// users.go - Nextcloud users (OCS Provisioning API, /cloud/users)
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// User is the subset of GET /cloud/users/{id} this provider manages.
// The response also carries profile fields (phone, address, website...),
// storage stats and both "displayname" and "display-name" (confirmed: same
// value) — "displayname" is used since it is also the write key.
type User struct {
	ID          string    `json:"id"`
	Enabled     bool      `json:"enabled"`
	DisplayName string    `json:"displayname"`
	Email       *string   `json:"email"` // confirmed: null (not "") when unset
	Quota       UserQuota `json:"quota"`
	Language    string    `json:"language"`
	Locale      string    `json:"locale"`
	Timezone    string    `json:"timezone"`
	Groups      []string  `json:"groups"`
	// e.g. "Database" (local account), "user_oidc", "LDAP".
	Backend string `json:"backend"`
	// Milliseconds since the epoch, 0 when the user never logged in.
	LastLogin int64 `json:"lastLogin"`
}

// UserQuota holds the quota object; only its "quota" member is used.
type UserQuota struct {
	Quota json.RawMessage `json:"quota"`
}

// Bytes returns the quota in bytes, -3 meaning unlimited. Observed as a JSON
// number on Nextcloud 35; a numeric or "none" string is accepted too,
// defensively, since that shape varies across Nextcloud versions.
func (q UserQuota) Bytes() (int64, error) {
	if len(q.Quota) == 0 || string(q.Quota) == "null" {
		return -3, nil
	}
	var n json.Number
	if err := json.Unmarshal(q.Quota, &n); err == nil {
		if i, err := n.Int64(); err == nil {
			return i, nil
		}
		if f, err := n.Float64(); err == nil {
			return int64(f), nil
		}
	}
	var s string
	if err := json.Unmarshal(q.Quota, &s); err == nil {
		if s == "none" {
			return -3, nil
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unexpected quota value %s", string(q.Quota))
}

// CreateUserRequest is the POST /cloud/users body. Confirmed accepted at
// creation: userid, password, email, displayName, quota (incl. "none"),
// language. Either password or email is required (no password + no email
// -> HTTP 400 / OCS 108); with email only, Nextcloud creates the user and
// tries to send a password-setup link (confirmed: still HTTP 200 and the
// user exists even when the instance has no working SMTP).
type CreateUserRequest struct {
	UserID      string `json:"userid"`
	Password    string `json:"password,omitempty"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Quota       string `json:"quota,omitempty"`
	Language    string `json:"language,omitempty"`
}

// CreateUser creates a user. Confirmed codes: duplicate -> HTTP 400 / OCS
// 102; weak password -> HTTP 400 / OCS 107 with a descriptive message.
func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) error {
	return c.ocs(ctx, http.MethodPost, "/cloud/users", req, nil)
}

// GetUser returns the user, or (nil, nil) if it does not exist (confirmed:
// HTTP 404 / OCS 404 "User does not exist").
func (c *Client) GetUser(ctx context.Context, id string) (*User, error) {
	var u User
	err := c.ocs(ctx, http.MethodGet, "/cloud/users/"+url.PathEscape(id), nil, &u)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// SetUserField updates a single user field — the API only supports one
// {key, value} pair per PUT. Confirmed keys: displayname, email (""
// clears it, read back as null), quota, password (the change is real: the
// old password stops working), language, locale, timezone. language,
// locale and timezone reject an invalid value (HTTP 400 / OCS 101 with a
// clear message) and CANNOT be reset to "" once set (HTTP 400). An unknown
// key answers HTTP 400 / OCS 113 with an empty message.
func (c *Client) SetUserField(ctx context.Context, id, key, value string) error {
	body := map[string]string{"key": key, "value": value}
	return c.ocs(ctx, http.MethodPut, "/cloud/users/"+url.PathEscape(id), body, nil)
}

// SetUserEnabled enables or disables a user (confirmed symmetric
// PUT /cloud/users/{id}/enable and /disable).
func (c *Client) SetUserEnabled(ctx context.Context, id string, enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	return c.ocs(ctx, http.MethodPut, "/cloud/users/"+url.PathEscape(id)+"/"+action, nil, nil)
}

// CheckCredentials verifies that this client's credentials can log in
// (GET /cloud/user, the current user — confirmed: HTTP 200 with a valid
// password, 401 with a wrong or rotated-out one). Used by acceptance tests to
// prove a password change really took effect, not just that it returned 200.
func (c *Client) CheckCredentials(ctx context.Context) error {
	return c.ocs(ctx, http.MethodGet, "/cloud/user", nil, nil)
}

// DeleteUser deletes a user AND their files. A user that no longer exists
// (confirmed: HTTP 404 / OCS 998) is treated as success.
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	err := c.ocs(ctx, http.MethodDelete, "/cloud/users/"+url.PathEscape(id), nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}
