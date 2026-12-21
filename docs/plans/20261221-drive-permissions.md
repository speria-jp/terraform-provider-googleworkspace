---
title: 共有ドライブとフォルダの権限を管理する googleworkspace_drive_permissions を追加する
status: Ready for Autonomous Implementation
date: 2026-12-21
---

# 共有ドライブとフォルダの権限を管理する googleworkspace_drive_permissions を追加する

利用側リポジトリから共有ドライブのメンバーと配下のフォルダの共有を Terraform で宣言的に管理できるようにし、画面で足された共有を plan で見つけて外せるようにする。この provider の既存の認証（ADC から service account を借りて DWD する経路など）に Drive API v3 の client を載せ、直接付与した権限を宣言と完全一致させる resource `googleworkspace_drive_permissions` を 1 つ追加する。

- 変えるのはこの repo の provider（`internal/provider`）と example と docs と CHANGELOG だけで、既存の schema は変えない。利用側リポジトリは別の plan で変える
- この plan は親の plan で、PR は 2 本に分ける（「PR と子の plan」）
- このまま実装に渡せる。人の作業は 2 本の merge 後の 0.10.0 の release と、利用側の対応だけである（「人の作業」）

## As-Is と To-Be

| 項目 | As-Is | To-Be |
|:--|:--|:--|
| 共有ドライブのメンバー | 画面で管理していて Terraform から見えない | `file_id` に共有ドライブの ID を渡し、メンバーと role を宣言する |
| フォルダの共有 | 画面で付ける | `file_id` にフォルダの ID を渡し、直接付与する共有を宣言する |
| 画面で足された共有 | 気づけない | 次の plan に差分が出て、apply で外れる |
| 継承された権限 | — | 比べない。共有ドライブのメンバーや親フォルダから来る権限は state に入れない |
| Drive API の client | ない | 既存の認証の HTTP client から Drive API v3 の client を作る |

## やらないこと

- 共有ドライブとフォルダの作成、名前の変更、移動、削除。画面で行い、Terraform には ID を書く。provider は Drive のファイル、フォルダ、共有ドライブを消す API を呼ばない
- 共有ドライブの制限設定（メンバー以外のアクセス、フォルダを共有できる role など）。画面で設定する
- `file_id` に書いた item の中のファイルやサブフォルダに個別に付いた共有を見つけること。この resource が見るのは `file_id` の item に直接付いた権限だけである
- 作成時に、宣言にない既存の直接付与を外すこと。止めて import を促し、import したあとの plan で外す
- 継承された権限を外すことと、下位の item で狭めること。Drive の権限は下位で広げることしかできない
- 1 件ずつ足す個別型の resource と、権限を読む data source
- 共有ドライブとフォルダを名前から引く data source。ID は画面の URL から調べて書く
- 管理者バイパス（`useDomainAdminAccess`）。なりすますユーザーが organizer でない共有ドライブは扱えず、その resource がエラーで止まるので、同じ構成（root module）のほかの resource の plan も通らない
- アクセス制限付きフォルダ（継承の無効化）、権限の有効期限、検索での表示（`allowFileDiscovery`）
- My Drive の item
- 共有したときの通知メール
- 既定の scope（`DefaultClientScopes`）に drive を足すこと
- acceptance test と sweeper
- 利用側リポジトリの変更、tag、release
- 実行ユーザーが group 経由でだけ organizer になっている構成での削除の順番。前提で実行ユーザーを `user` としてルートに直接宣言させるため、扱わない

## 具体例

利用側では共有ドライブとフォルダの ID を書き、ルート（共有ドライブそのもの）とフォルダの権限を宣言する。

```hcl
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

  # destroy でフォルダの共有をルートより先に外すため。ルートを先に外すと実行ユーザーが
  # organizer でなくなり、フォルダの共有を外せずに残る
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
```

このとき partner フォルダの `permissions.list` は次を返す。

```json
{
  "permissions": [
    {
      "id": "01234567890123456789",
      "type": "user",
      "emailAddress": "admin@example.com",
      "role": "organizer",
      "permissionDetails": [
        {"permissionType": "member", "role": "organizer", "inherited": true, "inheritedFrom": "0AbCdEfGhIjKlUk9PVA"}
      ]
    },
    {
      "id": "11111111111111111111",
      "type": "group",
      "emailAddress": "employees@example.com",
      "role": "fileOrganizer",
      "permissionDetails": [
        {"permissionType": "member", "role": "reader", "inherited": true, "inheritedFrom": "0AbCdEfGhIjKlUk9PVA"},
        {"permissionType": "file", "role": "fileOrganizer", "inherited": false}
      ]
    },
    {
      "id": "22222222222222222222",
      "type": "group",
      "emailAddress": "partners@example.com",
      "role": "fileOrganizer",
      "permissionDetails": [
        {"permissionType": "file", "role": "fileOrganizer", "inherited": false}
      ]
    }
  ]
}
```

state の `permissions` には直接付与の 2 件だけが入る。`admin@example.com` は継承だけなので入らない。`employees@example.com` は継承の `reader` ではなく直接付与の `fileOrganizer` で入る。

```json
[
  {"id": "11111111111111111111", "type": "group", "email_address": "employees@example.com", "domain": "", "role": "fileOrganizer"},
  {"id": "22222222222222222222", "type": "group", "email_address": "partners@example.com", "domain": "", "role": "fileOrganizer"}
]
```

画面で partner フォルダに `someone@example.com` を `writer` で足すと、次の plan にその 1 件を外す差分が出る。

## 方針

### 前提

なりすますユーザー（`impersonated_user_email`）が対象の共有ドライブの organizer であることを前提にする。

- 共有ドライブのメンバーを変えられるのは organizer だけである
- 制限で「フォルダを共有できるのは organizer だけ」にした共有ドライブでは、フォルダの共有を変えられるのも organizer だけである
- 管理者バイパス（`useDomainAdminAccess`）は `file_id` が共有ドライブの ID のときにしか効かず、フォルダには使えない

前提を満たさないと API が 403 か 404 を返し、resource はエラーで止まる。利用側では plan と apply をするユーザーを対象の共有ドライブの organizer にし、ルートの宣言にも `type = "user"` で含める。

同じ共有ドライブのフォルダの resource には、ルートの resource への `depends_on` を書く。Terraform は依存のない resource を並列に destroy するため、ルートが先に外れると実行ユーザーが organizer でなくなり、フォルダの共有を外せずに残る。`depends_on` があればフォルダの destroy がルートより先に終わる（作成ではルートが先になる）。具体例と example と docs（`Description`）にこれを書く。

### 認証と scope

既存の `apiClient` の HTTP client（retry と log の transport を含む）から Drive API v3 の client を作り、認証経路は変えない。pin している `google.golang.org/api` v0.295.0 に `drive/v3` が含まれるため、依存は増えない。

必要な scope は `https://www.googleapis.com/auth/drive` である。`drive.file` は app が作ったか開いたファイルにしか効かず、既存のフォルダを扱えない。この scope は `DefaultClientScopes` に足さない。DWD の token は許可していない scope を 1 つでも求めると発行されないため、足すと既定の scope に頼る既存の利用者の認証が全部失敗する。利用者が `oauth_scopes` と DWD の両方に足す。

### 権限の比べ方

- `permissions.list` の各権限のうち、`permissionDetails` に `inherited == false` の要素があるものを直接付与とし、その要素の role を使う。継承と直接付与が重なった権限で top-level の `role` が何を表すかは Google のドキュメントに定めがないため、使わない
- `permissionDetails` が空の権限は直接付与とみなし、top-level の `role` を使う。共有ドライブそのもの（ルート）の権限には継承元がない
- `inherited == false` の要素が 2 つ以上ある権限はエラーにする（想定外）
- 宣言と API の権限は、`type` と、`email_address`（`user` と `group`）か `domain`（`domain`）で突き合わせる。`anyone` は `type` だけで突き合わせる
- 継承だけの権限は state に入れず、宣言とも比べない

### 作成、更新、削除

- 作成: 今の直接付与を読み、宣言にない権限か role の違う権限があれば、何も変えずにエラーで止めて `terraform import` を促す。宣言と同じ権限はそのまま取り込み、足りない権限だけを作る。plan に出ない削除と role の変更を起こさないためである
- 作成で ID を設定するのは最後にする。足りない権限を全部作り、直接付与を読み直して `permissions` を state に書けてから ID を `file_id` にし、そのあと失敗し得る API 呼び出しをしない。作成の途中か最後の読み直しで失敗したときは ID を設定せずにエラーを返す。ID がなければ Terraform は resource を state に残さず tainted にもしないので、次の apply は destroy を挟まずに作成をやり直し、作った分と既存の直接付与を取り込む。ID を先に設定すると、読み直しの一時的な失敗で resource が tainted になり、次の apply の destroy が取り込んだ既存の直接付与まで外し、ルートでは作り直しに要る organizer も失う
- 更新: plan の前に読み直した state と宣言の差分を、追加、role の変更、削除の順に送る。入れ替えのときに権限が途切れないよう、外す変更を最後にする。実行ユーザー自身の権限（`about.get` の `user.emailAddress` と一致する `type = "user"` の権限）への role の変更と削除は、ほかの変更を全部送ったあとに送る。先に送ると以後の変更が 403 で止まる
- 削除（destroy）: state にある直接付与を全部外す。実行ユーザー自身の権限は最後に外す（更新と同じ理由）。ルートなら実行したユーザーの organizer も外れ、以後その共有ドライブを扱えなくなる。戻すには管理コンソールでメンバーに戻す
- ルートでメンバーを外すか role を下げると、その人に配下のフォルダやファイルで直接付与した権限も外れることがある。[共有ドライブの説明](https://developers.google.com/workspace/drive/api/guides/about-shareddrives)にはそう書かれているが、[共有の説明](https://developers.google.com/workspace/drive/api/guides/manage-sharing)には親から外しても子の直接付与は残ると書かれており、どちらになるかは実環境で試すまでわからない。ルートの更新と destroy の両方で起き得て、plan にはルートの 1 件の変更しか出ない。provider はルートの変更をそのまま送り、この副作用を docs（`Description`）に書く（Default Decisions）。外れた直接付与は、配下の resource で宣言していれば次の plan に戻す差分が出るが、宣言していなければ戻らない
- PR 2 の test に次を足す
  - 作成で、最後の `permissions.list` が失敗すると ID が空のままエラーになる。続けて作成をやり直すと、既存と作った直接付与を取り込み、`permissions.delete` を 1 回も送らない
  - 更新と destroy で、実行ユーザー自身の権限の変更と削除がほかの変更より後に送られる
- 権限を作るときは通知メールを送らない（`user` と `group` で `sendNotificationEmail = false`。ほかの type では API がこの指定を受け付けない）
- 404: Drive API は消えた item にも見えない item にも 404 を返す。そこで 404 を「消えた」とみなして state から消すことはせず、エラーで止める。既存の resource は 404 なら state から消して作り直すが、Drive で同じことをすると organizer でないユーザーの plan に権限を作る差分が出る。外で消した item は `terraform state rm` で外す

## PR と子の plan

| PR | 子の plan | 依存 | 中身 |
|:--|:--|:--|:--|
| 1 | [20261221-drive-permissions-1-compare.md](20261221-drive-permissions-1-compare.md) | | 直接付与の取り出しと差分の計算と unit test。利用者から見える変化はない |
| 2 | [20261221-drive-permissions-2-resource.md](20261221-drive-permissions-2-resource.md) | 1 | Drive API の client、resource、example、docs、CHANGELOG |

合わせると差分が 500 行を超えるため 2 本に分ける。比べ方（PR 1）と resource の振る舞い（PR 2）は別々にレビューできる。

```mermaid
flowchart LR
  subgraph R1["0.10.0 の release"]
    PR1["1 直接付与の取り出しと差分の計算"] --> PR2["2 resource と docs"]
  end
```

### merge と release の順番

1. PR 1 を merge する。利用者から見える変化はない
2. PR 2 を merge する
3. 人が `RELEASING.md` の preflight から 0.10.0 を release する

## 人の作業

- 0.10.0 の release（上の 3）
- 利用側リポジトリの別の plan で行うこと。値はこの repo に書かない
  - service account の Google Cloud project で Drive API を有効にする
  - DWD の scope に `https://www.googleapis.com/auth/drive` を足す。今の scope は消さない
  - provider の `oauth_scopes` に同じ scope を足し、version 制約を 0.10 に上げる
  - plan と apply をするユーザーを対象の共有ドライブの organizer にする
  - 共有ドライブの制限設定を画面で行う
  - `import` block で取り込み、読み取りだけの plan で差分を確認してから apply する。release 前に実環境で動作を確認する手段はなく、ここが最初の確認になる

## Question classification

### Default Decisions

2026-12-21 の会話で人が決めたこと。

- 対象は権限だけにする。共有ドライブ本体（制限設定を含む）とフォルダの resource はひとまず作らず、provider に Drive のものを消す経路を持たせない
- 権限の resource は完全一致型の `googleworkspace_drive_permissions` だけにし、個別型は作らない
- 共有ドライブのメンバーも同じ resource で扱い、`file_id` に共有ドライブの ID を渡す
- サードパーティ製の provider に drive scope を渡さず、この provider の既存の認証に Drive API v3 の client を載せる。Drive API の有効化と DWD への scope の追加は利用側の適用時に人が行う
- 「方針」の前提、404 の扱い、作成と更新と削除の扱い、通知メールを送らないこと、既定の scope に drive を足さないこと（plan を書く前に伝えた形で人が OK した）
- ルートでメンバーを外すか role を下げたときに配下の直接付与が外れ得ることは許し、ルートの変更をそのまま送って docs に書く。外れた共有は運用で戻す（plan のレビューのあとに人が決めた）

選択しなかった案

- 管理者バイパスを使う案: フォルダには効かないため organizer の前提は結局要り、経路が 2 つになる
- 404 なら state から消す案（既存の resource と同じ）: organizer でないユーザーの plan に権限を作る差分が出る
- 作成時に既存の直接付与を宣言どおりに置き換える案: plan に出ない削除と role の変更が起きる
- 作成時に既存の直接付与があれば一律に止める案: 宣言と同じ権限も取り込めず、作成が途中で失敗したときにやり直せない
- destroy で state から外すだけにする案: 外したつもりの権限が残り、見えてはいけない人に見え続ける
- 通知メールを送る案（API の既定）: 宣言を変えたときや画面との差を直すたびにメールが届く
- ルートでの削除と降格をエラーで止める案: ルートのメンバーを外すには画面を使うことになり、ルートの destroy でもメンバーが残る
- 削除と降格の前に配下の直接付与を探して止める案: 共有ドライブ内の全 item の権限を調べることになり、実装が広がり、plan と apply も遅くなる

### Human Decisions Required

なし。

### Agent-resolvable Decisions

- 関数とファイルの名前、エラーと `Description` の文言、test のケースの分け方

## あとで修正すること

この plan で触らないコードで見つけたもの。

- `services.go` の `Get*Service` は生成された client の sub service が nil かを確かめているが、生成コードでは nil にならない。Drive の client にはこの getter を作らない
- `NewChromePolicyService` の失敗時の文言が `Directory Service could not be created.` になっている

## Stop condition

`.agents/docs/planning-review.md` の標準の stop condition に加え、次で止める。

- `go.mod` か `go.sum` の変更が必要になった
- pin している `drive/v3` の型に、この plan が前提にする項目（`Permission.PermissionDetails` など）がない
