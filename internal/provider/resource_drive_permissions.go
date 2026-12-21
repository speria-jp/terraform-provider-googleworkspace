// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

func resourceDrivePermissions() *schema.Resource {
	lowercase := validation.ToDiagFunc(validation.StringDoesNotMatch(regexp.MustCompile(`\p{Lu}`), "must be lowercase"))

	return &schema.Resource{
		Description: "Manages all direct permissions on a shared drive or a file or folder in a shared drive. " +
			"Inherited permissions are ignored. Use only one resource per `file_id`.\n\n" +
			"Add `https://www.googleapis.com/auth/drive` to both `oauth_scopes` and the service account's domain-wide delegation (DWD) scopes. " +
			"The default scopes do not include it.\n\n" +
			"The impersonated user must be an organizer of the shared drive. Include this user in the drive root resource " +
			"with `type = \"user\"` and `role = \"organizer\"`.\n\n" +
			"For each folder, set `depends_on` to the drive root resource so Terraform removes folder permissions first during destroy. " +
			"Otherwise, the caller can lose access before Terraform removes those permissions.\n\n" +
			"If creation would remove an existing direct permission or change its role, Terraform stops before making changes. " +
			"Run `terraform import` and review the changes with `terraform plan`. New grants do not send notification emails.\n\n" +
			"If an apply fails, run `terraform plan` again without `-refresh=false`. " +
			"When an update only removes permissions and fails, Terraform state can show permissions as removed even though they still grant access.\n\n" +
			"**Destroy removes all direct permissions**, including the caller's organizer role on the drive root. " +
			"Removing a drive member or reducing their role can also remove their direct permissions on files and folders in the drive. " +
			"The next plan proposes restoring any such permissions declared on those items.\n\n" +
			"A Drive API 404 stops the operation and keeps the resource in state because the item may be inaccessible. " +
			"If you deleted the item outside Terraform, remove the resource with `terraform state rm`.",

		CreateContext: resourceDrivePermissionsCreate,
		ReadContext:   resourceDrivePermissionsRead,
		UpdateContext: resourceDrivePermissionsUpdate,
		DeleteContext: resourceDrivePermissionsDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: map[string]*schema.Schema{
			"file_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of a shared drive or a file or folder in a shared drive.",
			},
			"permissions": {
				Type:        schema.TypeSet,
				Optional:    true,
				Description: "Direct permissions to grant. Omit all blocks to remove all direct permissions.",
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"type": {
						Type:             schema.TypeString,
						Required:         true,
						Description:      "Grantee type. One of `user`, `group`, `domain`, or `anyone`.",
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{"user", "group", "domain", "anyone"}, false)),
					},
					"role": {
						Type:             schema.TypeString,
						Required:         true,
						Description:      "Role to grant. One of `organizer`, `fileOrganizer`, `writer`, `commenter`, or `reader`.",
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{"organizer", "fileOrganizer", "writer", "commenter", "reader"}, false)),
					},
					"email_address": {
						Type:             schema.TypeString,
						Optional:         true,
						Description:      "Lowercase email address. Required only for `user` and `group`.",
						ValidateDiagFunc: lowercase,
					},
					"domain": {
						Type:             schema.TypeString,
						Optional:         true,
						Description:      "Lowercase domain name. Required only for `domain`.",
						ValidateDiagFunc: lowercase,
					},
					"id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Drive permission ID.",
					},
				}},
			},
			"id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The resource ID, equal to `file_id`.",
			},
		},
	}
}

func expandDrivePermissions(value interface{}) []drivePermission {
	items := value.(*schema.Set).List()
	permissions := make([]drivePermission, 0, len(items))
	for _, item := range items {
		p := item.(map[string]interface{})
		permissions = append(permissions, drivePermission{
			ID:           p["id"].(string),
			Type:         p["type"].(string),
			Role:         p["role"].(string),
			EmailAddress: p["email_address"].(string),
			Domain:       p["domain"].(string),
		})
	}
	return permissions
}

func resourceDrivePermissionsCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	desired := expandDrivePermissions(d.Get("permissions"))
	if err := validateDrivePermissions(desired); err != nil {
		return diag.FromErr(err)
	}
	fileID := d.Get("file_id").(string)
	svc, diags := meta.(*apiClient).NewDriveService()
	if diags.HasError() {
		return diags
	}
	current, err := listDirectDrivePermissions(ctx, svc, fileID)
	if err != nil {
		return driveAPIError(err, fileID)
	}

	changes := diffDrivePermissions(current, desired)
	var conflicts []string
	for _, p := range changes.Update {
		conflicts = append(conflicts, fmt.Sprintf("change %s to %s", p.key(), p.Role))
	}
	for _, p := range changes.Delete {
		conflicts = append(conflicts, fmt.Sprintf("remove %s (%s)", p.key(), p.Role))
	}
	if len(conflicts) > 0 {
		return diag.Errorf("creating permissions for %q would modify existing grants: %s. Run terraform import first and review terraform plan", fileID, strings.Join(conflicts, ", "))
	}
	if err := applyDrivePermissionChanges(ctx, svc, fileID, "", changes); err != nil {
		return driveAPIError(err, fileID)
	}
	if diags := readDrivePermissions(ctx, d, svc, fileID); diags.HasError() {
		return diags
	}
	// A failed create must retry without destroying grants that already existed.
	d.SetId(fileID)
	return nil
}

func resourceDrivePermissionsRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	svc, diags := meta.(*apiClient).NewDriveService()
	if diags.HasError() {
		return diags
	}
	if err := d.Set("file_id", d.Id()); err != nil {
		return diag.FromErr(err)
	}
	return readDrivePermissions(ctx, d, svc, d.Id())
}

func readDrivePermissions(ctx context.Context, d *schema.ResourceData, svc *drive.Service, fileID string) diag.Diagnostics {
	permissions, err := listDirectDrivePermissions(ctx, svc, fileID)
	if err != nil {
		return driveAPIError(err, fileID)
	}
	items := make([]map[string]interface{}, 0, len(permissions))
	for _, p := range permissions {
		items = append(items, map[string]interface{}{
			"id": p.ID, "type": p.Type, "role": p.Role, "email_address": p.EmailAddress, "domain": p.Domain,
		})
	}
	if err := d.Set("permissions", items); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceDrivePermissionsUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	// Preserve the previous state in Resource.Apply until we can read the grants.
	// The SDK can still substitute the planned set for removal-only updates.
	d.Partial(true)
	old, next := d.GetChange("permissions")
	desired := expandDrivePermissions(next)
	if err := validateDrivePermissions(desired); err != nil {
		return diag.FromErr(err)
	}
	changes := diffDrivePermissions(expandDrivePermissions(old), desired)

	svc, diags := meta.(*apiClient).NewDriveService()
	if diags.HasError() {
		return diags
	}
	current, err := listDirectDrivePermissions(ctx, svc, d.Id())
	if err != nil {
		return driveAPIError(err, d.Id())
	}
	if err := checkDrivePermissionTargets(current, changes); err != nil {
		return diag.FromErr(err)
	}
	email, err := driveCallerEmail(ctx, svc)
	if err != nil {
		return driveAPIError(err, d.Id())
	}
	if err := applyDrivePermissionChanges(ctx, svc, d.Id(), email, changes); err != nil {
		diags = append(diags, driveAPIError(err, d.Id())...)
	}

	// Some requests may have succeeded before a later one failed.
	if readDiags := readDrivePermissions(ctx, d, svc, d.Id()); readDiags.HasError() {
		diags = append(diags, readDiags...)
		return append(diags, diag.Diagnostic{
			Severity: diag.Error,
			Summary:  "Could not verify Drive permissions after the update",
			Detail:   "Some permission changes may have succeeded. Run terraform plan or terraform destroy again with refresh enabled (omit -refresh=false).",
		})
	}
	d.Partial(false)
	return diags
}

func resourceDrivePermissionsDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	svc, diags := meta.(*apiClient).NewDriveService()
	if diags.HasError() {
		return diags
	}
	email, err := driveCallerEmail(ctx, svc)
	if err != nil {
		return driveAPIError(err, d.Id())
	}
	old, _ := d.GetChange("permissions")
	changes := drivePermissionChanges{Delete: expandDrivePermissions(old)}
	if err := applyDrivePermissionChanges(ctx, svc, d.Id(), email, changes); err != nil {
		return driveAPIError(err, d.Id())
	}
	return nil
}

func checkDrivePermissionTargets(current []drivePermission, changes drivePermissionChanges) error {
	targets := make(map[string]string, len(current))
	for _, p := range current {
		targets[p.ID] = p.key()
	}
	var conflicts []string
	for _, p := range slices.Concat(changes.Update, changes.Delete) {
		key, ok := targets[p.ID]
		if !ok {
			conflicts = append(conflicts, fmt.Sprintf("%s (%s) is missing", p.ID, p.key()))
		} else if key != p.key() {
			conflicts = append(conflicts, fmt.Sprintf("%s changed from %s to %s", p.ID, p.key(), key))
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("permission targets have changed: %s. Refresh state and run terraform plan again", strings.Join(conflicts, ", "))
	}
	return nil
}

func driveAPIError(err error, fileID string) diag.Diagnostics {
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound {
		return diag.Errorf("Drive API returned 404 for %q. The item may have been deleted or may be invisible to the impersonated user. Check that the user is a shared drive organizer. If the item was deleted outside Terraform, use terraform state rm to remove it from state", fileID)
	}
	return diag.FromErr(err)
}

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
		return "", fmt.Errorf("missing caller email address in Drive about.get response")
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
