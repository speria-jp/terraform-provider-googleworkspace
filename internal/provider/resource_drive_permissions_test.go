// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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

const (
	listGrants = "GET " + permissionsPath
	adminGrant = `{"id":"u1","type":"user","emailAddress":"admin@example.com","role":"organizer"}`
	groupGrant = `{"id":"g1","type":"group","emailAddress":"a@example.com","role":"reader"}`
	rootGrants = `{"permissions":[` + adminGrant + "," + groupGrant + `]}`
)

func TestResourceDrivePermissionsSchema(t *testing.T) {
	resource := resourceDrivePermissions()
	for _, p := range []map[string]interface{}{
		{"type": "invalid", "role": "reader"},
		{"type": "anyone", "role": "owner"},
		{"type": "group", "role": "writer", "email_address": "Team@example.com"},
		{"type": "domain", "role": "reader", "domain": "Example.com"},
	} {
		config := terraform.NewResourceConfigRaw(map[string]interface{}{"file_id": "file1", "permissions": []interface{}{p}})
		if !resource.Validate(config).HasError() {
			t.Errorf("expected schema validation to reject %v", p)
		}
	}
}

func TestResourceDrivePermissionsRead(t *testing.T) {
	client := testDriveClient(t,
		driveStep{request: listGrants, response: `{"nextPageToken":"next","permissions":[
			{"id":"u1","type":"user","emailAddress":"admin@example.com","role":"organizer","permissionDetails":[{"inherited":true,"role":"organizer"}]},
			{"id":"g1","type":"group","emailAddress":"a@example.com","role":"reader","permissionDetails":[{"inherited":true,"role":"reader"},{"inherited":false,"role":"writer"}]}
		]}`},
		driveStep{request: listGrants, pageToken: "next", response: `{"permissions":[{"id":"a1","type":"anyone","role":"reader"}]}`},
	)
	resource := resourceDrivePermissions()
	d := resource.Data(nil)
	d.SetId("file1")
	imported, err := resource.Importer.StateContext(t.Context(), d, client)
	if err != nil {
		t.Fatal(err)
	}
	d = imported[0]
	if diags := resource.ReadContext(t.Context(), d, client); diags.HasError() {
		t.Fatal(diags)
	}
	if d.Get("file_id") != "file1" || d.Id() != "file1" {
		t.Fatalf("unexpected import: %v", d.State())
	}
	got := expandDrivePermissions(d.Get("permissions"))
	if len(got) != 2 ||
		!slices.Contains(got, drivePermission{ID: "g1", Type: "group", EmailAddress: "a@example.com", Role: "writer"}) ||
		!slices.Contains(got, drivePermission{ID: "a1", Type: "anyone", Role: "reader"}) {
		t.Errorf("unexpected direct permissions: %+v", got)
	}
}

func TestResourceDrivePermissionsReadNotFound(t *testing.T) {
	client := testDriveClient(t, driveStep{request: listGrants, status: http.StatusNotFound})
	resource := resourceDrivePermissions()
	d := resource.Data(nil)
	d.SetId("file1")
	err := checkDiags(resource.ReadContext(t.Context(), d, client))
	if err == nil || !strings.Contains(err.Error(), "terraform state rm") || d.Id() != "file1" {
		t.Fatalf("expected 404 guidance and unchanged ID, got %v, ID %q", err, d.Id())
	}
}

func TestResourceDrivePermissionsCreateConflicts(t *testing.T) {
	client := testDriveClient(t, driveStep{request: listGrants, response: rootGrants})
	resource := resourceDrivePermissions()
	d := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
		"file_id": "file1",
		"permissions": []interface{}{
			map[string]interface{}{"type": "group", "email_address": "a@example.com", "role": "writer"},
			map[string]interface{}{"type": "anyone", "role": "reader"},
		},
	})
	err := checkDiags(resource.CreateContext(t.Context(), d, client))
	if err == nil || d.Id() != "" {
		t.Fatalf("expected create to fail without ID, got %v, ID %q", err, d.Id())
	}
	for _, want := range []string{"terraform import", "user:admin@example.com", "group:a@example.com"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in %v", want, err)
		}
	}
}

func TestResourceDrivePermissionsCreateRetry(t *testing.T) {
	client := testDriveClient(t,
		driveStep{request: listGrants, response: `{"permissions":[` + adminGrant + `]}`},
		driveStep{request: "POST " + permissionsPath, body: map[string]string{"type": "group", "emailAddress": "a@example.com", "role": "reader"}},
		driveStep{request: listGrants, status: http.StatusInternalServerError},
		driveStep{request: listGrants, response: rootGrants},
		driveStep{request: listGrants, response: rootGrants},
	)
	resource := resourceDrivePermissions()
	config := map[string]interface{}{
		"file_id": "file1",
		"permissions": []interface{}{
			map[string]interface{}{"type": "user", "email_address": "admin@example.com", "role": "organizer"},
			map[string]interface{}{"type": "group", "email_address": "a@example.com", "role": "reader"},
		},
	}
	d := schema.TestResourceDataRaw(t, resource.Schema, config)
	if diags := resource.CreateContext(t.Context(), d, client); !diags.HasError() || d.Id() != "" {
		t.Fatalf("expected read failure without ID, got %v, ID %q", diags, d.Id())
	}
	d = schema.TestResourceDataRaw(t, resource.Schema, config)
	if diags := resource.CreateContext(t.Context(), d, client); diags.HasError() {
		t.Fatal(diags)
	}
	got := expandDrivePermissions(d.Get("permissions"))
	if d.Id() != "file1" || len(got) != 2 ||
		!slices.Contains(got, drivePermission{ID: "u1", Type: "user", EmailAddress: "admin@example.com", Role: "organizer"}) ||
		!slices.Contains(got, drivePermission{ID: "g1", Type: "group", EmailAddress: "a@example.com", Role: "reader"}) {
		t.Fatalf("expected both grants after retry, got ID %q, %+v", d.Id(), got)
	}
	diff, err := resource.Diff(t.Context(), d.State(), terraform.NewResourceConfigRaw(config), client)
	if err != nil || !diff.Empty() {
		t.Fatalf("unexpected diff after retry: %v, %v", diff, err)
	}
}

func TestResourceDrivePermissionsUpdateTargets(t *testing.T) {
	for _, tt := range []struct {
		name, response, want string
	}{
		{"reassigned address", `{"permissions":[{"id":"g1","type":"group","emailAddress":"b@example.com","role":"reader"},{"id":"g2","type":"group","emailAddress":"a@example.com","role":"reader"}]}`, "group:b@example.com"},
		{"missing grant", `{"permissions":[]}`, "missing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := testDriveClient(t,
				driveStep{request: listGrants, response: rootGrants},
				driveStep{request: listGrants, response: tt.response},
			)
			resource := resourceDrivePermissions()
			d := resource.Data(nil)
			d.SetId("file1")
			if diags := resource.ReadContext(t.Context(), d, client); diags.HasError() {
				t.Fatal(diags)
			}
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"file_id": "file1",
				"permissions": []interface{}{
					map[string]interface{}{"type": "group", "email_address": "a@example.com", "role": "writer"},
					map[string]interface{}{"type": "anyone", "role": "reader"},
				},
			})
			state := d.State()
			diff, err := resource.Diff(t.Context(), state, config, client)
			if err != nil {
				t.Fatal(err)
			}
			_, diags := resource.Apply(t.Context(), state, diff, client)
			err = checkDiags(diags)
			for _, want := range []string{"g1", "group:a@example.com", tt.want, "u1", "terraform plan"} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("expected %q in %v", want, err)
				}
			}
		})
	}
}

func TestResourceDrivePermissionsUpdateAndDestroy(t *testing.T) {
	about := driveStep{request: "GET /drive/v3/about", response: `{"user":{"emailAddress":"ADMIN@example.com"}}`}
	client := testDriveClient(t,
		driveStep{request: listGrants, response: rootGrants},
		driveStep{request: listGrants, response: rootGrants},
		about,
		driveStep{request: "PATCH " + permissionsPath + "/g1", body: map[string]string{"role": "writer"}},
		driveStep{request: "PATCH " + permissionsPath + "/u1", body: map[string]string{"role": "reader"}},
		driveStep{request: listGrants, response: `{"permissions":[
			{"id":"u1","type":"user","emailAddress":"admin@example.com","role":"reader"},
			{"id":"g1","type":"group","emailAddress":"a@example.com","role":"writer"}
		]}`},
		about,
		driveStep{request: "DELETE " + permissionsPath + "/g1"},
		driveStep{request: "DELETE " + permissionsPath + "/u1"},
	)
	resource := resourceDrivePermissions()
	d := resource.Data(nil)
	d.SetId("file1")
	if diags := resource.ReadContext(t.Context(), d, client); diags.HasError() {
		t.Fatal(diags)
	}
	state := d.State()
	config := terraform.NewResourceConfigRaw(map[string]interface{}{
		"file_id": "file1",
		"permissions": []interface{}{
			map[string]interface{}{"type": "user", "email_address": "admin@example.com", "role": "reader"},
			map[string]interface{}{"type": "group", "email_address": "a@example.com", "role": "writer"},
		},
	})
	diff, err := resource.Diff(t.Context(), state, config, client)
	if err != nil {
		t.Fatal(err)
	}
	updated, diags := resource.Apply(t.Context(), state, diff, client)
	if diags.HasError() {
		t.Fatal(diags)
	}
	destroyed, diags := resource.Apply(t.Context(), updated, &terraform.InstanceDiff{Destroy: true}, client)
	if diags.HasError() || destroyed != nil {
		t.Fatalf("unexpected result after destroy: %v, %v", destroyed, diags)
	}
}

func TestResourceDrivePermissionsValidateBeforeRequests(t *testing.T) {
	client := testDriveClient(t)
	resource := resourceDrivePermissions()
	d := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
		"file_id": "file1",
		"permissions": []interface{}{
			map[string]interface{}{"type": "group", "email_address": "a@example.com", "role": "reader"},
			map[string]interface{}{"type": "group", "email_address": "a@example.com", "role": "writer"},
		},
	})
	if diags := resource.CreateContext(t.Context(), d, client); !diags.HasError() {
		t.Fatal("expected duplicate group to fail creation")
	}
	d.SetId("file1")
	if diags := resource.UpdateContext(t.Context(), d, client); !diags.HasError() {
		t.Fatal("expected duplicate group to fail update")
	}
}

func TestResourceDrivePermissionsUpdateErrorState(t *testing.T) {
	a := drivePermission{ID: "g1", Type: "group", EmailAddress: "a@example.com", Role: "reader"}
	b := drivePermission{ID: "g2", Type: "group", EmailAddress: "b@example.com", Role: "reader"}
	promoteA := map[string]interface{}{"type": a.Type, "email_address": a.EmailAddress, "role": "writer"}
	replaceWithB := map[string]interface{}{"type": b.Type, "email_address": b.EmailAddress, "role": b.Role}
	listA := driveStep{request: listGrants, response: `{"permissions":[` + groupGrant + `]}`}
	listBoth := driveStep{request: listGrants, response: `{"permissions":[` + groupGrant + `,{"id":"g2","type":"group","emailAddress":"b@example.com","role":"reader"}]}`}
	about := driveStep{request: "GET /drive/v3/about", response: `{"user":{"emailAddress":"admin@example.com"}}`}
	createB := driveStep{request: "POST " + permissionsPath, body: map[string]string{"type": "group", "emailAddress": b.EmailAddress, "role": b.Role}}
	updateA := driveStep{request: "PATCH " + permissionsPath + "/g1", body: map[string]string{"role": "writer"}}
	updateFailed := driveStep{request: updateA.request, body: updateA.body, status: http.StatusForbidden, response: `{"error":{"code":403,"message":"update failed"}}`}
	deleteFailed := driveStep{request: "DELETE " + permissionsPath + "/g1", status: http.StatusForbidden, response: `{"error":{"code":403,"message":"delete failed"}}`}
	listFailed := driveStep{request: listGrants, status: http.StatusInternalServerError, response: `{"error":{"code":500,"message":"list failed"}}`}

	for _, tt := range []struct {
		name       string
		desired    map[string]interface{}
		steps      []driveStep
		want       []drivePermission
		wantErrors []string
	}{
		{
			name:       "list before role change returns 404",
			desired:    promoteA,
			steps:      []driveStep{{request: listGrants, status: http.StatusNotFound}},
			want:       []drivePermission{a},
			wantErrors: []string{"404", "terraform state rm"},
		},
		{
			name:       "role change fails",
			desired:    promoteA,
			steps:      []driveStep{listA, about, updateFailed, listA},
			want:       []drivePermission{a},
			wantErrors: []string{"update failed"},
		},
		{
			name:       "create succeeds and removal fails",
			desired:    replaceWithB,
			steps:      []driveStep{listA, about, createB, deleteFailed, listBoth},
			want:       []drivePermission{a, b},
			wantErrors: []string{"delete failed"},
		},
		{
			name:       "removal and subsequent read fail",
			desired:    replaceWithB,
			steps:      []driveStep{listA, about, createB, deleteFailed, listFailed},
			want:       []drivePermission{a},
			wantErrors: []string{"delete failed", "list failed", "refresh", "-refresh=false", "plan", "destroy"},
		},
		{
			name:       "role change succeeds and subsequent read fails",
			desired:    promoteA,
			steps:      []driveStep{listA, about, updateA, listFailed},
			want:       []drivePermission{a},
			wantErrors: []string{"list failed", "refresh", "-refresh=false"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := testDriveClient(t, append([]driveStep{listA}, tt.steps...)...)
			resource := resourceDrivePermissions()
			d := resource.Data(nil)
			d.SetId("file1")
			if diags := resource.ReadContext(t.Context(), d, client); diags.HasError() {
				t.Fatal(diags)
			}
			config := map[string]interface{}{
				"file_id":     "file1",
				"permissions": []interface{}{tt.desired},
			}
			state := d.State()
			diff, err := resource.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), client)
			if err != nil {
				t.Fatal(err)
			}
			updated, diags := resource.Apply(t.Context(), state, diff, client)
			if !diags.HasError() || updated == nil || updated.ID != "file1" {
				t.Fatalf("expected update error with resource in state, got %v, %v", diags, updated)
			}
			messages := fmt.Sprint(diags)
			for _, msg := range tt.wantErrors {
				if !strings.Contains(messages, msg) {
					t.Errorf("expected %q in %v", msg, diags)
				}
			}
			got := expandDrivePermissions(resource.Data(updated).Get("permissions"))
			if len(got) != len(tt.want) {
				t.Fatalf("state permissions = %+v, want %+v", got, tt.want)
			}
			for _, want := range tt.want {
				if !slices.Contains(got, want) {
					t.Errorf("missing %+v in state permissions %+v", want, got)
				}
			}
		})
	}
}
