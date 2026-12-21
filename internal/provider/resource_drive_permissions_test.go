// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

const permissionsPath = "/drive/v3/files/file1/permissions"

type driveStep struct {
	request   string
	pageToken string
	body      map[string]string
	status    int
	response  string
}

// Route the generated Drive client through a local server and check every request in order.
func testDriveClient(t *testing.T, steps ...driveStep) *apiClient {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		request := r.Method + " " + r.URL.Path
		if i >= len(steps) || steps[i].request != request {
			t.Errorf("unexpected request %d: %s", i+1, request)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		step := steps[i]
		q := r.URL.Query()
		if r.URL.Path == "/drive/v3/about" {
			if q.Get("fields") != "user(emailAddress)" {
				t.Errorf("unexpected about fields: %v", q)
			}
		} else {
			if q.Get("supportsAllDrives") != "true" || q.Has("useDomainAdminAccess") {
				t.Errorf("%s: unexpected shared drive options: %v", request, q)
			}
			if r.Method == http.MethodGet && (q.Get("fields") != "nextPageToken,permissions(id,type,emailAddress,domain,role,permissionDetails)" || q.Get("pageToken") != step.pageToken) {
				t.Errorf("%s: unexpected list parameters: %v", request, q)
			}
		}
		if step.body != nil {
			var got map[string]string
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !maps.Equal(got, step.body) {
				t.Errorf("%s: body = %v, want %v (error: %v)", request, got, step.body, err)
			}
		}
		if step.body["type"] == "user" || step.body["type"] == "group" {
			if q.Get("sendNotificationEmail") != "false" {
				t.Errorf("%s: expected sendNotificationEmail=false", request)
			}
		} else if q.Has("sendNotificationEmail") {
			t.Errorf("%s: unexpected sendNotificationEmail", request)
		}

		w.Header().Set("Content-Type", "application/json")
		if step.status != 0 {
			w.WriteHeader(step.status)
		}
		if step.response == "" {
			fmt.Fprint(w, "{}")
		} else {
			fmt.Fprint(w, step.response)
		}
	}))
	t.Cleanup(func() {
		server.Close()
		if got := int(calls.Load()); got != len(steps) {
			t.Errorf("got %d requests, want %d", got, len(steps))
		}
	})
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	transport := client.Transport
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		req := r.Clone(r.Context())
		req.URL.Scheme, req.URL.Host = endpoint.Scheme, endpoint.Host
		return transport.RoundTrip(req)
	})
	return &apiClient{client: client}
}

func TestApplyDrivePermissionChanges(t *testing.T) {
	client := testDriveClient(t,
		driveStep{request: "GET /drive/v3/about", response: `{"user":{"emailAddress":"ADMIN@example.com"}}`},
		driveStep{request: "POST " + permissionsPath, body: map[string]string{"type": "group", "emailAddress": "team@example.com", "role": "reader"}},
		driveStep{request: "POST " + permissionsPath, body: map[string]string{"type": "domain", "domain": "example.com", "role": "reader"}},
		driveStep{request: "PATCH " + permissionsPath + "/g1", body: map[string]string{"role": "writer"}},
		driveStep{request: "DELETE " + permissionsPath + "/g2"},
		driveStep{request: "PATCH " + permissionsPath + "/u1", body: map[string]string{"role": "reader"}},
	)
	svc, diags := client.NewDriveService()
	if diags.HasError() {
		t.Fatal(diags)
	}
	email, err := driveCallerEmail(t.Context(), svc)
	if err != nil {
		t.Fatal(err)
	}
	changes := drivePermissionChanges{
		Create: []drivePermission{
			{Type: "group", EmailAddress: "team@example.com", Role: "reader"},
			{Type: "domain", Domain: "example.com", Role: "reader"},
		},
		Update: []drivePermission{
			{ID: "u1", Type: "user", EmailAddress: "admin@example.com", Role: "reader"},
			{ID: "g1", Type: "group", EmailAddress: "admin@example.com", Role: "writer"},
		},
		Delete: []drivePermission{{ID: "g2", Type: "group", EmailAddress: "old@example.com"}},
	}
	if err := applyDrivePermissionChanges(t.Context(), svc, "file1", email, changes); err != nil {
		t.Fatal(err)
	}
}

func TestApplyDrivePermissionChangesStopsOnError(t *testing.T) {
	client := testDriveClient(t, driveStep{
		request: "POST " + permissionsPath, status: http.StatusForbidden,
		body: map[string]string{"type": "user", "emailAddress": "new@example.com", "role": "writer"},
	})
	svc, diags := client.NewDriveService()
	if diags.HasError() {
		t.Fatal(diags)
	}
	changes := drivePermissionChanges{
		Create: []drivePermission{{Type: "user", EmailAddress: "new@example.com", Role: "writer"}},
		Delete: []drivePermission{{ID: "g1", Type: "group", EmailAddress: "old@example.com"}},
	}
	if err := applyDrivePermissionChanges(t.Context(), svc, "file1", "admin@example.com", changes); err == nil {
		t.Fatal("expected create to fail")
	}
}

func TestListDirectDrivePermissionsDiscardsIncompleteResults(t *testing.T) {
	client := testDriveClient(t,
		driveStep{request: "GET " + permissionsPath, response: `{"permissions":[{"id":"a1","type":"anyone","role":"reader"}],"nextPageToken":"next"}`},
		driveStep{request: "GET " + permissionsPath, pageToken: "next", status: http.StatusForbidden},
	)
	svc, diags := client.NewDriveService()
	if diags.HasError() {
		t.Fatal(diags)
	}
	got, err := listDirectDrivePermissions(t.Context(), svc, "file1")
	if err == nil || len(got) != 0 {
		t.Fatalf("expected a list error without partial grants, got %v, %v", got, err)
	}
}
