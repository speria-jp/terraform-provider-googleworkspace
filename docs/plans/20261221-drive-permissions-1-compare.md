---
title: googleworkspace_drive_permissions 1. 直接付与の取り出しと差分の計算
status: Ready for Autonomous Implementation
date: 2026-12-21
---

# googleworkspace_drive_permissions 1. 直接付与の取り出しと差分の計算

親の plan: [20261221-drive-permissions.md](20261221-drive-permissions.md)。親の plan の「方針」に従う。

`permissions.list` の結果から直接付与だけを取り出す処理と、宣言との差分を計算する処理を、API を呼ばない関数として追加する。resource からはまだ使わないので、利用者から見える変化はない（PR 2 で使う）。

## 変更するファイル

- `internal/provider/drive_permissions.go`（新規）
- `internal/provider/drive_permissions_test.go`（新規）

`drive/v3` は pin している `google.golang.org/api` に含まれるため、`go.mod` と `go.sum` は変えない。

## interface

```go
// file_id に直接付与された権限 1 件。宣言と API と state で共通の形。
type drivePermission struct {
	ID           string // permission の ID。API と state から読んだものだけが持つ
	Type         string // user | group | domain | anyone
	EmailAddress string // Type が user か group のときだけ
	Domain       string // Type が domain のときだけ
	Role         string // organizer | fileOrganizer | writer | commenter | reader
}

// 宣言と API の権限を突き合わせるキー。Type と、EmailAddress か Domain。anyone は Type だけ。
func (p drivePermission) key() string

// permissions.list の結果から直接付与だけを返す。
// permissionDetails の inherited == false の要素の role を使い、その要素がなければ（継承だけなら）返さない。
// permissionDetails が空なら直接付与とみなし、top-level の role を使う。
// inherited == false の要素が 2 つ以上あればエラー。
// EmailAddress と Domain は Type に合うものだけを入れる。
func directDrivePermissions(perms []*drive.Permission) ([]drivePermission, error)

// 宣言を確かめる。Type に合わない EmailAddress と Domain、キーの重複をエラーにする。
//   user と group: EmailAddress が必要で、Domain は空
//   domain: Domain が必要で、EmailAddress は空
//   anyone: どちらも空
func validateDrivePermissions(perms []drivePermission) error

type drivePermissionChanges struct {
	Create []drivePermission // desired にだけある
	Update []drivePermission // 両方にあって Role が違う。ID は current の値、Role は desired の値
	Delete []drivePermission // current にだけある
}

// current（API か state の直接付与）を desired（宣言）にするための変更を返す。
func diffDrivePermissions(current, desired []drivePermission) drivePermissionChanges
```

## test

`drive_permissions_test.go` に table-driven の unit test を書く。

- `directDrivePermissions`
  - 継承だけの権限は返さない
  - 継承の `reader` と直接付与の `fileOrganizer` を持つ権限は `fileOrganizer` で返す（親の plan の具体例）
  - `permissionDetails` が空の権限は top-level の role で返す
  - `inherited == false` の要素が 2 つある権限はエラーになる
  - Type に合わない項目は、API が返しても入れない
- `diffDrivePermissions`
  - 追加、role の変更（ID は current の値）、削除、変更なし、それらの混在
  - `domain` と `anyone` の突き合わせ
- `validateDrivePermissions`
  - Type ごとに必要な項目がない、要らない項目がある、キーが重複する

## Verifier

- `go vet ./...`、`make build`、`make test`
- `make lint`。ローカルの `golangci-lint` が Go の version の違いで止まるときは `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.13.2 run ./internal/provider`
- `go.mod` と `go.sum` に差分がないこと

## Stop condition

親の plan の Stop condition に従う。
