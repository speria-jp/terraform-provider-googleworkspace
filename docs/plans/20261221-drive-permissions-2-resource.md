---
title: googleworkspace_drive_permissions 2. resource と docs
status: AI Critical Review Pending
date: 2026-12-21
---

# googleworkspace_drive_permissions 2. resource と docs

親の plan: [20261221-drive-permissions.md](20261221-drive-permissions.md)。親の plan の「方針」に従い、PR 1 の関数を使う。

Drive API v3 の client と resource `googleworkspace_drive_permissions` を追加し、example と docs と CHANGELOG を更新する。

## 変更するファイル

- `internal/provider/provider_config.go`: `NewDriveService` を足す
- `internal/provider/provider.go`: `ResourcesMap` に登録する
- `internal/provider/resource_drive_permissions.go`（新規）
- `internal/provider/resource_drive_permissions_test.go`（新規）
- `examples/resources/googleworkspace_drive_permissions/resource.tf` と `import.sh`（新規）
- `templates/index.md.tmpl`: 既定の scope に drive が入っていないことを書く
- `docs/resources/drive_permissions.md` と `docs/index.md`（`make generate` の生成物）
- `CHANGELOG.md`: `## 0.10.0 (Unreleased)` の FEATURES に `` * **New Resource:** `googleworkspace_drive_permissions` `` を足す

## interface

### 関数

```go
// 既存の New*Service と同じく、c.client から Drive API v3 の client を作る。
// services.go に getter は足さず、svc.Permissions を直接使う。
func (c *apiClient) NewDriveService() (*drive.Service, diag.Diagnostics)

// file_id の直接付与を permissions.list の全ページから読み、directDrivePermissions に通して返す。
func listDirectDrivePermissions(ctx context.Context, svc *drive.Service, fileID string) ([]drivePermission, error)

// changes を Create、Update、Delete の順に送る。最初のエラーで止める。
func applyDrivePermissionChanges(ctx context.Context, svc *drive.Service, fileID string, changes drivePermissionChanges) error

// Drive API のエラーを diag にする。404 は state から消さず、item がないか、
// なりすますユーザーから見えない（organizer でない）ことと、外で消したなら terraform state rm で外すことを伝える。
// 404 以外はそのまま返す。
func driveAPIError(err error, fileID string) diag.Diagnostics
```

### schema

| 項目 | 型 | 内容 |
|:--|:--|:--|
| `file_id` | string, Required, ForceNew | 共有ドライブの ID か、共有ドライブ内のフォルダかファイルの ID |
| `permissions` | set, Optional | 直接付与する権限。書かなければ直接付与をなくす |
| `permissions.type` | string, Required | `user`、`group`、`domain`、`anyone` |
| `permissions.role` | string, Required | `organizer`、`fileOrganizer`、`writer`、`commenter`、`reader` |
| `permissions.email_address` | string, Optional | type が `user` か `group` のとき |
| `permissions.domain` | string, Optional | type が `domain` のとき |
| `permissions.id` | string, Computed | permission の ID |
| `id` | string, Computed | `file_id` と同じ |

- `type` と `role` の値は schema の検証で plan の時点に止める
- `email_address` と `domain` は大文字を含めば plan の時点に止める。API が返す小文字の値と突き合わせるので、大文字を許すと毎回差分が出て、apply で同じ権限を作って外すことになる
- type と項目の組み合わせとキーの重複は、作成と更新で API を呼ぶ前に `validateDrivePermissions` で止める
- import の ID は `file_id` にする（`terraform import googleworkspace_drive_permissions.partner <file_id>`）

### Drive API の呼び方

すべての呼び出しに `supportsAllDrives = true` を付け、`useDomainAdminAccess` は付けない。

| 操作 | API | 引数 |
|:--|:--|:--|
| 読む | `permissions.list` | `fields = "nextPageToken,permissions(id,type,emailAddress,domain,role,permissionDetails)"`。生成された client の `Pages` で全ページを読む |
| 足す | `permissions.create` | body は `type`、`role`、`emailAddress` か `domain`。`user` と `group` では `sendNotificationEmail = false` |
| role を変える | `permissions.update` | body は `role` だけ |
| 外す | `permissions.delete` | |

### CRUD

| 操作 | 動き |
|:--|:--|
| Read | `listDirectDrivePermissions` の結果を `permissions` に入れる。import のときは ID を `file_id` に入れる |
| Create | `validateDrivePermissions`、`listDirectDrivePermissions`、`diffDrivePermissions` の順に進める。`Update` か `Delete` があれば何も変えずにエラーで止め、違う権限を文言に並べて import を促す。なければ `Create` の権限を作り、全部作れてから ID を `file_id` にして Read する |
| Update | `validateDrivePermissions` のあと、state の旧値と宣言を `diffDrivePermissions` に渡し、`applyDrivePermissionChanges` で送って Read する |
| Delete | state の権限を全部 `permissions.delete` する |

どの操作でも Drive API の 404 は `driveAPIError` を通し、state から消さずにエラーにする。

### Description（英語で書く）

- 必要な scope は `https://www.googleapis.com/auth/drive`。既定の scope に含まれないので `oauth_scopes` と DWD に足す
- 共有ドライブとその中の item だけを扱う。なりすますユーザーが対象の共有ドライブの organizer であること
- 直接付与した権限だけを管理し、継承された権限は比べない。同じ `file_id` に 2 つ書かない
- 作成時に宣言と違う直接付与があれば止まるので、import してから plan で差分を確認する
- destroy は直接付与を全部外す。ルートなら実行したユーザーの organizer も外れる
- 404 は state から消さずに止まる。外で消した item は `terraform state rm` で外す
- 権限を足すときに通知メールは送らない

### example と index

- `resource.tf` は親の plan の具体例と同じ形にする（ID と address は placeholder）
- `import.sh` は `terraform import googleworkspace_drive_permissions.partner 1MnOpQrStUvWxYzAbCdEf`
- `templates/index.md.tmpl` の「Configuring scopes requested by the provider」に、既定の scope には `https://www.googleapis.com/auth/drive` が入っておらず、`googleworkspace_drive_permissions` を使うときは `oauth_scopes` と DWD に足すことを 1 段落で書く

## test

`resource_drive_permissions_test.go` に、`httptest` の偽の Drive API に対して動かす test を書く。本番のコードに test 用の endpoint は足さず、`apiClient.client` の transport で偽の server に向ける。

- Read: `permissions.list` に `supportsAllDrives=true` と `permissionDetails` を含む `fields` が付き、state に直接付与だけが入る
- Create: 宣言にない直接付与があると、権限を変える request を 1 回も送らずにエラーになる
- `applyDrivePermissionChanges`: 追加、role の変更、削除の順に送り、group の追加に `sendNotificationEmail=false` が付く
- 404: Read がエラーを返し、ID が state から消えない

acceptance test は書かない（親の plan の「やらないこと」）。実行する Workspace の組織と、organizer になっている共有ドライブの fixture がないためである。API への送り方は上の test で確かめる。

## Verifier

- `go vet ./...`、`make build`、`make test`
- `make lint`。ローカルで止まるときは PR 1 と同じく pin した version で実行する
- `make generate` のあと、`git diff --stat docs/` が `docs/resources/drive_permissions.md` と `docs/index.md` だけであること
- `go.mod` と `go.sum` に差分がないこと
- `git grep` で、利用側リポジトリの名前と実環境の値（ドメイン、メールアドレス、ID）が入っていないこと

## Stop condition

親の plan の Stop condition に従う。
