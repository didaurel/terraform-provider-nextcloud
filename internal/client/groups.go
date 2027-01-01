// groups.go - Nextcloud groups (OCS Provisioning API, /cloud/groups)
package client

import (
	"context"
	"net/http"
	"net/url"
)

// Group is a Nextcloud group as returned by GET /cloud/groups/details.
type Group struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayname"`
	UserCount   int64    `json:"usercount"`
	Disabled    FlexBool `json:"disabled"`
}

// groupPath returns the /cloud/groups/{id} path of a group.
//
// The id is escaped TWICE: on these routes only, Nextcloud's
// GroupsController calls urldecode() on a parameter the router has already
// decoded. Escaped once, "R+D" reaches the controller as "R D" (confirmed:
// deleting "R+D" deleted the group "R D"), and the %2F of "a/b" is refused
// by Apache with an HTML 404. The inner escaping must be QueryEscape, the
// exact inverse of urldecode(): PathEscape leaves "+" as is.
func groupPath(id string) string {
	return "/cloud/groups/" + url.PathEscape(url.QueryEscape(id))
}

// CreateGroup creates a group. An empty displayName lets Nextcloud default
// it to the group id (confirmed empirically).
//
// Confirmed codes: duplicate id -> HTTP 400 / OCS 102 ("group exists").
func (c *Client) CreateGroup(ctx context.Context, id, displayName string) error {
	body := map[string]string{"groupid": id}
	if displayName != "" {
		body["displayname"] = displayName
	}
	return c.ocs(ctx, http.MethodPost, "/cloud/groups", body, nil)
}

// GetGroup returns the group with exactly this id, or (nil, nil) if it does
// not exist.
//
// There is no endpoint returning a single group's details: GET
// /cloud/groups/{id} only lists its members. /cloud/groups/details is used
// instead, but its `search` parameter is a SUBSTRING match (confirmed
// empirically: search=tfgroup2 also returned tfgroup22), so the result is
// filtered on the exact id here — otherwise a group could silently be read
// as another one whose id merely contains it.
func (c *Client) GetGroup(ctx context.Context, id string) (*Group, error) {
	var out struct {
		Groups []Group `json:"groups"`
	}
	if err := c.ocs(ctx, http.MethodGet, "/cloud/groups/details?search="+url.QueryEscape(id), nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Groups {
		if out.Groups[i].ID == id {
			return &out.Groups[i], nil
		}
	}
	return nil, nil
}

// SetGroupDisplayName renames a group (its id never changes).
//
// Confirmed codes: missing group -> HTTP 404 / OCS 998.
func (c *Client) SetGroupDisplayName(ctx context.Context, id, displayName string) error {
	body := map[string]string{"key": "displayname", "value": displayName}
	return c.ocs(ctx, http.MethodPut, groupPath(id), body, nil)
}

// DeleteGroup deletes a group. Deleting a group that no longer exists is
// treated as success (standard provider convention, so a destroy doesn't get
// stuck on an object already removed outside Terraform).
//
// Confirmed empirically: unlike users (HTTP 404), deleting a missing group
// answers HTTP 400 / OCS 101 — so a plain IsNotFound check would miss it.
func (c *Client) DeleteGroup(ctx context.Context, id string) error {
	err := c.ocs(ctx, http.MethodDelete, groupPath(id), nil, nil)
	if IsStatus(err, http.StatusBadRequest, 101) {
		return nil
	}
	return err
}
