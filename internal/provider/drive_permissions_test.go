// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"slices"
	"testing"

	"google.golang.org/api/drive/v3"
)

func TestDirectDrivePermissions(t *testing.T) {
	tests := []struct {
		name    string
		perms   []*drive.Permission
		want    []drivePermission
		wantErr bool
	}{
		{
			name: "inherited only",
			perms: []*drive.Permission{{
				Id: "u1", Type: "user", EmailAddress: "admin@example.com", Role: "organizer",
				PermissionDetails: []*drive.PermissionPermissionDetails{
					{Inherited: true, Role: "organizer"},
				},
			}},
		},
		{
			name: "direct role takes precedence over inherited and top-level roles",
			perms: []*drive.Permission{{
				Id: "g1", Type: "group", EmailAddress: "employees@example.com", Domain: "example.com", Role: "reader",
				PermissionDetails: []*drive.PermissionPermissionDetails{
					{Inherited: true, Role: "reader"},
					{Inherited: false, Role: "fileOrganizer"},
				},
			}},
			want: []drivePermission{
				{ID: "g1", Type: "group", EmailAddress: "employees@example.com", Role: "fileOrganizer"},
			},
		},
		{
			name: "no details uses top-level role and keeps only fields for the grantee type",
			perms: []*drive.Permission{
				{Id: "u1", Type: "user", EmailAddress: "admin@example.com", Domain: "example.com", Role: "organizer"},
				{Id: "d1", Type: "domain", EmailAddress: "admin@example.com", Domain: "example.com", Role: "commenter"},
				{Id: "a1", Type: "anyone", EmailAddress: "admin@example.com", Domain: "example.com", Role: "reader"},
			},
			want: []drivePermission{
				{ID: "u1", Type: "user", EmailAddress: "admin@example.com", Role: "organizer"},
				{ID: "d1", Type: "domain", Domain: "example.com", Role: "commenter"},
				{ID: "a1", Type: "anyone", Role: "reader"},
			},
		},
		{
			name: "multiple direct grants",
			perms: []*drive.Permission{{
				Id: "g1", Type: "group", EmailAddress: "employees@example.com",
				PermissionDetails: []*drive.PermissionPermissionDetails{
					{Inherited: false, Role: "writer"},
					{Inherited: false, Role: "reader"},
				},
			}},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := directDrivePermissions(tt.perms)
			if (err != nil) != tt.wantErr {
				t.Fatalf("directDrivePermissions() error = %v, wantErr %t", err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("directDrivePermissions() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestValidateDrivePermissions(t *testing.T) {
	const email = "team@example.com"
	const domain = "example.com"
	tests := []struct {
		name    string
		perms   []drivePermission
		wantErr bool
	}{
		{name: "empty declaration"},
		{
			name: "distinct grantees including user and group with the same address",
			perms: []drivePermission{
				{Type: "user", EmailAddress: email, Role: "writer"},
				{Type: "group", EmailAddress: email, Role: "reader"},
				{Type: "domain", Domain: domain, Role: "reader"},
				{Type: "anyone", Role: "reader"},
			},
		},
		{
			name:    "user missing email",
			perms:   []drivePermission{{Type: "user"}},
			wantErr: true,
		},
		{
			name:    "user with domain",
			perms:   []drivePermission{{Type: "user", EmailAddress: email, Domain: domain}},
			wantErr: true,
		},
		{
			name:    "group missing email",
			perms:   []drivePermission{{Type: "group"}},
			wantErr: true,
		},
		{
			name:    "group with domain",
			perms:   []drivePermission{{Type: "group", EmailAddress: email, Domain: domain}},
			wantErr: true,
		},
		{
			name:    "domain missing domain",
			perms:   []drivePermission{{Type: "domain"}},
			wantErr: true,
		},
		{
			name:    "domain with email",
			perms:   []drivePermission{{Type: "domain", Domain: domain, EmailAddress: email}},
			wantErr: true,
		},
		{
			name:    "anyone with email",
			perms:   []drivePermission{{Type: "anyone", EmailAddress: email}},
			wantErr: true,
		},
		{
			name:    "anyone with domain",
			perms:   []drivePermission{{Type: "anyone", Domain: domain}},
			wantErr: true,
		},
		{
			name: "duplicate group with different roles",
			perms: []drivePermission{
				{Type: "group", EmailAddress: email, Role: "reader"},
				{Type: "group", EmailAddress: email, Role: "writer"},
			},
			wantErr: true,
		},
		{
			name: "duplicate domain",
			perms: []drivePermission{
				{Type: "domain", Domain: domain, Role: "reader"},
				{Type: "domain", Domain: domain, Role: "commenter"},
			},
			wantErr: true,
		},
		{
			name: "duplicate anyone",
			perms: []drivePermission{
				{Type: "anyone", Role: "reader"},
				{Type: "anyone", Role: "commenter"},
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDrivePermissions(tt.perms)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateDrivePermissions() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}
