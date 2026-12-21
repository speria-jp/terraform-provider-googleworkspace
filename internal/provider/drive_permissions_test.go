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
