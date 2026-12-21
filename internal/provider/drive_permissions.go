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
