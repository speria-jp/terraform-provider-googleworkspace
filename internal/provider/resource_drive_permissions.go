// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/api/drive/v3"
)

func listDirectDrivePermissions(ctx context.Context, svc *drive.Service, fileID string) ([]drivePermission, error) {
	var permissions []*drive.Permission
	call := svc.Permissions.List(fileID).SupportsAllDrives(true).
		Fields("nextPageToken,permissions(id,type,emailAddress,domain,role,permissionDetails)")
	err := call.Pages(ctx, func(page *drive.PermissionList) error {
		permissions = append(permissions, page.Permissions...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return directDrivePermissions(permissions)
}

func driveCallerEmail(ctx context.Context, svc *drive.Service) (string, error) {
	about, err := svc.About.Get().Fields("user(emailAddress)").Context(ctx).Do()
	if err != nil {
		return "", err
	}
	if about.User == nil || about.User.EmailAddress == "" {
		return "", fmt.Errorf("Drive did not return the caller's email address")
	}
	return about.User.EmailAddress, nil
}

func applyDrivePermissionChanges(ctx context.Context, svc *drive.Service, fileID, callerEmail string, changes drivePermissionChanges) error {
	for _, p := range changes.Create {
		call := svc.Permissions.Create(fileID, &drive.Permission{
			Type: p.Type, Role: p.Role, EmailAddress: p.EmailAddress, Domain: p.Domain,
		}).SupportsAllDrives(true)
		if p.Type == "user" || p.Type == "group" {
			call.SendNotificationEmail(false)
		}
		if _, err := call.Context(ctx).Do(); err != nil {
			return err
		}
	}

	// Changing the caller's own grant can revoke access needed for the remaining requests.
	isCaller := func(p drivePermission) bool {
		return p.Type == "user" && strings.EqualFold(p.EmailAddress, callerEmail)
	}
	for _, caller := range []bool{false, true} {
		for _, p := range changes.Update {
			if isCaller(p) != caller {
				continue
			}
			call := svc.Permissions.Update(fileID, p.ID, &drive.Permission{Role: p.Role})
			if _, err := call.SupportsAllDrives(true).Context(ctx).Do(); err != nil {
				return err
			}
		}
		for _, p := range changes.Delete {
			if isCaller(p) != caller {
				continue
			}
			if err := svc.Permissions.Delete(fileID, p.ID).SupportsAllDrives(true).Context(ctx).Do(); err != nil {
				return err
			}
		}
	}
	return nil
}
