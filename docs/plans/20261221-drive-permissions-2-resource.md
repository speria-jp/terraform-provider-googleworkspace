---
title: googleworkspace_drive_permissions 2. resource と docs
status: Ready for Autonomous Implementation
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

// 実行ユーザー（なりすましているユーザー）のメールアドレスを about.get で返す。
func driveCallerEmail(ctx context.Context, svc *drive.Service) (string, error)

// changes を Create、Update、Delete の順に送る。callerEmail と一致する（大文字と小文字は区別しない）
// type = "user" の権限への Update と Delete は、ほかの変更を全部送ったあとに送る。最初のエラーで止める。
func applyDrivePermissionChanges(ctx context.Context, svc *drive.Service, fileID, callerEmail string, changes drivePermissionChanges) error

// changes の Update と Delete の permission ID を current（API から読み直した直接付与）で引き、
// どれかが current にないか、current での key()（type と email_address か domain）が changes の値と違えば、
// 違う permission ID と付与先を並べ、refresh して plan をやり直すよう促すエラーを返す。
// permission ID は付与先に紐づき、グループのメールアドレスは変えられるので、旧 state の ID のまま送ると
// 同じアドレスを引き継いだ別の付与先ではなく、旧い付与先の権限を変えてしまうのを防ぐ。
func checkDrivePermissionTargets(current []drivePermission, changes drivePermissionChanges) error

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

`permissions` の呼び出しには `supportsAllDrives = true` を付け、`useDomainAdminAccess` は付けない。

| 操作 | API | 引数 |
|:--|:--|:--|
| 読む | `permissions.list` | `fields = "nextPageToken,permissions(id,type,emailAddress,domain,role,permissionDetails)"`。生成された client の `Pages` で全ページを読む |
| 足す | `permissions.create` | body は `type`、`role`、`emailAddress` か `domain`。`user` と `group` では `sendNotificationEmail = false` |
| role を変える | `permissions.update` | body は `role` だけ |
| 外す | `permissions.delete` | |
| 実行ユーザーを調べる | `about.get` | `fields = "user(emailAddress)"`。更新と削除で 1 回呼ぶ |

Update では、変更を送る前の `permissions.list` を 1 回足す（上の CRUD の Update を参照）。

### CRUD

| 操作 | 動き |
|:--|:--|
| Read | `listDirectDrivePermissions` の結果を `permissions` に入れる。import のときは ID を `file_id` に入れる |
| Create | `validateDrivePermissions`、`listDirectDrivePermissions`、`diffDrivePermissions` の順に進める。`Update` か `Delete` があれば何も変えずにエラーで止め、違う権限を文言に並べて import を促す。なければ `Create` の権限を作り、`listDirectDrivePermissions` で読み直して `permissions` に入れてから、最後に ID を `file_id` にする。ID を入れたあとは API を呼ばない。途中で失敗したら ID を入れずにエラーを返す |
| Update | 最初に `d.Partial(true)` にする。SDK は Update がエラーを返すと宣言値を state に保存するので、これがないと送っていない変更が state に入り、refresh しない次の plan で差分が出なくなる。`validateDrivePermissions` のあと、state の旧値と宣言を `diffDrivePermissions` に渡す。変更を送る直前に `listDirectDrivePermissions` で直接付与を読み直し、`checkDrivePermissionTargets` で `Update` と `Delete` の permission ID と付与先の対応が旧 state から変わっていないことを確かめる。変わっていれば権限を変える request を 1 回も送らずにエラーで止め、refresh して plan をやり直すよう促す。変わっていなければ `driveCallerEmail` の結果と一緒に `applyDrivePermissionChanges` で送る。`applyDrivePermissionChanges` は成功しても失敗しても、続けて Read で直接付与を読み直す（一部の変更だけ送れた場合に、実際の権限を state に残すため）。読み直して `permissions` に入れるのに成功したら `d.Partial(false)` に戻し、`applyDrivePermissionChanges` が失敗していればそのエラーを返す。SDK は `Partial(true)` のままだと `d.Set` した値も捨てて旧 state 全体を保存するので、`Partial(false)` に戻すのは読み直しが成功したときに限る。読み直しに失敗したら `Partial(true)` のまま、変更の一部が送られたかもしれないので refresh してから（`-refresh=false` を付けずに）plan か destroy をやり直すよう伝えるエラーを、`applyDrivePermissionChanges` のエラーと一緒に返す。権限を変える request を送る前に失敗したときは `Partial(true)` のままエラーを返す。ただし、この手順で守れるのは追加か role の変更を含む更新だけで、削除だけの更新は守れない。削除だけの更新には対処しない（下の「Update のエラー時に Terraform へ返る state」と Default Decisions） |
| Delete | state の権限を全部 `Delete` に入れて `applyDrivePermissionChanges` で外す。実行ユーザー自身の権限は最後になる |

どの操作でも Drive API の 404 は `driveAPIError` を通し、state から消さずにエラーにする。

#### Update のエラー時に Terraform へ返る state

SDK v2.40.1 の `ApplyResourceChange` は、`Resource.Apply` が返した state を、エラーのときも plan の値と突き合わせる（`normalizeNullValues`）。set の plan 値がすべて確定していれば、Update が返した値を捨てて plan の値を state にする。

- 追加か role の変更を含む更新: 新しい要素の `permissions.id` が plan で未確定なので、set の plan 値は確定していない。Update が返した値（読み直した権限か、`Partial(true)` の旧値）が Terraform に返る
- 削除だけの更新（全部外すときを含む）: set の plan 値がすべて確定しているので、Update で何をしても宣言値が state に入る。変更を送る前の `permissions.list` が失敗するか、`permissions.delete` が途中で失敗すると、実際には残っている共有が state から消える。refresh する通常の plan では戻す差分が出るが、`-refresh=false` の plan や destroy では外されずに残る

削除だけの更新には対処しない（Default Decisions）。

### Description（英語で書く）

- 必要な scope は `https://www.googleapis.com/auth/drive`。既定の scope に含まれないので `oauth_scopes` と DWD に足す
- 共有ドライブとその中の item だけを扱う。なりすますユーザーが対象の共有ドライブの organizer で、ルートの resource に `type = "user"` で書かれていること
- 同じ共有ドライブのフォルダの resource には、ルートの resource への `depends_on` を書く。destroy でルートが先に外れると、フォルダの共有を外せずに残る
- 直接付与した権限だけを管理し、継承された権限は比べない。同じ `file_id` に 2 つ書かない
- 作成時に宣言と違う直接付与があれば止まるので、import してから plan で差分を確認する
- destroy は直接付与を全部外す。ルートなら実行したユーザーの organizer も外れる
- ルートでメンバーを外すか role を下げると、その人に配下の item で直接付与した権限も外れることがある。配下の resource で宣言している直接付与なら、次の plan に戻す差分が出る
- 404 は state から消さずに止まる。外で消した item は `terraform state rm` で外す
- 権限を足すときに通知メールは送らない
- apply が失敗したら、`-refresh=false` を付けずに plan し直す。権限を外すだけの更新が失敗すると、残った共有が state では外れたことになるため

### example と index

- `resource.tf` は親の plan の具体例と同じ形にする（`depends_on` を含む。ID と address は placeholder）
- `import.sh` は `terraform import googleworkspace_drive_permissions.partner 1MnOpQrStUvWxYzAbCdEf`
- `templates/index.md.tmpl` の「Configuring scopes requested by the provider」に、既定の scope には `https://www.googleapis.com/auth/drive` が入っておらず、`googleworkspace_drive_permissions` を使うときは `oauth_scopes` と DWD に足すことを 1 段落で書く

## test

`resource_drive_permissions_test.go` に、`httptest` の偽の Drive API に対して動かす test を書く。本番のコードに test 用の endpoint は足さず、`apiClient.client` の transport で偽の server に向ける。

- Read: `permissions.list` に `supportsAllDrives=true` と `permissionDetails` を含む `fields` が付き、state に直接付与だけが入る
- Create: 宣言にない直接付与があると、権限を変える request を 1 回も送らずにエラーになる
- Create: 最後の `permissions.list` が失敗すると ID が空のままエラーになる。続けて作成をやり直すと、既存と作った直接付与を取り込み、`permissions.delete` を 1 回も送らない
- `applyDrivePermissionChanges`: 追加、role の変更、削除の順に送り、実行ユーザー自身の権限の変更と削除はその後に送る。group の追加に `sendNotificationEmail=false` が付く
- Update: state で `group:a@example.com`（reader）の permission ID が、読み直すと `group:b@example.com` を指している（アドレスを別のグループに引き継いだ）とき、宣言で `a@example.com` を writer に変えると、`permissions.update`、`create`、`delete` を 1 回も送らずにエラーになり、文言に permission ID と読み直した付与先が入る。state の permission ID が読み直した直接付与にないときも同じく止まる
- Update: 共有先を `group:a@example.com` から `group:b@example.com` に変え、b の `permissions.create` が成功して a の `permissions.delete` が失敗したとき、エラーになり、読み直した実際の直接付与（a と b の両方。b の permission ID を含む）が state の `permissions` に入る。同じ場面で読み直しの `permissions.list` も失敗したときは、state が旧値のままで、エラーの文言に refresh してからやり直すことが入る
- Update: role を変える更新で、送る前の `permissions.list` が 404 を返すとエラーになり、state の `permissions` が旧値のまま
- Update のエラー時の state は `Resource.Apply` の戻り値で確かめる。追加か role の変更を含む更新では、それが Terraform に返る。外すだけの更新が失敗したときの state は確かめない（Default Decisions）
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

## Default Decisions

2026-12-21 に人が決めたこと。

- 外すだけの更新が失敗したとき、残った共有が state では外れたことになる件には対処しない。SDK の仕様で provider の中では直せず、既存の `googleworkspace_group_members` も同じ動きをするため。Description に「apply が失敗したら `-refresh=false` を付けずに plan し直す」と書く。`ApplyResourceChange` の応答を確かめる test は書かず、`go.mod` も変えない

選択しなかった案

- 外すだけの plan では `permissions` を `(known after apply)` にする案: どの共有を外すかが plan に表示されなくなる
- `permissions` を list に変えるなど、schema を作り直す案: 設計をやり直すことになり、resource の実装が重くなる

## Human Decisions Required

なし。
