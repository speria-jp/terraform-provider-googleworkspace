// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"fmt"

	"google.golang.org/api/drive/v3"
)

// drivePermission represents a direct grant. Only API and state values have an ID.
type drivePermission struct {
	ID           string
	Type         string
	EmailAddress string
	Domain       string
	Role         string
}

// key identifies the grantee independently of the permission ID and role.
func (p drivePermission) key() string {
	switch p.Type {
	case "user", "group":
		return p.Type + ":" + p.EmailAddress
	case "domain":
		return p.Type + ":" + p.Domain
	default:
		return p.Type
	}
}

func directDrivePermissions(perms []*drive.Permission) ([]drivePermission, error) {
	var direct []drivePermission
	for _, perm := range perms {
		// Only use the top-level role when Drive provides no details.
		role := perm.Role
		found := len(perm.PermissionDetails) == 0
		for _, detail := range perm.PermissionDetails {
			if detail.Inherited {
				continue
			}
			if found {
				return nil, fmt.Errorf("drive permission %q has multiple direct grants", perm.Id)
			}
			role = detail.Role
			found = true
		}
		if !found {
			continue
		}

		p := drivePermission{ID: perm.Id, Type: perm.Type, Role: role}
		switch p.Type {
		case "user", "group":
			p.EmailAddress = perm.EmailAddress
		case "domain":
			p.Domain = perm.Domain
		}
		direct = append(direct, p)
	}
	return direct, nil
}

func validateDrivePermissions(perms []drivePermission) error {
	seen := make(map[string]bool, len(perms))
	for _, p := range perms {
		switch p.Type {
		case "user", "group":
			if p.EmailAddress == "" || p.Domain != "" {
				return fmt.Errorf("%s permissions require email_address and must omit domain", p.Type)
			}
		case "domain":
			if p.Domain == "" || p.EmailAddress != "" {
				return fmt.Errorf("domain permissions require domain and must omit email_address")
			}
		case "anyone":
			if p.EmailAddress != "" || p.Domain != "" {
				return fmt.Errorf("anyone permissions must omit email_address and domain")
			}
		}

		key := p.key()
		if seen[key] {
			return fmt.Errorf("duplicate drive permission for %q", key)
		}
		seen[key] = true
	}
	return nil
}

type drivePermissionChanges struct {
	Create []drivePermission
	Update []drivePermission
	Delete []drivePermission
}

func diffDrivePermissions(current, desired []drivePermission) drivePermissionChanges {
	unmatched := make(map[string]drivePermission, len(current))
	for _, p := range current {
		unmatched[p.key()] = p
	}

	var changes drivePermissionChanges
	for _, want := range desired {
		key := want.key()
		have, ok := unmatched[key]
		if !ok {
			changes.Create = append(changes.Create, want)
			continue
		}
		delete(unmatched, key)
		if have.Role != want.Role {
			have.Role = want.Role
			changes.Update = append(changes.Update, have)
		}
	}

	// Keep deletions in input order.
	for _, p := range current {
		if _, ok := unmatched[p.key()]; ok {
			changes.Delete = append(changes.Delete, p)
		}
	}
	return changes
}
