// listing.go - Paged listings and server information, for data sources
//
// Confirmed against Nextcloud 35.0.3: /cloud/users/details returns users
// as an OBJECT keyed by user id (PHP's associative array), and — like any
// PHP array — an empty result as []; limit/offset page through both users
// and groups.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// listPageSize is the page size used for paged listings.
const listPageSize = 100

func pagedQuery(search string, offset int) string {
	return url.Values{
		"search": {search},
		"limit":  {strconv.Itoa(listPageSize)},
		"offset": {strconv.Itoa(offset)},
	}.Encode()
}

// ListUsers returns every user (with details) whose id, display name or
// email matches search ("" for all).
func (c *Client) ListUsers(ctx context.Context, search string) ([]User, error) {
	var all []User
	for offset := 0; ; offset += listPageSize {
		var out struct {
			Users json.RawMessage `json:"users"`
		}
		if err := c.ocs(ctx, http.MethodGet, "/cloud/users/details?"+pagedQuery(search, offset), nil, &out); err != nil {
			return nil, err
		}
		page, err := decodeKeyedUsers(out.Users)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < listPageSize {
			return all, nil
		}
	}
}

func decodeKeyedUsers(raw json.RawMessage) ([]User, error) {
	if len(raw) == 0 || string(raw) == "[]" || string(raw) == "null" {
		return nil, nil
	}
	var byID map[string]User
	if err := json.Unmarshal(raw, &byID); err != nil {
		return nil, fmt.Errorf("error decoding user list: %w", err)
	}
	users := make([]User, 0, len(byID))
	for _, u := range byID {
		users = append(users, u)
	}
	return users, nil
}

// ListGroups returns every group whose id or display name matches search.
func (c *Client) ListGroups(ctx context.Context, search string) ([]Group, error) {
	var all []Group
	for offset := 0; ; offset += listPageSize {
		var out struct {
			Groups []Group `json:"groups"`
		}
		if err := c.ocs(ctx, http.MethodGet, "/cloud/groups/details?"+pagedQuery(search, offset), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Groups...)
		if len(out.Groups) < listPageSize {
			return all, nil
		}
	}
}

// ServerVersion is capabilities' "version" object.
type ServerVersion struct {
	Major           int64  `json:"major"`
	Minor           int64  `json:"minor"`
	Micro           int64  `json:"micro"`
	String          string `json:"string"`
	Edition         string `json:"edition"`
	ExtendedSupport bool   `json:"extendedSupport"`
}

// Capabilities is /cloud/capabilities; the capabilities themselves are
// kept raw since every app contributes its own shape.
type Capabilities struct {
	Version      ServerVersion   `json:"version"`
	Capabilities json.RawMessage `json:"capabilities"`
}

func (c *Client) GetCapabilities(ctx context.Context) (*Capabilities, error) {
	var caps Capabilities
	if err := c.ocs(ctx, http.MethodGet, "/cloud/capabilities", nil, &caps); err != nil {
		return nil, err
	}
	return &caps, nil
}
