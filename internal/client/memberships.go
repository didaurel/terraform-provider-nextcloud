// memberships.go - group membership of users (OCS Provisioning API)
package client

import (
	"context"
	"net/http"
	"net/url"
)

// AddUserToGroup adds a user to a group. Idempotent: confirmed that adding a
// user who is already a member answers HTTP 200.
//
// Confirmed codes on this endpoint: missing group -> HTTP 400 / OCS 102,
// missing user -> HTTP 400 / OCS 103 (both with an empty message, hence the
// dedicated checks in the resource).
func (c *Client) AddUserToGroup(ctx context.Context, userID, groupID string) error {
	body := map[string]string{"groupid": groupID}
	return c.ocs(ctx, http.MethodPost, "/cloud/users/"+url.PathEscape(userID)+"/groups", body, nil)
}

// RemoveUserFromGroup removes a user from a group. Idempotent: confirmed
// that removing a non-member answers HTTP 200, and the DELETE's JSON body is
// honored. A user that no longer exists (confirmed: HTTP 400 / OCS 103) is
// treated as success — the membership is gone either way.
func (c *Client) RemoveUserFromGroup(ctx context.Context, userID, groupID string) error {
	body := map[string]string{"groupid": groupID}
	err := c.ocs(ctx, http.MethodDelete, "/cloud/users/"+url.PathEscape(userID)+"/groups", body, nil)
	if IsStatus(err, http.StatusBadRequest, 103) {
		return nil
	}
	return err
}

// GetGroupMembers lists the user ids of a group. found is false when the
// group does not exist (confirmed: HTTP 404 "The requested group could not
// be found").
func (c *Client) GetGroupMembers(ctx context.Context, groupID string) (members []string, found bool, err error) {
	var out struct {
		Users []string `json:"users"`
	}
	err = c.ocs(ctx, http.MethodGet, "/cloud/groups/"+url.PathEscape(groupID)+"/users", nil, &out)
	if IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return out.Users, true, nil
}
