package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Shape trimmed from a real POST .../globalstorages response (files_external
// 2.0.0): no applicableUsers key when empty, secrets masked.
const observedS3Storage = `{"id":3,"mountPoint":"\/tfs3","backend":"amazons3","authMechanism":"amazons3::accesskey","backendOptions":{"bucket":"tfacc","hostname":"s3.invalid.example","port":"443","use_ssl":true,"key":"AKIATFACC","secret":"__unmodified__"},"priority":100,"applicableGroups":["tfshare-g1"],"status":1,"statusMessage":"Creation of bucket \"tfacc\" failed.","userProvided":false,"type":"system"}`

func TestCreateExternalStorageSendsEmptyListsAndDecodes(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.php/apps/files_external/globalstorages" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		// [] rather than null: the API treats both as "everyone", but an
		// explicit [] is what the admin UI sends.
		if !strings.Contains(string(raw), `"applicableUsers":[]`) {
			t.Errorf("applicableUsers must be sent as [], got %s", raw)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, observedS3Storage)
	})
	s, err := c.CreateExternalStorage(context.Background(), ExternalStorageRequest{MountPoint: "/tfs3", ApplicableGroups: []string{"tfshare-g1"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.ID != 3 || s.Status != 1 || s.ApplicableUsers != nil || s.BackendOptions["secret"] != UnmodifiedSecret || s.BackendOptions["use_ssl"] != true {
		t.Errorf("unexpected storage %+v", s)
	}
}

// The single-storage GET tests connectivity (slow on an unreachable
// storage), so reads must go through the list.
func TestGetExternalStorageUsesList(t *testing.T) {
	for name, body := range map[string]string{
		"keyed object": `{"3":` + observedS3Storage + `}`,
		"array":        `[` + observedS3Storage + `]`,
	} {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/index.php/apps/files_external/globalstorages" || r.Method != http.MethodGet {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				_, _ = io.WriteString(w, body)
			})
			if s, err := c.GetExternalStorage(context.Background(), 3); err != nil || s == nil || s.MountPoint != "/tfs3" {
				t.Fatalf("got (%+v, %v)", s, err)
			}
			if s, err := c.GetExternalStorage(context.Background(), 4); err != nil || s != nil {
				t.Fatalf("got (%+v, %v), want (nil, nil)", s, err)
			}
		})
	}
}

func TestListExternalStoragesEmpty(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})
	if l, err := c.ListExternalStorages(context.Background()); err != nil || len(l) != 0 {
		t.Fatalf("got (%+v, %v)", l, err)
	}
}

func TestExternalStorageErrorMessage(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{"message":"Unsatisfied backend parameters"}`)
	})
	_, err := c.CreateExternalStorage(context.Background(), ExternalStorageRequest{})
	if !IsStatus(err, http.StatusUnprocessableEntity, 0) || !strings.Contains(err.Error(), "Unsatisfied backend parameters") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestExternalStorageHTMLErrorKeepsBody(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><h2>Internal Server Error</h2></html>`)
	})
	_, err := c.UpdateExternalStorage(context.Background(), 1, ExternalStorageRequest{})
	if !IsStatus(err, http.StatusInternalServerError, 0) || !strings.Contains(err.Error(), "Internal Server Error") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestDeleteExternalStorageMissingIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"Storage with ID \"3\" not found"}`)
	})
	if err := c.DeleteExternalStorage(context.Background(), 3); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteExternalStorageNoContent(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.DeleteExternalStorage(context.Background(), 3); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateExternalStorageSendsWholeObject(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, k := range []string{"mountPoint", "backend", "authMechanism", "backendOptions", "mountOptions", "applicableUsers", "applicableGroups", "priority"} {
			if _, ok := body[k]; !ok {
				t.Errorf("PUT body misses %q (a partial PUT is an HTTP 500): %v", k, body)
			}
		}
		_, _ = io.WriteString(w, observedS3Storage)
	})
	if _, err := c.UpdateExternalStorage(context.Background(), 3, ExternalStorageRequest{MountPoint: "/tfs3"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
