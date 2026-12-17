// shares.go - OCS Share API (files_sharing)
//
// Every call acts AS the authenticated account: shares are created on, and
// listed from, that account's own files (home or mounts it sees). Behaviors
// confirmed against Nextcloud 35.0.3:
//   - the single GET returns data as a ONE-ELEMENT ARRAY, the POST and PUT
//     an object;
//   - a share follows its file: after a rename, "path" is the new path;
//   - creating a user/group share that already exists answers HTTP 200 with
//     the EXISTING share and silently ignores the new parameters — callers
//     must check for it first (links are exempt: several per path are fine);
//   - shareWith can't be updated (400 "Wrong or no update parameter
//     given");
//   - a link's password and share_with read back as "redacted";
//   - a missing path, unknown recipient, or missing share id is HTTP 404;
//   - deleting the recipient (or the mount the file lives on) deletes the
//     share.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

const sharesPath = "/apps/files_sharing/api/v1/shares"

// Share types used by this provider (the API has more: email, federated,
// team...).
const (
	ShareTypeUser  = 0
	ShareTypeGroup = 1
	ShareTypeLink  = 3
)

// Share is a share as returned by the API (only the fields used).
type Share struct {
	ID          string `json:"id"`
	ShareType   int    `json:"share_type"`
	UIDOwner    string `json:"uid_owner"`
	Permissions int64  `json:"permissions"`
	// "YYYY-MM-DD HH:MM:SS", or null.
	Expiration string `json:"expiration"`
	Token      string `json:"token"`
	URL        string `json:"url"`
	Note       string `json:"note"`
	Label      string `json:"label"`
	Path       string `json:"path"`
	ShareWith  string `json:"share_with"`
	// 0/1 as observed; FlexBool also accepts a JSON boolean defensively.
	HideDownload FlexBool `json:"hide_download"`
}

// FlexBool decodes a JSON boolean, 0/1, or "0"/"1".
type FlexBool bool

func (b *FlexBool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true", "1", `"1"`, `"true"`:
		*b = true
	case "false", "0", `"0"`, `"false"`, "null", `""`:
		*b = false
	default:
		return fmt.Errorf("unexpected boolean value %s", data)
	}
	return nil
}

// CreateShareRequest holds the create parameters. Zero values are omitted
// so the API applies its own defaults (e.g. permissions 31 for a user or
// group share, 17 for a link).
type CreateShareRequest struct {
	Path        string `json:"path"`
	ShareType   int    `json:"shareType"`
	ShareWith   string `json:"shareWith,omitempty"`
	Permissions int64  `json:"permissions,omitempty"`
	Password    string `json:"password,omitempty"`
	ExpireDate  string `json:"expireDate,omitempty"`
	Note        string `json:"note,omitempty"`
	Label       string `json:"label,omitempty"`
}

func (c *Client) CreateShare(ctx context.Context, req CreateShareRequest) (*Share, error) {
	var s Share
	if err := c.ocs(ctx, http.MethodPost, sharesPath, req, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// GetShare returns nil, nil when the share doesn't exist.
func (c *Client) GetShare(ctx context.Context, id string) (*Share, error) {
	var list []Share
	err := c.ocs(ctx, http.MethodGet, sharesPath+"/"+url.PathEscape(id), nil, &list)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return &list[0], nil
}

// ListSharesForPath returns the authenticated account's shares of exactly
// that file or folder (not of its contents). A missing path is an HTTP 404
// error.
func (c *Client) ListSharesForPath(ctx context.Context, path string) ([]Share, error) {
	var list []Share
	q := url.Values{"path": {path}}
	if err := c.ocs(ctx, http.MethodGet, sharesPath+"?"+q.Encode(), nil, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// UpdateShare sends the given parameters (API names, e.g. "permissions",
// "expireDate", "hideDownload"). An empty expireDate removes the
// expiration.
func (c *Client) UpdateShare(ctx context.Context, id string, params map[string]any) (*Share, error) {
	var s Share
	if err := c.ocs(ctx, http.MethodPut, sharesPath+"/"+url.PathEscape(id), params, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// DeleteShare treats an already-missing share as success.
func (c *Client) DeleteShare(ctx context.Context, id string) error {
	err := c.ocs(ctx, http.MethodDelete, sharesPath+"/"+url.PathEscape(id), nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// ensure FlexBool satisfies json.Unmarshaler.
var _ json.Unmarshaler = (*FlexBool)(nil)
