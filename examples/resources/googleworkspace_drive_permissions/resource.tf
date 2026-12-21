# SPDX-License-Identifier: MPL-2.0

locals {
  shared_drive_id = "0AbCdEfGhIjKlUk9PVA"
  drive_folder_ids = {
    employee = "1GhIjKlMnOpQrStUvWxYz"
    partner  = "1MnOpQrStUvWxYzAbCdEf"
  }
}

resource "googleworkspace_drive_permissions" "root" {
  file_id = local.shared_drive_id

  permissions {
    type          = "user"
    email_address = "admin@example.com"
    role          = "organizer"
  }
  permissions {
    type          = "group"
    email_address = "employees@example.com"
    role          = "reader"
  }
}

resource "googleworkspace_drive_permissions" "partner" {
  file_id = local.drive_folder_ids.partner

  # Remove folder permissions before the caller loses organizer access to the drive.
  depends_on = [googleworkspace_drive_permissions.root]

  permissions {
    type          = "group"
    email_address = "employees@example.com"
    role          = "fileOrganizer"
  }
  permissions {
    type          = "group"
    email_address = "partners@example.com"
    role          = "fileOrganizer"
  }
}
