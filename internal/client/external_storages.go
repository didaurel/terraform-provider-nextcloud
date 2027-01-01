// external_storages.go - Global (admin-defined) mounts of the files_external app
//
// files_external has no OCS API for this: these are the plain-JSON
// endpoints behind the admin settings page. Every behavior below was
// confirmed against Nextcloud 35.0.3 / files_external 2.0.0:
//   - basic auth is accepted, no password confirmation is required;
//   - errors are {"message": "..."} (404 for a missing id, 422
//     "Unsatisfied backend parameters" for a missing backend parameter);
//   - a PARTIAL PUT answers HTTP 500, so updates always send everything;
//   - "password"-type parameters (S3 secret, SMB password...) read back as
//     "__unmodified__", and sending "__unmodified__" back on a PUT keeps
//     the stored value;
//   - an unreachable backend is still created (201), with status != 0 and
//     a statusMessage — so is an unknown backend id;
//   - create, update AND the single-storage GET all test the storage's
//     connectivity before answering: against an unreachable S3 host a GET
//     exceeded 30s. Reads therefore go through the list endpoint, and
//     writes get a longer timeout.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const externalStoragesPath = "/index.php/apps/files_external/globalstorages"

// UnmodifiedSecret is the placeholder the API returns instead of a stored
// password-type parameter, and accepts on a PUT to keep it unchanged.
const UnmodifiedSecret = "__unmodified__"

// externalStorageWriteTimeout bounds a create/update, which only answers
// once Nextcloud has tried to reach the storage (an S3 SDK retrying an
// unreachable host takes well over the default 30s). Too short and a
// create could time out client-side AFTER the storage was saved, leaving
// it orphaned outside Terraform's state.
const externalStorageWriteTimeout = 3 * time.Minute

// ExternalStorage is a global mount as returned by the API.
type ExternalStorage struct {
	ID            int64  `json:"id"`
	MountPoint    string `json:"mountPoint"`
	Backend       string `json:"backend"`
	AuthMechanism string `json:"authMechanism"`
	// Values are JSON-typed as sent (bool, string...). Extra keys can show
	// up (e.g. "isExternal" on a local storage).
	BackendOptions map[string]any `json:"backendOptions"`
	// Only echoes the options that were ever sent.
	MountOptions map[string]any `json:"mountOptions"`
	// Omitted (or null) when empty — both empty means "every user".
	ApplicableUsers  []string `json:"applicableUsers"`
	ApplicableGroups []string `json:"applicableGroups"`
	Priority         int64    `json:"priority"`
	// 0 = available; anything else comes with a StatusMessage.
	Status        int    `json:"status"`
	StatusMessage string `json:"statusMessage"`
}

// ExternalStorageRequest is the full body of a create or update.
type ExternalStorageRequest struct {
	MountPoint       string         `json:"mountPoint"`
	Backend          string         `json:"backend"`
	AuthMechanism    string         `json:"authMechanism"`
	BackendOptions   map[string]any `json:"backendOptions"`
	MountOptions     map[string]any `json:"mountOptions"`
	ApplicableUsers  []string       `json:"applicableUsers"`
	ApplicableGroups []string       `json:"applicableGroups"`
	Priority         int64          `json:"priority"`
}

// normalize makes sure empty lists go out as [] rather than null.
func (r *ExternalStorageRequest) normalize() {
	if r.ApplicableUsers == nil {
		r.ApplicableUsers = []string{}
	}
	if r.ApplicableGroups == nil {
		r.ApplicableGroups = []string{}
	}
}

func (c *Client) CreateExternalStorage(ctx context.Context, req ExternalStorageRequest) (*ExternalStorage, error) {
	req.normalize()
	var s ExternalStorage
	if err := c.plainJSON(ctx, http.MethodPost, externalStoragesPath, req, &s, externalStorageWriteTimeout); err != nil {
		return nil, err
	}
	return &s, nil
}

// ListExternalStorages returns every global storage. Unlike the
// single-storage GET, the list doesn't test connectivity, so it stays fast
// even when a storage is unreachable. Its Status/StatusMessage are
// therefore not meaningful.
func (c *Client) ListExternalStorages(ctx context.Context) ([]ExternalStorage, error) {
	var raw json.RawMessage
	if err := c.plainJSON(ctx, http.MethodGet, externalStoragesPath, nil, &raw, 0); err != nil {
		return nil, err
	}
	// PHP encodes an empty array as [] but an array keyed by storage id as
	// an object, so accept both.
	var list []ExternalStorage
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var byID map[string]ExternalStorage
	if err := json.Unmarshal(raw, &byID); err != nil {
		return nil, fmt.Errorf("error decoding external storage list: %w", err)
	}
	list = make([]ExternalStorage, 0, len(byID))
	for _, s := range byID {
		list = append(list, s)
	}
	return list, nil
}

// GetExternalStorage returns nil, nil when the storage doesn't exist. It
// goes through the list on purpose (see ListExternalStorages).
func (c *Client) GetExternalStorage(ctx context.Context, id int64) (*ExternalStorage, error) {
	list, err := c.ListExternalStorages(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, nil
}

// UpdateExternalStorage replaces the whole storage definition (a partial
// PUT is an HTTP 500).
func (c *Client) UpdateExternalStorage(ctx context.Context, id int64, req ExternalStorageRequest) (*ExternalStorage, error) {
	req.normalize()
	var s ExternalStorage
	if err := c.plainJSON(ctx, http.MethodPut, fmt.Sprintf("%s/%d", externalStoragesPath, id), req, &s, externalStorageWriteTimeout); err != nil {
		return nil, err
	}
	return &s, nil
}

// DeleteExternalStorage treats an already-missing storage as success.
// Deleting a storage also deletes every share inside it (confirmed).
func (c *Client) DeleteExternalStorage(ctx context.Context, id int64) error {
	err := c.plainJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", externalStoragesPath, id), nil, nil, 0)
	if isStorageNotFound(err) {
		return nil
	}
	return err
}

// isStorageNotFound is IsNotFound for these non-OCS endpoints: a missing
// storage is a 404 with a JSON {"message"} (confirmed: "Storage with ID
// \"999\" not found"), unlike a web server's or proxy's own 404 page.
func isStorageNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.HTTPStatus == http.StatusNotFound && e.Message != ""
}

// plainJSON calls a non-OCS JSON endpoint (path relative to BaseURL). A
// 2xx body is decoded into out (skipped when out is nil or the body is
// empty, e.g. DELETE's 204); an error body's {"message"} becomes the
// *Error's Message. timeout overrides the client's default when non-zero.
func (c *Client) plainJSON(ctx context.Context, method, path string, body, out any, timeout time.Duration) error {
	var reqBody []byte
	if body != nil {
		var err error
		reqBody, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("error encoding request body for %s %s: %w", method, path, err)
		}
	}

	resp, err := c.doWithTimeout(ctx, method, path, reqBody, timeout)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fmt.Errorf("error reading response of %s %s: %w", method, path, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &Error{Method: method, Path: path, HTTPStatus: resp.StatusCode}
		var msg struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.Message != "" {
			apiErr.Message = msg.Message
		} else {
			// e.g. the HTML "Internal Server Error" page of a partial PUT.
			apiErr.Body = truncate(string(raw), maxErrorBodyBytes)
		}
		return apiErr
	}

	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &Error{
			Method:     method,
			Path:       path,
			HTTPStatus: resp.StatusCode,
			Message:    "response is not the expected JSON (is files_external enabled, and the endpoint the Nextcloud root URL?)",
			Body:       truncate(string(raw), maxErrorBodyBytes),
		}
	}
	return nil
}
