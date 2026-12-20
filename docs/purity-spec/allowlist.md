# 標準ライブラリ／ビルトイン純粋性 DB

未 annotated の外部関数（SSA 本体を持たない関数）の純粋性は、allowlist（既知純粋）と denylist（非決定・I/O・並行・書込）で判定する。どちらにも無い関数は `UNKNOWN`（→ fail）。annotated 関数については、`go/analysis` の Fact が存在する場合に allowlist/denylist より優先される（[README.md](./README.md#パッケージ間解決facts)）。

ユーザーは go-purity 本体を変更せずに allowlist/denylist を拡張できる。対象はパッケージパス（`example.com/repro/dep`）、関数（`example.com/other/pkg.Func`）、メソッド（`(example.com/other/pkg.T).Method` / `(*example.com/other/pkg.T).Method`）。メソッドのレシーバはポインタ記法の `*` の有無を区別せず照合する（Go では同一メソッド名の値レシーバとポインタレシーバを同時に宣言できないため）。

- ライブラリ API: `purity.Config.Allow` / `purity.Config.Deny`
- CLI: `-allow` / `-deny`（繰り返し指定可能）と `-config purity.yaml`
- 設定ファイル: `allow:` / `deny:` に文字列リストを書く YAML サブセット（ブロック/インラインリスト、引用符、コメント対応）または JSON。未知キーや不正なエントリはエラーにする。

ユーザーエントリ由来の判定であることを示すため、`Reason.UserConfig` を真とし、CLI の診断では `[user]` を付ける（allow で `PURE` になった呼び出しは診断自体が出ないため出力には現れない）。

> 本リストは**初期値**であり、今後拡充する。`purity/external.go` の `initAllowlist`/`initDenylist` が実体。

## 判定順序

1. `unsafe` パッケージ → `IMPURE`（`RUnsafe`）
2. `reflect` パッケージ → `IMPURE`（`RReflect`）
3. cgo（`import "C"`）→ `IMPURE`（`RCgo`）
4. 外部 verdict 解決フック（`Config.External`、`go/analysis` の Fact など）→ 返された verdict（`Provisional` を含む）
5. ユーザー allowlist（完全一致）→ `PURE`
6. ユーザー denylist（完全一致）→ `IMPURE`（`Reason.UserConfig`）
7. ユーザー allowlist（パッケージ単位）→ `PURE`
8. ユーザー denylist（パッケージ単位）→ `IMPURE`（`Reason.UserConfig`）
9. ビルトイン allowlist（完全一致）→ `PURE`
10. ビルトイン denylist（完全一致）→ `IMPURE`
11. ビルトイン allowlist（パッケージ単位）→ `PURE`
12. ビルトイン denylist（パッケージ単位）→ `IMPURE`
13. それ以外 → `UNKNOWN`（`RExternalUnmodeled`）

外部 verdict 解決フックはユーザー設定を含む allowlist/denylist より優先する。annotated 関数の Fact はパッケージ単位の粗いリストより精密であり、`IMPURE` の Fact を allowlist で `PURE` に上書きすると unsound になるため。フックが `ok=false` を返した場合のみ allowlist/denylist にフォールバックする。Fact が存在するが version/policy が不一致の場合は、フックが `ok=true` で `UNKNOWN` を返し、allowlist/denylist にはフォールバックしない。

ユーザーエントリはビルトインより先に評価する。これにより、たとえばユーザー denylist で `strings.ToUpper` のようなビルトイン allowlist の関数を不純にでき、ユーザー allowlist で `fmt.Println` のようなビルトイン denylist の関数を純粋として扱える。ユーザー allowlist と denylist の両方に同じエントリがある場合は、上記の順序どおり allowlist が優先される。

## ビルトイン

| 分類 | ビルトイン |
|---|---|
| 純粋 | `len` `cap` `min` `max` `complex` `real` `imag` |
| 不純（書込系） | `append` `copy` `clear` `delete`（書き込み先がローカルなら純粋） |
| 不純 | `close` `panic` `recover` `print` `println` |
| 純粋（合成イントリンシック） | `ssa:wrapnilchk` `ssa:deferstack` |

## allowlist

### パッケージ単位（全関数が純粋）

`math` `math/bits` `math/cmplx` `strconv` `unicode` `unicode/utf8` `unicode/utf16` `encoding/hex` `encoding/base32` `encoding/base64` `encoding/ascii85` `encoding/json` `crypto/md5` `crypto/sha1` `crypto/sha256` `crypto/sha512`

### 関数単位（パッケージは混合のため）

- `strings.*` / `bytes.*`：純粋な文字列・バイト列操作（`Builder`/`Buffer` のメソッドは除く）
- `sort.*`：読み取り専用（`Search` `IsSorted` `*AreSorted` 系。インプレース整列 `Sort`/`Slice`/`Ints` 等は除く）
- `time.*`：値生成・解析（`Date` `Unix*` `Parse` `ParseDuration` 等。`Now`/`Sleep`/`After`/`Tick` 等は denylist）
- `regexp.*`：コンパイル・マッチ
- `path.*` / `path/filepath.*`：純粋なパス操作
- `net/url.*`：解析・エスケープ

## denylist

### パッケージ単位（大まかに不純）

`fmt` `log` `log/slog` `os` `io` `bufio` `net` `net/http` `net/http/httptest` `os/exec` `os/signal` `database/sql` `sync` `sync/atomic` `syscall` `runtime` `runtime/debug` `runtime/trace` `math/rand` `math/rand/v2` `crypto/rand` `context` `flag` `plugin` `testing` `testing/quick`

### 関数単位

- `time.Now` `time.Since` `time.Until` `time.Sleep` `time.After` `time.AfterFunc` `time.Tick` `time.NewTimer` `time.NewTicker`

## 既知の粗さ（要改善）

- `fmt.Sprintf`/`fmt.Sprint` は実際には副作用がないが、v1 では `fmt` パッケージ単位の denylist により不純扱い。将来、純粋な書式化関数を allowlist 化することを検討。
- `os.Getpid`/`os.Getppid` 等も同様にパッケージ単位 denylist で不純扱い。
