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
- 単一パッケージのみを解析する場合（`go/analysis` フロントエンドなど）は、`Config.OpenWorld` を有効にする。プログラム外の呼び出し元が不純なコールバックやインタフェース実装を渡しうるため、静的 callee を持たない動的呼び出しは、ローカル実装が見えても `UNKNOWN` とする。
- annotated 関数の verdict は `go/analysis` の object fact としてパッケージ間で伝播する（[パッケージ間解決（Facts）](#パッケージ間解決facts)）。
- メモリ書き込みは、書き込み先の「根（root）」によって次のように分類する（詳細は [aliasing.md](./aliasing.md)）。

| 書き込み先 | 判定 |
|---|---|
| パッケージ変数（`Global`） | `IMPURE` |
| 参照型引数（ポインタ先・スライス要素・マップ要素） | `IMPURE` |
| 関数内ローカル割当（`Alloc`/`MakeSlice`/`MakeMap`） | `PURE` |
| 分類不能（呼び出し戻り値等） | `IMPURE`（`Provisional` フラグ付与） |

## パッケージ間解決（Facts）

`go/analysis` フロントエンドは、annotated 関数のコア判定結果を object fact（`analyzer.PurityFact`）として export し、依存パッケージの直接的な静的呼び出しで import する。

- Fact は `Verdict` / `Policy`（`ReadPolicy`） / `Version` / `Provisional` を持つ。`token.Position` や `*ssa.Function` など gob 非対応・プロセス依存の値は含めない。
- export 対象は `//purity:pure` で annotated された関数のみ。未 annotated の外部関数は従来どおり allowlist/denylist か `UNKNOWN`。
- `//purity:const` で検証済みのパッケージ変数は `ImmutableGlobalFact` として export され、他パッケージの読み取り解決と書き込み・アドレス取得の検査に使う。Fact の version が一致しない場合は無視する。
- `ReadPolicy` または `Version` が一致しない Fact は採用せず、`UNKNOWN`（`RCallsUnknown`）として扱う。annotated 関数を粗い allowlist/denylist で再分類しないため、フォールバックはしない。soundness を優先する。
- Fact はコアの判定結果であり、ユーザーの宣言を無条件に信用する contract ではない。`IMPURE` / `UNKNOWN` もそのまま伝播する。`Provisional` も伝播する。
- 解決するのは直接的な静的呼び出しのみ。interface method や関数値の動的呼び出しは `OpenWorld` のまま `UNKNOWN`。
- `go/analysis` の SSA では、ジェネリック関数のインスタンスの object が origin 宣言を指すため、Fact は origin 単位で共有される。型パラメータのメソッド呼び出しは動的ディスパッチとして `UNKNOWN` のままなので、特定のインスタンス化によって Fact が過大に `PURE` になることはない。

## 不変パッケージ変数（`//purity:const`）

Go は構造体値などを `const` にできないため、パッケージレベルの `var` を定数のように使うことが多い。`var` 宣言のドキュメントコメントに `//purity:const` を付けると、その変数は初期化後不変であることを明示できる。

- 宣言パッケージで、パッケージ初期化（合成 `init`・ユーザー `init` 関数）以外の書き込みがないこと、および変数のアドレスがエスケープしないこと（`&Var`、pointer receiver メソッド呼び出し、他の場所への保存、返却、スライス化など）を検証する。アドレス取得は初期化中も含めて禁止する。
- 検証に失敗した宣言は宣言位置で診断され、不変変数としては扱わない（読み取りは `RReadGlobal` のまま）。
- 検証済みの宣言は `ImmutableGlobalFact` として他パッケージへ伝播する。他パッケージからは読み取りのみ可能で、書き込みやアドレス取得は診断される。この検査は `//purity:pure` 関数を含まないパッケージでも行われる。
- 変数自身の値の読み取り（値型のフィールド・要素、不変ポインタ値の比較、不変スライスの `len`/`cap` など）は `ReadWeak` / `ReadStrict` のいずれでも純粋として扱う。
- ただし不変変数に格納された参照値を通じた読み取り（不変ポインタのデリファレンス、不変スライス/マップの要素参照・range、不変マップ/チャネルの `len`）は、参照先の内容が可変であるため純粋とは扱わず `RReadGlobal` のままである。
- `//purity:const` を付けていないパッケージ変数は従来どおり `RReadGlobal`（自動判定は行わない）。

コア API では `purity.Config.ImmutableGlobals` に検証済みの `*types.Var` を渡すことで同じ扱いになる。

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
| パッケージ変数 | `IMPURE`（検証済み `//purity:const` の安全な読み取りは `PURE`） | `IMPURE`（同左） |
| 参照型引数経由 | `PURE` | `IMPURE` |
| ローカル・値型引数・`const`・`string` | `PURE` | `PURE` |

- 既定は `ReadWeak`（「副作用なし＋グローバル非依存」の実用解釈）。
- `ReadStrict` は深い値ベースの参照透過性を要求する厳格モード。
- この既定自体は判定不能ケース A.1〜A.3 に該当する仕様判断であり、最終決定は別途行う（[undecidable-cases.md](./undecidable-cases.md) 参照）。

## ドキュメント

- [undecidable-cases.md](./undecidable-cases.md) — 判定不能・判断が必要なケースの一覧
- [allowlist.md](./allowlist.md) — 標準ライブラリ／ビルトイン純粋性 DB
- [aliasing.md](./aliasing.md) — メモリ書き込み／エイリアス解析の現状とロードマップ
