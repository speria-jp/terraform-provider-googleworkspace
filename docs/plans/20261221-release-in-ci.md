---
title: CHANGELOG の日付の確定から release を CI で最後まで行う
status: Ready for Autonomous Implementation
date: 2026-12-21
---

# CHANGELOG の日付の確定から release を CI で最後まで行う

CHANGELOG の見出しに日付を入れる PR を merge すると、CI が build と署名と公開前の検証と公開と Registry からの取得の確認までを行うようにする。人が手で行っている tag の push、draft の検証、draft の公開、`terraform init` の確認をなくし、公開前の検証は Registry に登録された鍵で CI が確実に行う。

- 変えるのは release の workflow、goreleaser の設定、release 用の script、RELEASING.md、AGENTS.md だけ。provider のコードと schema と CHANGELOG.md は変えない
- PR は 1 本で、この plan だけで完結する
- このまま実装に渡せる。人の作業は PR の merge と、次の 0.11.0 の release で初めて通しで動くのを見ることだけ（「人の作業」）

## As-Is と To-Be

| 項目 | As-Is | To-Be |
|:--|:--|:--|
| release の始め方 | 人が CHANGELOG の日付を確定する PR を merge し、手元から tag を push する | 人が CHANGELOG の日付を確定する PR を merge する。あとは CI が行う |
| 署名の preflight | release の前に人が workflow を手で動かす。`.sig` ができたかしか見ていない | なくす。公開前に release の run の中で同じ build と署名を行い、検証もする |
| 公開前の検証 | 人が手元で asset の数、`gpg --verify`、`shasum -a 256 -c`、zip の中身を見る | 秘密鍵を持たない job が、Registry に登録された鍵だけで署名を確かめ、checksum と zip の中身を確かめる |
| 公開 | 人が CHANGELOG の節から release note を作り、draft を公開する | CHANGELOG の節を release note にした draft を goreleaser が作り、検証が通ったら CI が公開する |
| tag | 人が build の前に push する | 公開した時点で GitHub が build した commit に作る |
| 公開前に失敗したとき | 人の確認を取って draft と tag を消してからやり直す | 原因を直して run をやり直す。tag はまだなく、draft は次の run が作り直す |
| Registry からの取得の確認 | 人が空のディレクトリで `terraform init` する | Registry に載るのを CI が待ち、`terraform init` する |
| 次の `(Unreleased)` の節 | release のあとに節を足すだけの PR を出す | 次に変更を入れる PR がその変更と一緒に足す |

## やらないこと

- release の PR を自動で作ること。今までどおり人か agent が作る
- version の自動採番と、commit からの CHANGELOG の生成
- main 以外の branch からの release、prerelease、backport
- GPG 鍵、secret、Registry、GitHub の repository の設定の変更
- 公開前に止める手段。draft で止めて人が見てから公開することと、release をせずに build と署名だけを試すこと（今の preflight）はなくなる。release の PR の merge が公開の承認になり、手での実行は失敗した release のやり直しにだけ使う。鍵を変えたあとの確認も次の release の中で行う
- 公開済みの v0.8.0〜v0.10.0 の作り直し。公開後の不具合は今までどおり新しい patch version で直し、公開した release を消したり asset を置き換えたりしない
- release の run の中での unit test。main に入る前の PR の CI に任せる（「あとで修正すること」）

## 具体例

0.11.0 を出す release の PR は見出しに日付を入れる 1 行だけになる。

```diff
-## 0.11.0 (Unreleased)
+## 0.11.0 (January 15, 2027)
```

merge の push で workflow が動き、push の前と後の CHANGELOG で `(Unreleased)` でない最初の見出しを比べる。前は `0.10.0`、後は `0.11.0` なので 0.11.0 を出す。release note はその節の本文になる。

```markdown
FEATURES:

* **New Resource:** `googleworkspace_example`
```

publish の job は draft の asset 17 個を落とし、次を確かめてから公開する。公開すると GitHub が tag `v0.11.0` を作る。

- Registry から取った `speria-jp` の鍵（今は key ID `0EF194ED7615F8F2` の 1 本）だけを入れた空の GNUPGHOME で `terraform-provider-googleworkspace_0.11.0_SHA256SUMS.sig` が正しい
- SHA256SUMS に載った 15 個（zip 14 個と manifest）が全部あり、checksum が合う
- 各 zip の中身が `terraform-provider-googleworkspace_v0.11.0`（windows は `.exe`）と `LICENSE.txt` の 2 つである

registry の job は Registry に 0.11.0 が載るのを待ち、空のディレクトリで `version = "0.11.0"` を指定して `terraform init` し、次の行が出ることを確かめる。

```
- Installed speria-jp/googleworkspace v0.11.0 (self-signed, key ID 0EF194ED7615F8F2)
```

release のあとに変更を入れる PR は、その変更と一緒に先頭へ `## 0.12.0 (Unreleased)` の節を足す（bug fix だけなら `0.11.1`）。`(Unreleased)` でない最初の見出しは `0.11.0` のままなので、この PR の merge では何も出さない。

## 方針

### 始め方と出す version

- workflow は main への push のうち `CHANGELOG.md` を変えたものと、手での実行（`workflow_dispatch`）で動く。main 以外の ref で手で動かしたときは何もしない
- prepare の job は次の順に決める
  1. CHANGELOG の見出しのうち `(Unreleased)` でない最初のものから version を取る。`## X.Y.Z (Month D, YYYY)` の形でなければ失敗
  2. push で動いたときは push の前（`github.event.before`）の CHANGELOG からも同じように取る。取れないときと、1 と同じときは何もせずに終わる
  3. tag `vX.Y.Z` がもうあれば失敗（公開済み）
  4. その節の本文が空なら失敗
- 2 があるので、次の 3 つでは始まらない
  - release のあとに CHANGELOG を変える PR を merge したとき
  - 公開前に失敗したまま、ほかの PR を merge したとき
  - prepare の失敗を直す PR を merge したとき。直したあとは手で動かす（ほかの job で失敗したときと同じ）
- 手で動かしたときは 2 で比べずに、その時点の main の先頭から出す。直したものを main に入れてからやり直すためで、release の PR のあとに merge したものも入る
- run は同時に 1 つだけにする（`concurrency`）。同じ version の build が並んで draft を取り合わないようにする

### tag と draft

- build の job は手元の clone にだけ tag を作り、push しない。goreleaser の `release.target_commitish` に build した commit を渡し、公開した時点で GitHub がその commit に tag を作る。goreleaser の文書にある、remote に tag を作るのを遅らせる使い方である
- 公開前に失敗しても tag はできないので、tag があることと公開済みであることが一致する
- goreleaser の `release.replace_existing_draft` を有効にし、やり直した run が前の draft を消して作り直す
- tag は GitHub が作る lightweight tag になる（v0.8.0〜v0.10.0 は人が作った annotated tag）。goreleaser と Registry は tag の種類を見ない

### 検証

- 鍵は Registry の公開 API（`https://registry.terraform.io/v2/gpg-keys?filter%5Bnamespace%5D=speria-jp`）から取る。Registry が取り込むときに使う鍵と同じで、鍵を足すか変えても repo を直さずに済む
- 秘密鍵を一度も読まない publish の job が、GitHub から落とした draft の asset を確かめる。upload したものそのものを、署名した job の鍵束と無関係に確かめるためである
- 確かめるのは手で見ていた 4 つのうち、署名と checksum と zip の中身の 3 つ。asset の数は数えない。数は `.goreleaser.yml` で決まり、変えるときはその PR で見る。全部 upload されたことは checksum の確認で確かめる

### 公開

- release note は goreleaser の `--release-notes` で CHANGELOG の節を渡す。`changelog.disable: true` があると `--release-notes` が無視されるので、`.goreleaser.yml` の `changelog` の節を消す
- 検証が通ったら `gh release edit v<X.Y.Z> --draft=false --latest` で公開する。Registry は今と同じく webhook で取り込む

### 権限と secret

- workflow の既定は `contents: read`。build と publish の job だけ `contents: write` にし、registry の job は権限なしにする
- `GPG_PRIVATE_KEY` と `PASSPHRASE` を読むのは build の job だけ（今と同じ）
- version などの値は run の script に `${{ }}` で埋め込まず、env で渡す
- 新しく使う action は `hashicorp/setup-terraform`（v4.0.1、SHA で固定）だけ。新しい secret は作らない

## 変更するファイル

- `.github/workflows/release.yml`（書き直す）
- `.goreleaser.yml`
- `scripts/changelog.sh`（新規）
- `scripts/verify-release.sh`（新規）
- `RELEASING.md`
- `AGENTS.md`

## interface

### `.github/workflows/release.yml`

```yaml
on:
  push:
    branches: [main]
    paths: [CHANGELOG.md]
  workflow_dispatch:

permissions:
  contents: read

concurrency:
  group: release
  cancel-in-progress: false

jobs:
  prepare:   # 出す version を決める。出すものがなければ version を空にして成功で終わる
    if: github.ref == 'refs/heads/main'
    outputs:
      version: ...   # X.Y.Z か空
  build:     # 手元に tag を作り、goreleaser で build と署名と draft の作成を行う
    needs: prepare
    if: needs.prepare.outputs.version != ''
    permissions:
      contents: write
  publish:   # draft の asset を落として scripts/verify-release.sh で確かめ、公開する
    needs: [prepare, build]
    permissions:
      contents: write
  registry:  # Registry に載るのを最大 30 分待ち、terraform init で確かめる
    needs: [prepare, publish]
    permissions: {}
```

### `.goreleaser.yml`

```yaml
release:
  draft: true
  replace_existing_draft: true
  target_commitish: '{{ .FullCommit }}'
  extra_files: ...   # 今のまま

# changelog: の節（disable: true）を消す
```

### `scripts/changelog.sh`

CHANGELOG を標準入力から読む。git は呼ばず、前の commit の CHANGELOG は呼ぶ側が `git show <rev>:CHANGELOG.md` で渡す。

```
scripts/changelog.sh version < CHANGELOG.md
  (Unreleased) でない最初の見出しの X.Y.Z を出す。
  その見出しがないか、`## X.Y.Z (Month D, YYYY)` の形でなければ終了コード 1。

scripts/changelog.sh notes X.Y.Z < CHANGELOG.md
  `## X.Y.Z (` で始まる見出しの次の行から次の `## ` の前までを、前後の空行を除いて出す。
  見出しがないか、本文が空なら終了コード 1。
```

### `scripts/verify-release.sh`

```
scripts/verify-release.sh <dir> <X.Y.Z>
  <dir> の release の asset を確かめる。全部通れば終了コード 0、通らなければ理由を出して 0 以外。
  1. Registry の /v2/gpg-keys から speria-jp の鍵を取り、それだけを入れた新しい GNUPGHOME で
     terraform-provider-googleworkspace_<X.Y.Z>_SHA256SUMS.sig を確かめる。鍵が 1 本も取れなければ失敗
  2. SHA256SUMS に載ったファイルが全部 <dir> にあり、checksum が合う
  3. SHA256SUMS に載った各 zip の中身が terraform-provider-googleworkspace_v<X.Y.Z>（windows は .exe）と LICENSE.txt の 2 つである
```

## RELEASING.md と AGENTS.md

RELEASING.md

- 役割分担: release の PR の merge が公開の承認になり、人が行う。release の PR の作成と、run の確認と、失敗の調査は agent に頼める。run のやり直しは人の確認を取ってから行う
- 1 の鍵の設定は残す。鍵を変えたあとは次の release の publish の job が Registry の鍵で確かめることを書く
- 2 を新しい流れに書き直す。事前条件、release の PR（見出しに日付を入れる 1 行、commit message `docs(changelog): release X.Y.Z`）、4 つの job がすること、`gh run watch` での見方、次の `(Unreleased)` の節は次に変更を入れる PR が足すこと
- 3 の失敗したときを job ごとに書き直す
  - prepare と build と publish: 公開も tag もされていない。repo の外（secret、Registry の鍵）で直したときは失敗した run を Re-run する。repo（CHANGELOG を含む）を直したときは main に merge してから `gh workflow run release.yml --ref main` で動かす
  - registry: release は公開済み。Registry の provider のページと、repository の webhook の配信履歴を確かめ、必要なら Redeliver する。release を消したり置き換えたりしない
  - 公開後の不具合（新しい patch version で直す）と鍵の漏えい（失効させて 1.3 と 1.4 をやり直す）の項は今のまま残す
- 済んだ初回だけの手順（Registry の初回 publish、homepage と README の更新）と、preflight、tag の push、draft の検証、draft の公開、`terraform init` の手順を消す。初回の記録は `docs/plans/20260901-community-release.md` にある

AGENTS.md

- 構造 index の `RELEASING.md` の説明を新しい中身に合わせる
- 構造 index に `CHANGELOG.md` の行を足す。変更は先頭の `## X.Y.Z (Unreleased)` の節に書き、節がなければ足すこと。見出しに日付を入れた PR の merge で release が始まること

## 実装の順番

前の段の検証が通ってから次の段に進む。各段の検証は「Verifier」の該当する項目である。

1. `scripts/changelog.sh` を作り、「Verifier」の `bash -n`、`shellcheck`、`scripts/changelog.sh` の項目で確かめる
2. `scripts/verify-release.sh` を作り、「Verifier」の `bash -n`、`shellcheck`、`scripts/verify-release.sh` の項目で確かめる
3. `.goreleaser.yml` に `replace_existing_draft` と `target_commitish` を足して `changelog` の節を消し、`goreleaser check` で確かめる
4. `.github/workflows/release.yml` を書き直す。1〜3 の script と設定を呼ぶので最後に組み立て、`actionlint` と、trigger、job ごとの権限、secret、action の SHA 固定の YAML での確認を行う
5. `RELEASING.md` と `AGENTS.md` を 4 までの中身に合わせて更新する
6. 全体に `git grep` をかけ、利用側リポジトリの名前と実環境の値が入っていないことを確かめる

## Verifier

- 2 つの script に `bash -n` と、あれば `shellcheck` をかける
- `scripts/changelog.sh`
  - 今の CHANGELOG で `version` が `0.10.0` を、`notes 0.10.0` が v0.10.0 の release の本文（`gh release view v0.10.0 --json body`）と前後の空行を除いて同じものを出す
  - 一時ファイルで `## 0.11.0 (Unreleased)` に 1 行の変更を入れて見出しに日付を入れると、`version` が `0.11.0` を出す
  - 一時ファイルで、本文が空の日付つきの節では `notes` が、`## 0.11.0 (2027-01-15)` のような見出しでは `version` が失敗する
- `scripts/verify-release.sh`（gpg がなければ `nix shell nixpkgs#gnupg` で動かす）
  - `gh release download v0.10.0` で一時ディレクトリに落とした asset で通る
  - SHA256SUMS を 1 文字変えると署名の確認で、zip を 1 つ消すと checksum の確認で失敗する
- `goreleaser check` が通る（`nix run nixpkgs#goreleaser -- check` など）
- あれば `actionlint` が通る
- workflow の trigger、job ごとの権限、secret を読むのが build の job だけであること、action が SHA で固定されていることを YAML で確かめる
- `git grep` で、利用側リポジトリの名前と実環境の値が入っていないことを確かめる

tag の作成と公開と Registry の取り込みは release でしか確かめられないので、次の 0.11.0 の release が通しの最初の確認になる。

## 人の作業

- この plan の PR の merge。CHANGELOG を変えないので release は始まらない
- 次の 0.11.0 の release。release の PR を merge したあと、4 つの job が通ることを見る。公開より前で失敗したときは公開も tag もされないので、RELEASING.md の 3 に従って直してやり直す

## Question classification

### Default Decisions

2026-12-21 の会話で人が決めたこと。

- 公開前に人が draft を見る手順をなくし、CI の検証に置き換える（人は「ちゃんとやってもらえれば」と任せた）
- release は CHANGELOG の見出しに日付を入れる PR の merge で始める
- release の PR は見出しに日付を入れる 1 行だけにし、次の `(Unreleased)` の節は次に変更を入れる PR が足す
- 「方針」の job の分け方、公開時に tag を作ること、preflight をなくすこと、asset の数を数えないこと、`hashicorp/setup-terraform` を使うこと、RELEASING.md の書き直し（plan を書く前に伝えた形で人が OK した）

選択しなかった案

- tag の push で始める（今の形）: 人の操作が 2 つ残る。日付を確定していない commit にも tag を打てるので、それを確かめる処理が要る
- version を渡して workflow を手で動かし、CHANGELOG の日付を CI が main に commit する: CI に main へ書き込む権限が要り、review を通らずに main が変わる
- build の前に tag を push する（今の形）: 公開前に失敗すると tag が残り、人の確認を取って消してからやり直す手順が要る
- 署名した build の job の中で `dist/` を確かめる: その job の鍵束には署名に使った鍵が入っている。upload した asset でなく手元のファイルを見ることになる
- 公開鍵を repo に置くか key ID を固定する: 鍵を変えるたびに repo を直すことになる。公開鍵には組織のメールアドレスが入っていて、public な repo に書かない決まりに当たる
- signing-preflight を残す: 公開前に release の run の中で同じ build と署名と検証が行われ、失敗しても draft しか残らない
- release note を公開のときに `gh release edit --notes-file` で入れる: goreleaser の `--release-notes` が標準の入れ方で、draft の時点で中身が揃う
- asset の数を数える: 数は `.goreleaser.yml` で決まるので、同じ値を repo の 2 か所に持つことになる
- 次の `(Unreleased)` の節を release の PR で一緒に足す: diff が読みにくい。次の version は次に入る変更で決まる
- 次の `(Unreleased)` の節を CI が main に commit する: CI に main へ書き込む権限が要る
- Registry に載ったかを API だけで確かめる: `terraform init` なら利用者と同じ経路で、Registry の鍵での署名と checksum の確認を通る

### Human Decisions Required

なし。

### Agent-resolvable Decisions

- script の書き方（awk か sed か、`gpg --verify` か `gpgv` か）、エラーの文言、job と step の名前
- registry の job で使う Terraform の version と、Registry に載るのを待つ間隔

## あとで修正すること

この plan で触らない設定で見つけたもの。

- main に branch protection がなく、CI が落ちた PR も merge できる。release は main の commit をそのまま出すので、main に必須の check を付けるとよい
- GitHub の immutable releases が無効で、公開後の asset と tag の変更を仕組みで止めていない。今は RELEASING.md の決まりで守っている

## Stop condition

`.agents/docs/planning-review.md` の標準の stop condition に加え、次で止める。この plan の OK は workflow の変更の OK であり、release の OK ではない。

- release を始める操作が必要になった（release の workflow の手での実行、CHANGELOG の見出しへの日付の追加、tag の push）
- goreleaser の `target_commitish`、`replace_existing_draft`、`--release-notes` が文書どおりに動かない
- 新しい secret、PAT、GitHub App か、`contents: write` を超える権限が必要になった
- Registry の `/v2/gpg-keys` から `speria-jp` の鍵が取れない
