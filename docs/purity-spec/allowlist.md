# 標準ライブラリ／ビルトイン純粋性 DB

未 annotated の外部関数（SSA 本体を持たない関数）の純粋性は、allowlist（既知純粋）と denylist（非決定・I/O・並行・書込）で判定する。どちらにも無い関数は `UNKNOWN`（→ fail）。annotated 関数については、`go/analysis` の Fact が存在する場合に allowlist/denylist より優先される（[README.md](./README.md#パッケージ間解決facts)）。

> 本リストは**初期値**であり、今後拡充する。`purity/external.go` の `initAllowlist`/`initDenylist` が実体。

## 判定順序

1. `unsafe` パッケージ → `IMPURE`（`RUnsafe`）
2. `reflect` パッケージ → `IMPURE`（`RReflect`）
3. cgo（`import "C"`）→ `IMPURE`（`RCgo`）
4. 外部 verdict 解決フック（`Config.External`、`go/analysis` の Fact など）→ 返された verdict（`Provisional` を含む）
5. allowlist（完全一致）→ `PURE`
6. denylist（完全一致）→ `IMPURE`
7. allowlist（パッケージ単位）→ `PURE`
8. denylist（パッケージ単位）→ `IMPURE`
9. それ以外 → `UNKNOWN`（`RExternalUnmodeled`）

外部 verdict 解決フックは allowlist/denylist より優先する。annotated 関数の Fact はパッケージ単位の粗いリストより精密であり、`IMPURE` の Fact を allowlist で `PURE` に上書きすると unsound になるため。フックが `ok=false` を返した場合のみ allowlist/denylist にフォールバックする。Fact が存在するが version/policy が不一致の場合は、フックが `ok=true` で `UNKNOWN` を返し、allowlist/denylist にはフォールバックしない。

引数へ書き込む外部関数（`errors.As`、`maps.Copy`、`slices.Sort` 等）は allowlist の単純な `PURE` 判定ではなく、書き込み先引数の根（root）で判定する。書き込み先が `rootLocal` なら `PURE`、参照型引数・グローバルなら `IMPURE`、分類不能なら `IMPURE`（`Provisional`）となる。また、新規割当を返す既知の関数（`maps.Clone`、`slices.Clone` 等）の結果は `rootLocal`、第1引数を共有する関数（`slices.Clip` 等）の結果は第1引数の根を継承する（[aliasing.md](./aliasing.md) 参照）。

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
- `errors.*`：`New` `Is` `AsType` `Unwrap` `Join`（`As` は書き込み先がローカルのときのみ純粋）
- `fmt.*`：純粋な書式化・エラー生成（`Errorf` `Sprintf` `Sprint` `Sprintln`）。`Print*`/`Fprint*`/`Scan*` 等はパッケージ単位 denylist のまま
- `maps.*`：非破壊関数（`All` `Clone` `Collect` `Equal` `EqualFunc` `Keys` `Values`）。インプレース関数（`Copy` `DeleteFunc` `Insert`）は書き込み先がローカルのときのみ純粋
- `slices.*`：非破壊関数（`All` `Backward` `BinarySearch*` `Chunk` `Clip` `Clone` `Collect` `Compare*` `Concat` `Contains*` `Equal*` `Index*` `IsSorted*` `Max*` `Min*` `Repeat` `Sorted*` `Values`）。インプレース関数（`AppendSeq` `Compact*` `Delete*` `Grow` `Insert` `Replace` `Reverse` `Sort*`）は書き込み先がローカルのときのみ純粋

### 新規割当・エイリアスを返す関数

`purity/external.go` の `initCallModels` がモデルを持つ。

- 新規割当を返す（結果を `rootLocal` として扱う）：`maps.Clone` `maps.Collect` `slices.Clone` `slices.Collect` `slices.Sorted` `slices.SortedFunc` `slices.SortedStableFunc` `slices.Repeat` `slices.Concat`
- 第1引数の backing array を共有する（結果の根を第1引数から継承する）：`slices.AppendSeq` `slices.Clip` `slices.Compact` `slices.CompactFunc` `slices.Delete` `slices.DeleteFunc` `slices.Grow` `slices.Insert` `slices.Replace`

## denylist

### パッケージ単位（大まかに不純）

`fmt` `log` `log/slog` `os` `io` `bufio` `net` `net/http` `net/http/httptest` `os/exec` `os/signal` `database/sql` `sync` `sync/atomic` `syscall` `runtime` `runtime/debug` `runtime/trace` `math/rand` `math/rand/v2` `crypto/rand` `context` `flag` `plugin` `testing` `testing/quick`

### 関数単位

- `time.Now` `time.Since` `time.Until` `time.Sleep` `time.After` `time.AfterFunc` `time.Tick` `time.NewTimer` `time.NewTicker`

## 既知の粗さ（要改善）

- `fmt` の書式化関数は allowlist 化したが、引数が `Formatter` / `Stringer` / `error` / `GoStringer` を実装している場合はユーザー定義メソッドを呼び出す。これらのメソッドの純粋性は現状検査していない（`strings.Map` や `slices.*Func` / `maps.*Func` のコールバック、`maps.Insert` / `slices.AppendSeq` が消費する `iter.Seq` と同様の既知の粗さ）。`errors.Is`/`Unwrap`/`AsType` もエラー型のユーザー定義メソッドを呼び出しうる。
- `fmt.Errorf` の `%w` はエラーをラップするだけで、ラップしたエラーのメソッドは呼び出さない。返されたエラーを後で整形・検査する側は上記のメソッド呼び出しに注意する。
- `maps.All`/`Keys`/`Values` は返すイテレータの反復順序が非決定的だが、関数自体は非破壊のため allowlist に含めている。直接 `range` するコードでは反復順序の非決定性を別途考慮する必要がある（決定的な結果が必要なら `slices.Sorted(maps.Keys(m))` を使う）。なお、イテレータ関数値の動的呼び出し自体は `OpenWorld` では `UNKNOWN` のままである。
- `os.Getpid`/`os.Getppid` 等も同様にパッケージ単位 denylist で不純扱い。
