# モノレポ基盤・ローカル開発環境 詳細設計書 (`monorepo_foundation`)

> **対象スコープ**: モノレポディレクトリ構成、`.gitignore` 方針、Public リポジトリ用 `AGENTS.md` 仕様、ローカル開発用 PostgreSQL 16 (`deploy/docker-compose.yml`)・環境変数テンプレート (`.env.example`)、`Makefile` 標準コマンド契約、`backend/auth-server` 初期 Clean Architecture 骨格、`frontend` 初期 Clean Architecture 骨格
> **関連仕様書**:
> - 全体構成・WBS: [architecture_and_wbs.md](./architecture_and_wbs.md)
> - 共通 HTTP API 契約: [api_response_contract.md](./api_response_contract.md)

---

## 1. システム構造図 (Mermaid)

### 1.1 ローカル開発環境コンポーネント構成と通信経路

```mermaid
flowchart LR
    subgraph DevHost["ローカル開発環境 (Makefile 標準コマンド駆動)"]
        EnvFile[".env (Git 非追跡 / .env.example から複製)"]

        subgraph FrontendDev["frontend (Vite + React + TS + Vitest :5173)"]
            FEPres["presentation (App Shell / 4 Tabs)"]
            FEUseCase["usecase (CheckBackendHealth)"]
            FEDomain["domain (Interfaces / Models)"]
            FEInfra["infrastructure (HttpHealthGateway + Pure Mapper)"]
        end

        subgraph BackendDev["backend/auth-server (Go 1.27.5 net/http :8080)"]
            BECmd["cmd/server (Composition Root / Config Load)"]
            BEPres["presentation/http (ServeMux Router / DTO)"]
            BEUseCase["usecase (HealthUseCase)"]
            BEDomain["domain (HealthStatus / HealthUseCase / Pinger)"]
        end

        subgraph DockerCompose["deploy/docker-compose.yml"]
            PG["PostgreSQL 16 (127.0.0.1:5432 + Named Volume)"]
        end
    end

    FEPres --> FEUseCase
    FEUseCase --> FEDomain
    FEInfra -.->|"implements"| FEDomain

    BEPres --> BEUseCase
    BEUseCase --> BEDomain
    BECmd -->|"DI Wiring"| BEPres
    BECmd -->|"DI Wiring"| BEUseCase

    FEInfra -->|"Vite Proxy (/api, /healthz -> 127.0.0.1:8080)"| BEPres
    EnvFile -.->|"docker compose --env-file"| PG
    EnvFile -.->|"make dev-backend (POSIX sh export)"| BECmd
```

### 1.2 Clean Architecture 4層依存規則（Backend / Frontend 共通）

```mermaid
flowchart TD
    Main["Composition Root (cmd/server/main.go / src/main.tsx)"]
    Presentation["Presentation 層 (HTTP Handler・Router / React UI)"]
    Infrastructure["Infrastructure 層 (外部 I/O Adapter + 純粋変換関数)"]
    UseCase["UseCase 層 (アプリケーション固有ロジック)"]
    Domain["Domain 層 (ドメインモデル + Port Interface)"]

    Main --> Presentation
    Main --> UseCase
    Main --> Infrastructure
    Presentation --> UseCase
    Presentation --> Domain
    UseCase --> Domain
    Infrastructure --> Domain
```

- **依存方向の厳格化**: すべてのソースコード依存は内側（`Domain`）へ向かう。`Domain` 層は外部フレームワーク・HTTP・DB・ブラウザ DOM に一切依存しない。
- **I/O と変換ロジックの分離**: `Infrastructure` 層および境界層では、ネットワーク通信（I/O）と DTO ⇔ ドメインモデルの変換処理（純粋関数）を分離し、巨大な通信モックなしで変換契約を単体テスト可能とする。
- **Backend 初期構成における一時実装の扱い（KISS）**: 初期構築時点の DB 未接続事情のために `HealthUseCase` の公開契約（可変長や `nil` 許容等）を広げず、単一の `domain.Pinger` を受け取る本番同一の最小契約を維持する。DB 導入前の一時的な `domain.Pinger` 実装は `internal/infrastructure/` に不要な公開パッケージを増やさず、Composition Root (`cmd/server/main.go`) 内の非公開一時型（`temporaryPinger`）として最小限に閉じ込め、PostgreSQL 導入時に `*pgxpool.Pool` へ差し替えて削除する。

---

## 2. モノレポ構成・リポジトリガバナンス仕様

### 2.1 ディレクトリ構成

初期構築時点で作成するディレクトリ・ファイル群（恒久命名規則に従い、タスク番号等の一時識別子は含めない）：

```text
fido2-playground/
├── AGENTS.md                                    # Public リポジトリ対応エージェント開発規約
├── Makefile                                     # ビルド・テスト・DB 操作の標準コマンド契約
├── .env.example                                 # ローカル開発用環境変数テンプレート
├── .gitignore                                   # 機密情報・生成物・一時ファイル除外定義
├── backend/
│   └── auth-server/
│       ├── go.mod                               # module fido2-playground/backend/auth-server (go 1.27.5)
│       ├── cmd/
│       │   └── server/
│       │       └── main.go                      # 設定ロード・DI 配線・HTTP 起動・Graceful Shutdown
│       └── internal/
│           ├── config/                          # 環境変数からの厳格な設定ロード（Fail-fast）
│           ├── domain/                          # ドメインモデル & Port Interface
│           ├── usecase/                         # アプリケーションユースケース
│           └── presentation/
│               └── http/                        # 標準 net/http ルーター・Handler・DTO 変換
├── frontend/
│   ├── package.json
│   ├── package-lock.json
│   ├── tsconfig.json
│   ├── vite.config.ts
│   ├── index.html
│   └── src/
│       ├── main.tsx                             # DI 配線 & React Root マウント
│       ├── domain/                              # 型定義 & Gateway / UseCase Interface
│       ├── usecase/                             # DOM / HTTP 非依存のユースケース実装
│       ├── infrastructure/                      # Fetch Gateway & 純粋レスポンス変換関数
│       └── presentation/                        # App Shell (4 タブ骨格 & 接続状態表示)
├── deploy/
│   └── docker-compose.yml                       # ローカル PostgreSQL 16 環境定義
├── specs/                                       # Server Response Level BDD 仕様 (.feature)
└── docs/
    └── designs/                                 # 全体設計書・機能別詳細設計書
```

### 2.2 `.gitignore` 方針

以下の対象を確実に Git 追跡対象から除外し、`.env.example` のみを明示的に追跡許可する：

| 分類 | 除外パターン | 理由 |
| :--- | :--- | :--- |
| **機密・環境変数** | `.env`, `.env.*`, `!.env.example`, `*.pem`, `*.key`, `*.crt` | 認証情報・秘密鍵の誤コミットおよび公開漏洩防止 |
| **PR 作業一時ファイル** | `.pr_body.md` | `gh pr create --body-file .pr_body.md` 運用で `rm` を実行せず上書き放置するため |
| **Go 生成物** | `backend/*/bin/`, `backend/*/auth-server`, `backend/*/app-server`, `*.exe`, `*.test`, `*.out`, `coverage.html` | ビルドバイナリおよびカバレッジ一時ファイルの混入防止 |
| **Frontend 生成物** | `frontend/node_modules/`, `frontend/dist/`, `frontend/coverage/`, `*.tsbuildinfo` | パッケージキャッシュおよびバンドル成果物の除外 |
| **ローカルデータ / OS** | `.DS_Store`, `.idea/`, `.vscode/`, `*.swp`, `.data/` | OS・エディタ固有メタデータの除外 |

### 2.3 本リポジトリ用 `AGENTS.md` 仕様（Public リポジトリ安全規約）

本リポジトリ単体でセッションを開始した場合でも規約漏れを防ぐため、ルート直下に `AGENTS.md` を配置する。**GitHub Public リポジトリとして公開される前提**のため、以下の要件を 100% 満たす記述とすること：

1. **秘匿情報・個人情報の完全排除（最重要ゲート）**:
   - ユーザーの本名（漢字・ローマ字・アカウント名由来の実名表記）、OS ユーザー名を含むローカル環境の絶対パス、内部 IP アドレス、実在の Tailnet ドメイン名、Notion Database ID / Page ID、Webhook URL、API トークン等を **1 文字たりとも記載しない**。
   - ドメイン例示が必要な場合は `mac-mini.example.ts.net` や `localhost` 等のダミー値のみを使用する。
   - `.env` や秘密鍵ファイルを `cat` / `read_file` 等で読み取る行為を厳禁とする。
2. **親ワークスペース共通規約の継承（相対パス参照）**:
   - 親ワークスペースの正本 `AGENTS.md` およびロール別指示書 `.agents/instructions/{pm,architect,engineer,reviewer}.md`（標準配置: 通常ツリーからは `../`、独立 `git worktree` 作業時は `../../`）を継承・遵守する旨を定義する。
   - コア行動原則として **KISS & Fail-fast 原則**（仕様外のフォールバック・複雑な `.env` パーサー・不要な抽象化やオーバーロードの禁止）、**推測に基づく防御的テストの排除**、**事実と一次情報に基づくトラブルシュート**、**本質と責務に基づく恒久的な命名** を明記する。
3. **4 エージェント必須開発フロー（`main` 直実装の禁止）**:
   - **Step 1: PM / Coordinator**: 機能単位のタスク分解・起票、DoD 策定、着手前の **PO 明示承認取得**。
   - **Step 2: Architect**: PO 承認後、実装前に `docs/designs/<feature_name>.md`（構造図・公開 IF・外部仕様・公開 IF 全出力パターン網羅表）を作成。
     - **【必須明記】既存 BDD 仕様のレビュー・合意ゲート**: 新規 `.feature` 作成時のみならず、**既に `specs/*.feature` に作成済みの BDD 仕様が存在するタスクであっても、各タスクの設計フェーズにおいて必ず独立した Architect Agent によるレビューを実施し、実装着手前に PO 合意を挟むこと**。
   - **Step 3: Engineer**: 独立した `git worktree`（例: `../worktrees/<feature_name>`、ブランチ `feature/<feature_name>`）を払い出し、プロダクションコードと単体テスト（および該当タスクの BDD 検証）を一括整合実装。`make check` で全件 Green を確認し、`.pr_body.md` を用いて PR を作成する（`rm .pr_body.md` 禁止）。
   - **Step 4: Reviewer & 後片付け**: 独立した Reviewer Agent による 5 大ゲートウェイ審査で `Approved` を取得後に PO 受け入れを依頼。マージ完了連絡後は必ず `gh pr view <PR番号> --json state` で `MERGED` を事実確認してから `main` の更新・worktree 削除・マージ済みブランチ削除を実施する。

---

## 3. レイヤー別インターフェース・型定義

### 3.1 Backend: `backend/auth-server` (Go 1.27.5)

- **Go バージョン**: `Go 1.27.5`（`go.mod` に `go 1.27.5` を指定し、最新安定版ツールチェーンに準拠する）
- **Go Module 名**: `fido2-playground/backend/auth-server`
- **外部依存方針**: 初期骨格ではサードパーティライブラリを導入せず、Go 標準ライブラリのみで Clean Architecture の責務境界を構成する。

#### (1) Config 層 (`internal/config`)
`.env` ファイルの独自パースや暗黙のデフォルト値フォールバックは一切行わず、プロセス環境変数注入のみを前提とし、欠落・型不正時は即座に `ErrInvalidConfig` を返却する（Fail-fast）。

```go
package config

import "errors"

var ErrInvalidConfig = errors.New("invalid configuration")

// EnvLookup abstracts os.LookupEnv for deterministic unit testing without process-global mutation.
type EnvLookup func(key string) (string, bool)

type Config struct {
	AppPort               int
	DatabaseURL           string
	WebAuthnRPID          string
	WebAuthnRPDisplayName string
	WebAuthnRPOrigins     []string
	CookieSecure          bool
}

func Load(lookup EnvLookup) (Config, error)
```

#### (2) Domain 層 (`internal/domain`)
HTTP や DB の詳細を一切含まない純粋なドメイン型と Port Interface を定義する。外部依存先の疎通確認ポートは Go の標準慣用（単一メソッドの動詞 + `-er`）に従い `Pinger` と命名する。

```go
package domain

import "context"

type HealthStatus struct {
	Status  string // "ok"
	Service string // "auth-server"
}

// Pinger represents an external dependency whose reachability can be probed via Ping.
type Pinger interface {
	Ping(ctx context.Context) error
}

type HealthUseCase interface {
	Check(ctx context.Context) (HealthStatus, error)
}
```

#### (3) UseCase 層 (`internal/usecase`)
単一の `domain.Pinger` を受け取り、`Check` 実行時に `pinger.Ping(ctx)` を呼び出してエラー時は即座に伝播する（Fail-fast）。

- DB 未接続の初期段階であっても UseCase の契約を可変長や `nil` 許容へ広げず、PostgreSQL 導入後の本番契約（`*pgxpool.Pool` が `Ping(ctx context.Context) error` をネイティブに満たすためラッパー不要で直接注入）と同一の最小インターフェースを維持する。

```go
package usecase

import "fido2-playground/backend/auth-server/internal/domain"

func NewHealthUseCase(pinger domain.Pinger) domain.HealthUseCase
```

#### (4) Presentation 層 (`internal/presentation/http`)
[api_response_contract.md](./api_response_contract.md) に準拠した DTO 型、純粋変換関数、および Go 1.27.5 標準 `http.NewServeMux()` ベースのルーターを公開する。

```go
package http

import (
	"net/http"

	"fido2-playground/backend/auth-server/internal/domain"
)

type HealthResponseDTO struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

type ErrorResponseDTO struct {
	Error ErrorDetailDTO `json:"error"`
}

type ErrorDetailDTO struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ToHealthResponseDTO is a pure mapping function from domain model to HTTP DTO.
func ToHealthResponseDTO(status domain.HealthStatus) HealthResponseDTO

type RouterDeps struct {
	HealthUseCase domain.HealthUseCase
}

func NewRouter(deps RouterDeps) http.Handler
```

#### (5) エントリポイント (`cmd/server/main.go`)
- `config.Load(os.LookupEnv)` を実行し、エラー時は標準エラー出力へ記録して終了コード `1` で即座に終了する。
- DB 接続前の一時的な `domain.Pinger` 実装として `cmd/server/main.go` 内に非公開型 `temporaryPinger`（`Ping` で `nil` を返す）を配置し、`usecase.NewHealthUseCase(temporaryPinger{})` → `NewRouter` を配線する（PostgreSQL 導入時に `*pgxpool.Pool` へ差し替えて `temporaryPinger` を削除する）。`ReadHeaderTimeout` を設定した `http.Server` を `:<AppPort>` で起動する。
- `SIGINT` / `SIGTERM` 受信時に `server.Shutdown` による Graceful Shutdown を行う。

---

### 3.2 Frontend: `frontend` (Vite + React + TypeScript + Vitest)

- **TypeScript 制約**: `strict: true` 必須（`any` 禁止、DOM 標準型有効化）。
- **構成**: 4 タブ（`Register` / `Authenticate` / `Storage Inspector` / `Protected App`）の恒久 Shell と Backend ヘルスチェック垂直スライスを Clean Architecture 4 層で構築する。

#### (1) Domain 層 (`src/domain/`)

```typescript
// src/domain/playground.ts
export type PlaygroundTabId =
  | 'register'
  | 'authenticate'
  | 'inspector'
  | 'protected-app';

export interface PlaygroundTabMeta {
  readonly id: PlaygroundTabId;
  readonly label: string;
  readonly description: string;
}

export const PLAYGROUND_TABS: readonly PlaygroundTabMeta[];
```

```typescript
// src/domain/health.ts
export interface BackendHealth {
  readonly status: 'ok';
  readonly service: string;
}

export type ConnectionState =
  | { readonly status: 'checking' }
  | { readonly status: 'connected'; readonly service: string }
  | { readonly status: 'disconnected'; readonly message: string };

export interface HealthGateway {
  checkHealth(): Promise<BackendHealth>;
}

export interface CheckBackendHealthUseCase {
  execute(): Promise<Exclude<ConnectionState, { status: 'checking' }>>;
}
```

#### (2) Infrastructure 層 (`src/infrastructure/`) — I/O と純粋変換の分離

```typescript
// src/infrastructure/healthMapper.ts
import type { BackendHealth } from '../domain/health';

// Pure validation & mapping function without network I/O. Throws Error on contract mismatch (Fail-fast).
export function parseHealthResponse(payload: unknown): BackendHealth;
```

```typescript
// src/infrastructure/httpHealthGateway.ts
import type { HealthGateway } from '../domain/health';

export type FetchFn = (
  input: RequestInfo | URL,
  init?: RequestInit
) => Promise<Response>;

// Executes GET /healthz, fails fast on non-2xx HTTP status, and delegates JSON payload mapping to parseHealthResponse.
export function createHttpHealthGateway(fetchFn: FetchFn): HealthGateway;
```

#### (3) UseCase 層 (`src/usecase/`)

```typescript
// src/usecase/checkBackendHealth.ts
import type {
  CheckBackendHealthUseCase,
  HealthGateway,
} from '../domain/health';

export function createCheckBackendHealthUseCase(
  gateway: HealthGateway
): CheckBackendHealthUseCase;
```

#### (4) Presentation 層 (`src/presentation/`) & Composition Root (`src/main.tsx`)

```typescript
// src/presentation/App.tsx
import type { JSX } from 'react';
import type { CheckBackendHealthUseCase } from '../domain/health';

export interface AppProps {
  readonly healthUseCase: CheckBackendHealthUseCase;
}

export function App(props: AppProps): JSX.Element;
```

- `App` コンポーネントの契約:
  - マウント時に `healthUseCase.execute()` を 1 回呼び出し、Backend 接続状態（`checking` → `connected` または `disconnected`）をヘッダーに表示する。
  - `PLAYGROUND_TABS` に基づく 4 つのタブボタンを描画し、初期選択を `'register'` とし、タブクリックにより選択中タブパネルが切り替わる。
- `Vite` 設定契約 (`frontend/vite.config.ts`):
  - `server.port`: `5173`, `server.strictPort`: `true`（ポート競合時の暗黙フォールバック禁止）。
  - `server.proxy`: `'/api'` および `'/healthz'` を `'http://127.0.0.1:8080'` へプロキシ転送する。
- `package.json` スクリプト契約:
  - `"dev"`: `"vite"`
  - `"build"`: `"tsc -b && vite build"`
  - `"test"`: `"vitest run"`（CI・エージェント実行で待機ハングしない単発実行を標準契約とする）

---

## 4. 外部連携・インフラ・コマンド仕様

### 4.1 `.env.example` キー契約

書式は単一かつ厳格な `KEY=VALUE`（空白や記号を含む値は二重引用符囲み）のみとし、`docker compose --env-file .env` および POSIX `sh` の `set -a && . ./.env && set +a` の双方でカスタムパーサーなしにそのまま解釈できる契約とする。

| 環境変数キー | ローカルテンプレート値（例） | 消費対象 | バリデーション / 契約（Fail-fast） |
| :--- | :--- | :--- | :--- |
| `POSTGRES_USER` | `fido2` | Docker Compose | 必須・非空（未設定時 Compose 即時エラー） |
| `POSTGRES_PASSWORD` | `fido2_local_dev_only` | Docker Compose | 必須・非空（ローカル専用ダミー値） |
| `POSTGRES_DB` | `fido2_playground` | Docker Compose | 必須・非空 |
| `POSTGRES_PORT` | `5432` | Docker Compose | 必須・ホスト側 `127.0.0.1` バインド先ポート |
| `APP_PORT` | `8080` | Auth Server | 必須・10進整数 `1`〜`65535` |
| `DATABASE_URL` | `"postgres://fido2:fido2_local_dev_only@127.0.0.1:5432/fido2_playground?sslmode=disable"` | Auth Server | 必須・非空かつ `postgres://` または `postgresql://` スキーム |
| `WEBAUTHN_RP_ID` | `localhost` | Auth Server | 必須・非空かつスキーム（`://`）やポート（`:`）を含まないホスト名 |
| `WEBAUTHN_RP_DISPLAY_NAME` | `"FIDO2 Playground"` | Auth Server | 必須・非空（前後空白トリム後に 1 文字以上） |
| `WEBAUTHN_RP_ORIGINS` | `"http://localhost:5173"` | Auth Server | 必須・カンマ区切り 1 件以上、全要素が `http://` または `https://` で始まる非空 Origin |
| `COOKIE_SECURE` | `false` | Auth Server | 必須・`"true"` または `"false"` のみ許容 |

### 4.2 `deploy/docker-compose.yml` 仕様（PostgreSQL 16）

| 項目 | 仕様定義 |
| :--- | :--- |
| **Compose Project Name** | `fido2-playground` |
| **Service / Image** | `postgres` / `postgres:16-alpine` |
| **ネットワーク公開境界** | `"127.0.0.1:${POSTGRES_PORT:?POSTGRES_PORT is required}:5432"`（LAN 外部インターフェースへの非公開を強制） |
| **必須環境変数注入** | `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` のすべてに `${VAR:?...}` 必須チェックを設定 |
| **永続化ボリューム** | Named Volume `postgres_data:/var/lib/postgresql/data` |
| **ヘルスチェック** | `pg_isready -U "$${POSTGRES_USER}" -d "$${POSTGRES_DB}"`（`interval: 5s`, `timeout: 3s`, `retries: 5`, `start_period: 5s`） |

### 4.3 `Makefile` 標準コマンド契約

ビルド・単体テスト系ターゲットは **`.env` ファイルおよび Docker デーモン非依存** とし、クリーンな `git worktree` 上で即座に実行可能とする。DB・ローカル実行系ターゲットはルート `.env` の存在を必須とし、不在時はフォールバックせず非ゼロ終了コードで即停止する。

| ターゲット | 役割 | 実行契約 | `.env` 要否 |
| :--- | :--- | :--- | :---: |
| `db-up` | ローカル PostgreSQL 起動 | `docker compose --env-file .env -f deploy/docker-compose.yml up -d --wait`（`healthy` 到達まで待機） | 必須 |
| `db-down` | ローカル PostgreSQL 停止 | `docker compose --env-file .env -f deploy/docker-compose.yml down`（Volume 保持） | 必須 |
| `db-destroy` | ローカル DB 完全初期化 | `docker compose --env-file .env -f deploy/docker-compose.yml down -v`（Volume 破棄） | 必須 |
| `build-backend` | Auth Server ビルド検証 | `cd backend/auth-server && go build ./...` | 不要 |
| `test-backend` | Auth Server 単体テスト | `cd backend/auth-server && go test -race ./...` | 不要 |
| `build-frontend` | Frontend 型検査 & ビルド | `cd frontend && npm run build`（`tsc -b && vite build`） | 不要 |
| `test-frontend` | Frontend 単体テスト | `cd frontend && npm test`（`vitest run`） | 不要 |
| `dev-backend` | Auth Server ローカル起動 | `.env` を POSIX `sh` で export して `go run ./cmd/server` を実行 | 必須 |
| `dev-frontend` | Frontend 開発サーバー起動 | `cd frontend && npm run dev` | 不要 |
| `build` | 全体ビルド検証 | `build-backend` + `build-frontend` | 不要 |
| `test` | 全体単体テスト実行 | `test-backend` + `test-frontend` | 不要 |
| `check` | **全体品質検証ゲート** | `go vet ./...` + `build` + `test` を順次実行し、全件成功を保証 | 不要 |

### 4.4 Backend 初期 HTTP API エンドポイント契約

| Method & Path | 状態 | Status | Response Header | Response Body JSON |
| :--- | :--- | :---: | :--- | :--- |
| `GET /healthz` | 正常稼働時 | `200` | `Content-Type: application/json; charset=utf-8` | `{"status":"ok","service":"auth-server"}` |
| `GET /healthz` | ヘルスチェック異常時 | `503` | `Content-Type: application/json; charset=utf-8` | `{"error":{"code":"service_unavailable","message":"Service health check failed"}}` |

---

## 5. 公開インターフェース全出力パターン網羅表（Unit Test 契約）

Engineer Agent は以下の全出力パターンを過不足なく検証する単体テストを実装すること。仕様外の推測に基づく防御的テストケースは追加しない。

### 5.1 Backend (`backend/auth-server`) Unit Test 契約

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **Config** | `config.Load` | 全 6 キーが有効値（`COOKIE_SECURE="false"`, 単一 Origin） | 各フィールドが型変換された `Config` を返し、`err == nil` | 正常系 |
| **Config** | `config.Load` | `COOKIE_SECURE="true"` かつ `WEBAUTHN_RP_ORIGINS` にカンマ区切り複数 Origin 指定 | `CookieSecure == true` かつ `WebAuthnRPOrigins` スライスに全要素が格納され、`err == nil` | 境界値 |
| **Config** | `config.Load` | 必須キー（`APP_PORT`, `DATABASE_URL`, `WEBAUTHN_RP_ID`, `WEBAUTHN_RP_DISPLAY_NAME`, `WEBAUTHN_RP_ORIGINS`, `COOKIE_SECURE`）のいずれかが未設定または空白のみ | `errors.Is(err, config.ErrInvalidConfig) == true` | 定義済みエラー |
| **Config** | `config.Load` | `APP_PORT` が非数値、または範囲外（`0`, `-1`, `65536`） | `errors.Is(err, config.ErrInvalidConfig) == true` | 境界値 / エラー |
| **Config** | `config.Load` | `DATABASE_URL` が `postgres://` / `postgresql://` 以外のスキーム | `errors.Is(err, config.ErrInvalidConfig) == true` | 定義済みエラー |
| **Config** | `config.Load` | `WEBAUTHN_RP_ID` にスキーム（`https://`）またはポート（`:8080`）が含まれる | `errors.Is(err, config.ErrInvalidConfig) == true` | 定義済みエラー |
| **Config** | `config.Load` | `WEBAUTHN_RP_ORIGINS` に空要素または `http(s)://` 以外の要素が含まれる | `errors.Is(err, config.ErrInvalidConfig) == true` | 定義済みエラー |
| **Config** | `config.Load` | `COOKIE_SECURE` が `"true"` / `"false"` 以外の文字列（例: `"1"`, `"yes"`） | `errors.Is(err, config.ErrInvalidConfig) == true` | 定義済みエラー |
| **UseCase** | `HealthUseCase.Check` | 注入した `domain.Pinger.Ping` が `nil` を返す | `domain.HealthStatus{Status: "ok", Service: "auth-server"}` かつ `err == nil` | 正常系 |
| **UseCase** | `HealthUseCase.Check` | 注入した `domain.Pinger.Ping` がエラーを返す | 非 `nil` のエラーを伝播して返す | 定義済みエラー |
| **Presentation** | `ToHealthResponseDTO` | `domain.HealthStatus{Status: "ok", Service: "auth-server"}` | `HealthResponseDTO{Status: "ok", Service: "auth-server"}` を返す | 正常系 |
| **Presentation** | `NewRouter` (`GET /healthz`) | `HealthUseCase.Check` が正常完了する | HTTP `200`、`Content-Type: application/json; charset=utf-8`、JSON `{"status":"ok","service":"auth-server"}` | 正常系 |
| **Presentation** | `NewRouter` (`GET /healthz`) | `HealthUseCase.Check` がエラーを返す | HTTP `503`、`Content-Type: application/json; charset=utf-8`、JSON `{"error":{"code":"service_unavailable","message":"Service health check failed"}}` | 定義済みエラー |

### 5.2 Frontend (`frontend`) Unit Test 契約

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **Infrastructure (Pure)** | `parseHealthResponse` | `{ status: "ok", service: "auth-server" }` | `{ status: "ok", service: "auth-server" }` を返す | 正常系 |
| **Infrastructure (Pure)** | `parseHealthResponse` | 非オブジェクト（`null`, プリミティブ）、`status !== "ok"`、または `service` が空文字 / 非文字列 | `Error` を throw する（Fail-fast） | 定義済みエラー |
| **Infrastructure (I/O)** | `HttpHealthGateway.checkHealth` | 注入 `fetchFn` が HTTP `200` かつ有効 JSON を返す | `GET /healthz` を呼び出し、`{ status: "ok", service: "auth-server" }` で resolve する | 正常系 |
| **Infrastructure (I/O)** | `HttpHealthGateway.checkHealth` | 注入 `fetchFn` が非 2xx（例: `503`）を返す、またはネットワークエラーで reject する | `Error` で reject する | 定義済みエラー |
| **UseCase** | `CheckBackendHealthUseCase.execute` | `HealthGateway.checkHealth` が `{ status: "ok", service: "auth-server" }` で resolve する | `{ status: "connected", service: "auth-server" }` で resolve する | 正常系 |
| **UseCase** | `CheckBackendHealthUseCase.execute` | `HealthGateway.checkHealth` が `Error("[TEST] backend unreachable")` で reject する | `{ status: "disconnected", message: "[TEST] backend unreachable" }` で resolve する | 定義済みエラー |
| **Presentation** | `<App />` | `healthUseCase` が `{ status: "connected", service: "auth-server" }` で resolve する | 接続成功状態を表示し、初期選択タブ `'register'` のコンテンツと 4 タブすべて（`Register`, `Authenticate`, `Storage Inspector`, `Protected App`）を描画する | 正常系 |
| **Presentation** | `<App />` | ユーザーが別タブ（`Authenticate`, `Storage Inspector`, `Protected App`）をクリックする | 選択されたタブがアクティブ状態に遷移し、対応するセクションパネルに切り替わる | 状態遷移 |
| **Presentation** | `<App />` | `healthUseCase` が `{ status: "disconnected", message: "[TEST] connection refused" }` で resolve する | クラッシュせず切断状態および理由メッセージを表示する | 定義済みエラー |
