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

func TestDiffDrivePermissions(t *testing.T) {
	admin := drivePermission{ID: "u1", Type: "user", EmailAddress: "admin@example.com", Role: "organizer"}
	employees := drivePermission{ID: "g1", Type: "group", EmailAddress: "employees@example.com", Role: "reader"}
	partners := drivePermission{Type: "group", EmailAddress: "partners@example.com", Role: "writer"}
	promoted := drivePermission{Type: "group", EmailAddress: "employees@example.com", Role: "fileOrganizer"}
	updated := drivePermission{ID: "g1", Type: "group", EmailAddress: "employees@example.com", Role: "fileOrganizer"}
	anyone := drivePermission{ID: "a1", Type: "anyone", Role: "reader"}

	tests := []struct {
		name    string
		current []drivePermission
		desired []drivePermission
		want    drivePermissionChanges
	}{
		{
			name:    "add grant",
			desired: []drivePermission{partners},
			want:    drivePermissionChanges{Create: []drivePermission{partners}},
		},
		{
			name:    "change role using current ID",
			current: []drivePermission{employees},
			desired: []drivePermission{promoted},
			want:    drivePermissionChanges{Update: []drivePermission{updated}},
		},
		{
			name:    "remove all grants",
			current: []drivePermission{admin, employees},
			want:    drivePermissionChanges{Delete: []drivePermission{admin, employees}},
		},
		{
			name:    "unchanged grants in different order",
			current: []drivePermission{admin, employees},
			desired: []drivePermission{
				{Type: "group", EmailAddress: "employees@example.com", Role: "reader"},
				{Type: "user", EmailAddress: "admin@example.com", Role: "organizer"},
			},
		},
		{
			name:    "add, update, remove and keep grants",
			current: []drivePermission{admin, employees, anyone},
			desired: []drivePermission{
				partners, promoted,
				{Type: "user", EmailAddress: "admin@example.com", Role: "organizer"},
			},
			want: drivePermissionChanges{
				Create: []drivePermission{partners},
				Update: []drivePermission{updated},
				Delete: []drivePermission{anyone},
			},
		},
		{
			name: "match domains by name and anyone by type",
			current: []drivePermission{
				{ID: "d1", Type: "domain", Domain: "example.com", Role: "reader"},
				anyone,
			},
			desired: []drivePermission{
				{Type: "anyone", Role: "commenter"},
				{Type: "domain", Domain: "partner.example.com", Role: "reader"},
				{Type: "domain", Domain: "example.com", Role: "writer"},
			},
			want: drivePermissionChanges{
				Create: []drivePermission{{Type: "domain", Domain: "partner.example.com", Role: "reader"}},
				Update: []drivePermission{
					{ID: "a1", Type: "anyone", Role: "commenter"},
					{ID: "d1", Type: "domain", Domain: "example.com", Role: "writer"},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := diffDrivePermissions(tt.current, tt.desired)
			if !slices.Equal(got.Create, tt.want.Create) ||
				!slices.Equal(got.Update, tt.want.Update) ||
				!slices.Equal(got.Delete, tt.want.Delete) {
				t.Errorf("diffDrivePermissions() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
