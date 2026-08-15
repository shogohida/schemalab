# コードの流れ（ライブデモに沿った解説）

このドキュメントは README とは別に、schemalab のコードが実際にどう動くのかを
「ライブデモでボタンを押す→裏で何が起きるか」という順序で追ったものです。

## 全体構成

```
schemalab/
├── cmd/server/main.go       エントリポイント。/api/* と静的ファイルを1ポートで配信
├── internal/schema/         DDL文字列 → 構造化されたテーブル定義（PRAGMA introspection）
├── internal/analyze/        サンプル行から関数従属（冗長性）を検出するロジック
├── internal/scenarios/      "emissions"デモ用の naive/normalized スキーマとサンプルデータ
├── internal/api/            上記3つを束ねるHTTPハンドラ
└── web/                     フロントエンド（index.html + app.js、ビルド不要）
```

依存の向き（呼び出し方向）は一直線です。

```
web/app.js
   │ fetch()
   ▼
internal/api (handlers.go)
   │
   ├─► internal/scenarios（デモ用DDL/データを供給）
   │
   ├─► internal/schema.Introspect()   DDL → []schema.Table
   │
   └─► internal/analyze.DetectViolations()   Table + サンプル行 → []Violation
```

`internal/schema` と `internal/analyze` は互いに独立しており、`internal/api` が
両者をつなぐグルーコードになっています。

---

## 起動シーケンス（`cmd/server/main.go`）

1. `http.NewServeMux()` を作成
2. `/api/` 以下を `api.New().Routes()`（後述）にディスパッチ
3. `/ja`, `/ja/` は日本語版フロントエンド（`web/index.ja.html`）を直接返す
4. それ以外（`/`）は `web.Assets`（`go:embed` された `index.html` / `app.js` など）を
   そのまま静的配信
5. `PORT` 環境変数（なければ `8080`）で `http.ListenAndServe`

セッションもDBの永続化も無い、完全ステートレスなサーバーです（`web/embed.go` に
`//go:embed index.html app.js index.ja.html app.ja.js` で4ファイルがバイナリに
埋め込まれています）。

---

## ライブデモの流れ ①：DDLを貼って「Analyze」

画面左上の「Schema DDL」テキストエリアにCREATE TABLE文を貼り、「Sample data」に
JSON形式の行データを貼って **Analyze** ボタンを押す一連の流れです。

### 1. フロントエンド（`web/app.js`）

```
analyzeBtn クリック
  → runAnalysis(ddlBox.value, dataBox.value)
    → dataBox の中身を JSON.parse
    → api('/api/analyze', { body: { ddl, data } })   ※ fetchのラッパー
    → 成功したら renderTables(result.tables) / renderViolations(result.violations)
    → 失敗したらエラーメッセージを表示
```

`api()` は単純な `fetch` ラッパー（`web/app.js:26`）で、bodyがあれば自動的に
POST + JSONヘッダーを付け、レスポンスが非2xxなら `error` フィールドを例外として投げます。

### 2. バックエンド（`internal/api/handlers.go`）

```
POST /api/analyze  → handleAnalyze()
  1. リクエストボディを 512KB に制限（http.MaxBytesReader）— 公開エンドポイントなので
     信頼できない入力のサイズを最初にガードする
  2. JSON デコード（ddl, data）
  3. ddl が空文字なら 400
  4. analyzeVariant(scenarios.SchemaVariant{Name:"custom", DDL: ddl, Data: data}) を呼ぶ
  5. 結果を JSON で返す
```

`analyzeVariant`（`handlers.go:106`）が実際の処理のハブです。

```go
tables, err := schema.Introspect(v.DDL)   // ← DDLを構造化
for _, t := range tables {
    rows, ok := v.Data[t.Name]
    if !ok { continue }                    // サンプルデータが無いテーブルはスキップ
    violations = append(violations, analyze.DetectViolations(t, rows)...)
}
```

### 3. `internal/schema.Introspect`（`schema.go:75`）

「DDLを自前でパースしない」のがこのプロジェクトの核心的な設計判断です。

1. `:memory:` の使い捨て SQLite DB を開く
2. 渡されたDDL文字列をそのまま `db.Exec(ddl)` で実行 — SQLite自身の構文チェックが
   そのまま「正しいDDLか」の判定基準になる（壊れたDDLを貼ると SQLite 自身のエラー
   メッセージがそのまま返る）
3. `sqlite_master` から作成されたテーブル名を作成順（`rowid`順）に取得
4. 各テーブルに対して `PRAGMA table_info(...)` と `PRAGMA foreign_key_list(...)` を
   実行し、カラム名/型/NOT NULL/主キー構成（複合キー対応）/外部キーを読み取って
   `schema.Table` に詰める

### 4. `internal/analyze.DetectViolations`（`analyze.go:37`）

ここが「正規化違反（冗長な関数従属）」を**データから経験的に**見つける部分です。
関係代数のFD閉包アルゴリズムではなく、「人間がスプレッドシートを見て重複列に
気づく」プロセスを機械的にやり直しています。

考え方：

- 主キー以外の各列 `determinant` を「決定項候補」として順に試す
  （浮動小数点型の列は決定項から除外 — 実数の一致は測定値の偶然の一致でしかなく、
  移行先テーブルの自然キーとしても不適切なため。ただし従属項側としては対象になる）
- `determinant` の値でサンプル行をグルーピング
- 同じ `determinant` 値が**2グループ以上で繰り返し**現れて初めて証拠として採用
  （1回きりの一致は偶然の可能性があるため）
- 各グループ内で、他の非キー列 `b` の値が（NULLを無視して）常に一定なら、
  `determinant → b` という関数従属があるとみなす
- ただし `determinant` がNULLの行で `b` が実際の値を持っている場合は除外
  （`b` が `determinant` に従属しているのではなく、独立した意味を持つ列である証拠。
  実データで `fuel_type` が `scope3_category_id` の従属項に見えてしまう誤検出を
  防ぐために追加されたロジック）
- 見つかった従属関係ごとに `suggestDecomposition` が `CREATE TABLE ... / ALTER TABLE
  ... DROP COLUMN ...` という具体的な移行SQLを生成する

結果は `Violation{Table, Determinant, Dependents, Explanation, SuggestedTable,
MigrationSQL}` のスライスとして返り、そのままJSONで `web/app.js` の
`renderViolations()` が描画します。

---

## ライブデモの流れ ②：「Load naive/normalized preset」

プリセットボタンは `GET /api/scenario/emissions` を叩いて、あらかじめ用意された
naive版／normalized版のDDL＋サンプルデータをテキストエリアに流し込み、そのまま
`runAnalysis()` を呼ぶだけです（`app.js:117-124`）。中身は次の「比較シナリオ」と
同じ `scenarios.Emissions()` を使っています。

---

## ライブデモの流れ ③：比較シナリオ（本命のデモ）

画面下部の「Scenario: an emissions dashboard, and a new requirement」パネルが
このプロジェクトの一番のデモです。

### Step A: 「Load emissions scenario (before)」

```
フロント: loadScenarioBtn クリック
  → api('/api/scenario/emissions')   [GET]
  → baselineScenario にキャッシュ
  → renderCompare(raw.naive, raw.normalized, ...)  で左右比較パネルを描画
  → injectRequirementBtn を有効化
```

```
バックエンド: handleEmissionsScenario()
  → scenarios.Emissions() で naive/normalized の SchemaVariant を取得
  → それぞれ analyzeVariant() にかけて {tables, violations} を得る
  → {"naive": ..., "normalized": ...} を返す
```

`internal/scenarios/emissions.go` の中身：

- **naive版**（`emissions_naive` 1テーブル）: `facility_name` / `facility_address`
  （`facility_id` に従属）、`fuel_type` / `emission_factor` / `activity_type`
  （実際には fuel_type が決定項）が非正規化されたまま同居している
- **normalized版**: `facilities`, `fuel_types`, `emissions` の3テーブルに分割済み

`naiveBaseRows()` はサンプルデータを「施設×燃料×日付」の全組み合わせで生成し、
かつ `amount`/`co2e` は行ごとに微妙に違う値になるよう計算式で散らしてあります
（同じ値が偶然並んで誤検出・検出漏れを起こさないようにするための工夫）。

比較結果は `renderCompare()` が左右2カラムで描画し、それぞれの違反件数を
バッジ（0件なら緑、1件以上なら赤）で示します。

### Step B: 「Inject requirement: add Scope 3 category breakdown」

「後から新しい要件（Scope 3カテゴリの内訳）が降ってきたら何が起きるか」を
シミュレートするボタンです。

```
フロント: injectRequirementBtn クリック
  → api('/api/scenario/emissions/requirement', {body: {}})  [POST]
  → result.description をメッセージ欄に表示
  → renderCompare(result.naive, result.normalized, 'Naive (after Scope 3)', ...)
```

```
バックエンド: handleEmissionsRequirement()
  → scenarios.EmissionsWithScope3()
  → naive: 既存テーブルに ALTER TABLE ADD COLUMN を3本適用
      （scope3_category_id / _name / _description をベタ追加）
      → 同じカテゴリを複数施設で使うと、name/description が再び重複＝新たな冗長性
  → normalized: scope3_categories という新しいルックアップテーブルを1つ足して
      emissions に外部キー列を1本追加するだけ
      → 冗長性ゼロ、クリーンな追加的マイグレーション
  → 両方を analyzeVariant() にかけ、結果を比較表示
```

このステップが README にある「実話ベースの教訓」（後から必要になった列を
追加したら非正規化テーブル側で冗長性が再発し、結局正規化し直す羽目になった）を
ボタン一つで再現しているものです。

---

## ライブデモの流れ ④：「Explain with AI」

各違反カードの「Explain with AI」ボタンは**サーバーには一切通信せず**、
ブラウザ内で完結します。

```
loadModelBtn クリック
  → navigator.gpu が無ければボタン自体を disable（WebGPU非対応環境向けの保険）
  → 動的 import('https://esm.run/@mlc-ai/web-llm')
  → prebuiltAppConfig.model_list から PREFERRED_MODELS の優先順で
    モデルID（例: Qwen2.5-1.5B-Instruct）を選択
  → webllm.CreateMLCEngine(modelId, {...}) でブラウザのWebGPU上にロード
    （初回は ~1GB のモデルダウンロードが走る）

Explain with AI クリック
  → explainViolation(violation, targetEl)
  → analyze.Violation の中身（table/determinant/dependents/explanation/
    migration_sql）だけを使ってプロンプトを組み立てる
    （「自分で見つけたと主張するな」「与えられた事実以外を捏造するな」と明示的に指示）
  → webllmEngine.chat.completions.create(...) をブラウザ内で実行
  → 結果をそのままカード内に描画
```

サーバー側のGoコードはこの経路に一切関与しません。公開デモでAPIキーの濫用リスクや
従量課金リスクを避けるため、意図的にクライアント完結にしてある設計です
（README「Design decisions」節を参照）。

---

## リクエスト単位で見た1本の処理フロー（まとめ図）

```
[ブラウザ] ユーザー操作
    │
    ▼ fetch (JSON)
[cmd/server/main.go] net/http ルーティング
    │
    ▼
[internal/api/handlers.go] リクエストサイズ制限 → JSONデコード → バリデーション
    │
    ├─▶ [internal/scenarios] （scenario系エンドポイントのみ）固定DDL+サンプル行を用意
    │
    ▼
[internal/schema.Introspect] :memory: SQLiteでDDLを実際に実行
    │        → sqlite_master でテーブル一覧
    │        → PRAGMA table_info / foreign_key_list で構造を読み取る
    ▼
[]schema.Table
    │
    ▼
[internal/analyze.DetectViolations]（テーブルごとに）
    │        → 非キー列を総当たりで決定項候補にする
    │        → サンプル行をグルーピングして「値が繰り返され、かつ従属列が
    │          一定」なパターンを検出
    │        → 見つかった従属関係を CREATE/ALTER 文つきで報告
    ▼
[]analyze.Violation
    │
    ▼ JSON エンコード
[ブラウザ] renderTables / renderViolations / renderCompare で描画
    │
    ▼ （任意）Explain with AI → ブラウザ内 WebLLM のみ、サーバー無関係
```

## テストとの対応関係

- `internal/schema/schema_test.go`: DDL→構造体変換（カラム、複合主キー、外部キー、
  不正DDL）が正しいことの単体テスト
- `internal/analyze/analyze_test.go`: 検出器そのもの（本物の冗長従属を見つける、
  決定項が繰り返さないテーブルで誤検出しない、NULLの並びで誤検出しない、対称的な
  1:1従属を1回だけ報告する）
- `internal/scenarios/emissions_test.go`: バンドルされたemissionsサンプルデータが
  「デモが主張している違反」を実際に含んでいること、正規化版がbefore/after双方で
  クリーンなことをアサート（サンプルデータのtypoでデモが黙って壊れるのを防ぐ）
- `internal/api/handlers_test.go`: `httptest` によるHTTPフロー全体の統合テスト
