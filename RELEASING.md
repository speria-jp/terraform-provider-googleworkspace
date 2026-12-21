# Release runbook

`speria-jp/googleworkspace` の release は、`CHANGELOG.md` の見出しに日付を入れた PR を `main` に merge すると始まる。
CI が GitHub Release を公開し、Terraform Registry から取得できることを確認する。
初回公開の記録は `docs/plans/20260901-community-release.md` にある。

## 役割分担

- **release PR の merge が公開の承認になる。** 人が内容を確認して merge する。CI は検証が通るとそのまま公開する。
- release PR の作成、run の確認、失敗の調査は agent に依頼できる。再実行は人の確認を取ってから行う。
- 鍵の生成、Registry への公開鍵登録、repository secrets の登録は人が行う。agent は秘密鍵、passphrase、secret、Registry credential を作成、閲覧、保存しない。

鍵の設定には次の権限が必要になる。

- GitHub org `speria-jp` の admin（Registry の Signing Keys で org namespace を選ぶため）
- repository `speria-jp/terraform-provider-googleworkspace` の admin（secrets 登録のため）

## 1. 初回だけ行う設定

### 1.1 鍵種別

RSA 4096 bit を使う。Terraform Registry は RSA と DSA を受け付け、GnuPG の既定である ECC は拒否する。
DSA を選ばない理由は次の通り。

- GnuPG が生成できる DSA は 3072 bit までで、RSA 4096 より強くならない。
- DSA 署名は署名ごとの乱数に安全性が依存し、乱数の再利用や偏りで秘密鍵が復元される。RSA にこの失敗モードはない。
- FIPS 186-5 は署名生成での DSA を承認から外し、OpenSSH は DSA 対応を削除した。OpenPGP の現行仕様 RFC 9580 は Section 12.5 で「an implementation MUST NOT generate DSA keys」と規定している。

### 1.2 鍵の生成

手元の GnuPG は 2.5 系。`~/.gnupg` に鍵が増えるだけで、外部には何も送られない。

passphrase の入力には GUI の `pinentry-mac` を使う。Homebrew の既定である curses 版 pinentry は端末を掴めないと passphrase 画面を出せず、`gpg: agent_genkey failed: Timeout` で鍵生成が失敗する。設定後は gpg-agent を再起動して反映する。

```
brew install pinentry-mac
echo "pinentry-program /opt/homebrew/bin/pinentry-mac" >> ~/.gnupg/gpg-agent.conf
gpgconf --kill gpg-agent
```

鍵生成は Terminal.app や iTerm2 で直接実行する。tmux や他ツールの内蔵シェル越しだと pinentry が入力を受け取れないことがある。

```
gpg --full-generate-key
```

各プロンプトへの入力は次の通り。

| プロンプト | 入力 | 補足 |
|---|---|---|
| `Please select what kind of key you want:` | `4` | `RSA (sign only)`。署名専用の最小権限の鍵にする。`1` の `RSA and RSA` でも動作する |
| `What keysize do you want? (3072)` | `4096` | |
| `Key is valid for? (0)` | `0` | 無期限。鍵が期限切れになると、Registry が配る公開鍵での検証に失敗して公開済み version の `terraform init` まで巻き込む恐れがある。期限を付けるなら更新運用を先に決める |
| `Is this correct? (y/N)` | `y` | |
| `Real name:` | `speria-jp Terraform Provider Release` | 個人名ではなく組織の release 用鍵と分かる名前。5 文字以上が必須 |
| `Email address:` | 組織で管理しているメールアドレス | 個人アドレスは避ける。公開鍵の一部として Registry に載る |
| `Comment:` | 空のまま Enter | |
| `Change (N)ame, (C)omment, (E)mail or (O)kay/(Q)uit?` | `O` | |
| pinentry-mac の passphrase ダイアログ | 十分に長い passphrase | password manager に保存する。後で secret `PASSPHRASE` に同じ値を入れる。`Save in Keychain` のチェックは外す |

生成後に fingerprint を控える。

```
gpg --list-secret-keys --keyid-format long
```

`sec   rsa4096/...` の次の行にある 40 桁の 16 進文字列が fingerprint。以降のコマンドで使う。

```
export FPR=<40 桁の fingerprint>
```

### 1.3 公開鍵を Terraform Registry に登録する

```
gpg --armor --export "$FPR" | pbcopy
```

1. https://registry.terraform.io に GitHub で sign in する。
2. 右上のユーザーメニューから User Settings を開き、Signing Keys を選ぶ。URL は https://registry.terraform.io/settings/gpg-keys 。
3. New GPG Key で Namespace に `speria-jp` を選び、クリップボードの公開鍵を貼り付けて保存する。

Namespace に `speria-jp` が出ない場合は、org admin でないか、Terraform Registry の OAuth app に org へのアクセスが許可されていない。
後者は GitHub の Settings > Applications > Authorized OAuth Apps > Terraform Registry で `speria-jp` への Organization access を Grant する。

### 1.4 repository secrets を登録する

秘密鍵はファイルに書き出さず、gh に直接渡す。export 時に passphrase を聞かれる。

```
gpg --armor --export-secret-keys "$FPR" | gh secret set GPG_PRIVATE_KEY --repo speria-jp/terraform-provider-googleworkspace
gh secret set PASSPHRASE --repo speria-jp/terraform-provider-googleworkspace
gh secret list --repo speria-jp/terraform-provider-googleworkspace
```

`PASSPHRASE` は対話プロンプトに貼り付ける。入力は表示されない。
最後の `gh secret list` で `GPG_PRIVATE_KEY` と `PASSPHRASE` の 2 行が出れば完了。

### 1.5 バックアップ

次の 3 つを組織の password manager に保存する。repository、issue、chat には貼らない。

- `gpg --armor --export-secret-keys "$FPR"` の出力
- passphrase
- 失効証明書 `~/.gnupg/openpgp-revocs.d/<FPR>.rev`

秘密鍵を失っても、新しい鍵を生成して Registry に追加登録すれば以後の release は継続できる。公開済み version は Registry が保持する旧公開鍵で検証され続ける。

鍵を変更したあとは、次の release の `publish` job が Registry に登録された公開鍵で署名を検証する。

## 2. version ごとの release 手順

### 2.1 事前条件

- `CHANGELOG.md` の先頭に `## X.Y.Z (Unreleased)` 節があり、公開する変更が記載されている。
- `main` の CI が通っており、`vX.Y.Z` の tag がまだない。
- Registry に公開鍵が登録され、repository secrets に `GPG_PRIVATE_KEY` と `PASSPHRASE` が設定されている。

### 2.2 release PR

見出しの 1 行だけを変更する。たとえば 0.11.0 を 2027 年 1 月 15 日に公開する場合は次の差分になる。

```diff
-## 0.11.0 (Unreleased)
+## 0.11.0 (January 15, 2027)
```

commit message は `docs(changelog): release X.Y.Z` とする。
人が release note になる節の本文と version を確認し、PR を `main` に merge する。

### 2.3 CI の確認

```sh
gh run list --workflow release.yml --branch main --limit 5
gh run watch <run-id> --exit-status
```

merge に対応する run を選び、4 つの job がすべて成功したことを確認する。

| job | 処理 |
|---|---|
| `prepare` | push 前後で最初の日付つき見出しの version を比較する。以前の version が読めないか同じなら後続をスキップする。新しい見出しの書式、既存 tag の有無、本文が空でないことを確認する。 |
| `build` | runner 内だけに tag を作り、GoReleaser でビルドと署名を行う。該当節の本文を release note にして draft を作る。 |
| `publish` | draft の配布ファイルを取得し、Registry の公開鍵で署名を検証する。checksum と各 zip の中身も確認して公開する。この時点で GitHub がビルドした commit に tag を作る。 |
| `registry` | webhook による Registry への反映を最大 30 分待つ。空のディレクトリで対象 version を指定し、`terraform init` で署名付きの provider が入ることを確認する。 |

### 2.4 次の変更

次に変更を入れる PR で、`CHANGELOG.md` の先頭に次の `## X.Y.Z (Unreleased)` 節を作り、その変更を書く。
0.11.0 の次に機能を追加するなら 0.12.0、bug fix だけなら 0.11.1 とする。日付つきの見出しが変わらないため、公開は始まらない。

## 3. 失敗時の扱い

### 3.1 公開前の失敗

`prepare` では見出し、既存 tag、本文を、`build` ではビルド、署名、draft の作成を、`publish` では署名、checksum、zip の検証結果を確認する。
公開前に止まった run では新しい release は公開されず、GitHub 上に新しい tag も作られない。残った draft は次の `build` が作り直す。

原因を直し、**人の確認を取ってから**次の方法でやり直す。

- secrets や Registry の鍵など repository の外を直した場合は、失敗した run の **Re-run all jobs** を選ぶ。同じ commit からやり直す。
- `CHANGELOG.md` を含む repository 内を直した場合は、修正を `main` に merge してから次のコマンドで実行する。手動実行では push 前後の比較を省き、その時点の `main` の先頭から公開する。release PR のあとに merge された変更も含む。

```sh
gh workflow run release.yml --ref main
```

### 3.2 registry の失敗

GitHub Release は公開済み。release の削除や配布ファイルの置き換えは行わない。
[Registry の provider ページ](https://registry.terraform.io/providers/speria-jp/googleworkspace/latest) で対象 version を確認する。
未反映なら GitHub の repository の Settings → Webhooks で Registry の webhook を開き、Recent Deliveries で該当する release event の配信履歴を確認する。必要に応じて Redeliver する。

### 3.3 公開後の不具合と鍵の漏えい

- 公開後の不具合は release を削除、置換せず、修正を含む新しい patch version を切る。
- 鍵が漏えいした場合は失効証明書で鍵を失効させ、新しい鍵を生成して 1.3 と 1.4 をやり直す。
