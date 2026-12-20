# 純粋性仕様（purity spec）

`go-purity` の解析コアが採用する「純粋関数」の判定基準と、判定不能ケースの扱いを定める。

## 純粋関数の定義

純粋関数とは、次の 2 条件をともに満たす関数である。

1. **副作用がない**こと。
2. **参照透過**であること（結果が引数のみに依存する）。

解析コアは `golang.org/x/tools/go/ssa`（SSA/IR）上で、この 2 条件を「可能な限り十分に」検証する。

## 判定結果（3 値）

| Verdict | 意味 | デフォルト動作 |
|---|---|---|
| `PURE` | 純粋と証明できた | pass |
| `IMPURE` | 不純と証明できた（根拠 `Reason` 付き） | fail |
| `UNKNOWN` | 判定不能（原理的／実装限界） | fail（`IMPURE` と区別して報告） |

## 健全性スタンス

**健全性重視**（soundness-oriented）。`pure` と宣言した関数は「本当に純粋」であることを保証し、純粋と証明できないものは誤って `pure` にしない（保守的）。

- 判定不能（`UNKNOWN`）はデフォルトで fail として扱うが、`IMPURE` とは区別して報告する（allow 注釈などによる救済を想定）。
- 未 annotated の外部（標準ライブラリ等）の関数は allowlist/denylist 方式で扱い、どちらにも無い関数は `UNKNOWN`（→ fail）とする。`go/analysis` フロントエンドでは、annotated 関数の verdict は Fact で伝播する（[パッケージ間解決（Facts）](#パッケージ間解決facts)）。

## 解析の範囲と制約

- 解析コアは `*ssa.Program` と対象関数（targets）を入力に取り、対象関数とそこから到達可能な関数を解析する。
- コールグラフは CHA（Class Hierarchy Analysis）を用いる。純粋性解析には「過大近似（sound）」なコールグラフが必要なため、より精緻だがライブラリ（`main` なし）で過小近似しうる VTA は採用しない。詳細は [aliasing.md](./aliasing.md) 参照。
- 単一パッケージのみを解析する場合（`go/analysis` フロントエンドなど）は、`Config.OpenWorld` を有効にする。プログラム外の呼び出し元が不純なコールバックやインタフェース実装を渡しうるため、静的 callee を持たない動的呼び出しは原則 `UNKNOWN` とする。ただし次節の条件付き純粋性で純粋と仮定したパラメータ経由の呼び出しと、sealed interface の動的呼び出しは解決する。
- annotated 関数の verdict は `go/analysis` の object fact としてパッケージ間で伝播する（[パッケージ間解決（Facts）](#パッケージ間解決facts)）。
- メモリ書き込みは、書き込み先の「根（root）」によって次のように分類する（詳細は [aliasing.md](./aliasing.md)）。

| 書き込み先 | 判定 |
|---|---|
| パッケージ変数（`Global`） | `IMPURE` |
| 参照型引数（ポインタ先・スライス要素・マップ要素） | `IMPURE` |
| 関数内ローカル割当（`Alloc`/`MakeSlice`/`MakeMap`） | `PURE` |
| 分類不能（呼び出し戻り値等） | `IMPURE`（`Provisional` フラグ付与） |

## 条件付き純粋性と sealed interface

### 条件付き純粋性（条件付きパラメータ）

関数宣言に `//purity:pure if=f`（複数なら `if=f,g`）を付けると、関数は「関数型パラメータ `f` が純粋である限り純粋」と宣言できる。解析コアは `Config.ConditionalParams` で対象パラメータの SSA インデックスを受け取り、関数本体ではそのパラメータ経由の呼び出しを純粋と仮定する。

- 呼び出し側では、条件に指定された引数ごとに「純粋と証明できる関数値」を要求する。認めるのは、純粋な名前付き関数、不可変な値のみを捕捉する純粋クロージャ、または呼び出し元自身が同じ条件で純粋と仮定しているパラメータの受け渡し。
- クロージャは本体が純粋でも、参照型・共有可変状態を捕捉する場合は条件を満たさないとみなす（保守的）。ローカル変数の捕捉は、そのセルが単一の不可変値で初期化され、再代入・エスケープがない場合に限り許容する。
- 条件を満たせない場合、名前付き関数が不純と分かっていれば `IMPURE`（`RCallsImpure`）、判定不能なら `UNKNOWN`（`RIndirectCall`）になる。
- 条件付き関数を別の高階関数のコールバックとして渡す場合は、その条件を呼び出し時に discharge できないため保守的に拒否する。
- 未知・不正な directive 引数（例: typo）は検査対象が黙って外れないよう解析エラーとして報告する。

### Sealed interface

インタフェースの動的呼び出しは、実装集合を列挙でき、かつ全ての実装が純粋と証明できる場合に限り純粋とする。

- **言語的に sealed**: インタフェースのメソッド集合に unexported メソッドが含まれる場合、他パッケージの型はそのインタフェースを実装できない。`OpenWorld` でも `CHA` の実装集合を解決に使う。
- **opt-in sealed**: インタフェース宣言に `//purity:sealed` を付けると、`Config.SealedInterfaces` 経由で sealed として扱う。これは「実装が annotated パッケージ内に閉じている」というユーザーの契約であり、アナライザはパッケージ内で列挙できる実装の純粋性を検証するが、他パッケージの実装までは検証できない。言語強制が必要なら unexported メソッドを使う。
- 実装が一つも解決できない場合や、いずれかの実装が不純・判定不能の場合は、従来どおり `IMPURE` / `UNKNOWN` を伝播する。
- 型パラメータのメソッド呼び出しは sealed 扱いにしない。

## パッケージ間解決（Facts）

`go/analysis` フロントエンドは、annotated 関数のコア判定結果を object fact（`analyzer.PurityFact`）として export し、依存パッケージの直接的な静的呼び出しで import する。

- Fact は `Verdict` / `Policy`（`ReadPolicy`） / `Version` / `Provisional` / `ConditionalParams` を持つ。`ConditionalParams` は条件付き純粋性の SSA パラメータインデックスであり、import 側の呼び出し地点で引数の純粋性を検証するために使う。`token.Position` や `*ssa.Function` など gob 非対応・プロセス依存の値は含めない。
- export 対象は `//purity:pure` で annotated された関数のみ。未 annotated の外部関数は従来どおり allowlist/denylist か `UNKNOWN`。
- `ReadPolicy` または `Version` が一致しない Fact は採用せず、`UNKNOWN`（`RCallsUnknown`）として扱う。annotated 関数を粗い allowlist/denylist で再分類しないため、フォールバックはしない。soundness を優先する。
- Fact はコアの判定結果であり、ユーザーの宣言を無条件に信用する contract ではない。`IMPURE` / `UNKNOWN` もそのまま伝播する。`Provisional` も伝播する。条件付き純粋性の Fact は `PURE` であっても条件を無条件に免除しない。
- 解決するのは直接的な静的呼び出し、条件付き関数の呼び出し（条件引数の検証）、および sealed interface のパッケージ内実装。それ以外の interface method や関数値の動的呼び出しは `OpenWorld` のまま `UNKNOWN`。
- `go/analysis` の SSA では、ジェネリック関数のインスタンスの object が origin 宣言を指すため、Fact は origin 単位で共有される。型パラメータのメソッド呼び出しは動的ディスパッチとして `UNKNOWN` のままなので、特定のインスタンス化によって Fact が過大に `PURE` になることはない。

## 判定根拠（ReasonCode）

判定根拠は `purity.ReasonCode` として列挙する。主な種別は次の通り。

- 副作用: `RStoreGlobal` / `RStoreParam` / `RStoreOther` / `RMapUpdate` / `RSend` / `RGo` / `RSelect` / `RPanic` / `RAppend` / `RCopy` / `RClear` / `RDelete` / `RClose` / `RRecover` / `RPrint`
- 参照透過: `RReadGlobal` / `RReadParam` / `RReadShared` / `RMapRange` / `RRecv`
- 呼び出し: `RCallsImpure` / `RCallsUnknown` / `RIndirectCall` / `RExternalUnmodeled` / `RDefer`
- 特殊: `RUnsafe` / `RReflect` / `RCgo`

## 読み出しポリシー（ReadPolicy）

参照型引数（ポインタ先・スライス/マップ要素など）の読み出しは、参照透過性の解釈により扱いが分かれる。設定可能。

| 読み出し対象 | `ReadWeak`（既定） | `ReadStrict` |
|---|---|---|
| パッケージ変数 | `IMPURE` | `IMPURE` |
| 参照型引数経由 | `PURE` | `IMPURE` |
| ローカル・値型引数・`const`・`string` | `PURE` | `PURE` |

- 既定は `ReadWeak`（「副作用なし＋グローバル非依存」の実用解釈）。
- `ReadStrict` は深い値ベースの参照透過性を要求する厳格モード。
- この既定自体は判定不能ケース A.1〜A.3 に該当する仕様判断であり、最終決定は別途行う（[undecidable-cases.md](./undecidable-cases.md) 参照）。

## ドキュメント

- [undecidable-cases.md](./undecidable-cases.md) — 判定不能・判断が必要なケースの一覧
- [allowlist.md](./allowlist.md) — 標準ライブラリ／ビルトイン純粋性 DB
- [aliasing.md](./aliasing.md) — メモリ書き込み／エイリアス解析の現状とロードマップ
