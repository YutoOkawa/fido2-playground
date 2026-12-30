# Auth Server ストレージ基盤・ドメイン層 詳細設計書 (`auth_storage_and_domain`)

> **対象スコープ**: Auth Server (`backend/auth-server`) のドメインモデル・センチネルエラー・Repository Port Interface、PostgreSQL 16 スキーマ（5 テーブル + マイグレーション管理テーブル）、組み込みマイグレーション機構、`pgxpool` 接続基盤・Repository 層（I/O と純粋変換の分離）、および `cmd/server/main.go` への実 DB 配線（`temporaryPinger` 削除）
> **関連仕様書**:
> - 全体構成・WBS: [architecture_and_wbs.md](./architecture_and_wbs.md)
> - 共通 HTTP API 契約: [api_response_contract.md](./api_response_contract.md)
> - モノレポ基盤設計: [monorepo_foundation.md](./monorepo_foundation.md)
> - BDD 仕様: 対象外（Backend ドメイン / データ基盤層のため、本設計書の「公開インターフェース全出力パターン網羅表」を検証契約とする）

---

## 1. システム構造図 (Mermaid)

### 1.1 コンポーネント構成と依存方向

```mermaid
flowchart TD
    Main["cmd/server/main.go (Composition Root)"]
    Config["internal/config (Config / Load)"]
    Migrations["migrations (embed.FS SQL)"]
    Presentation["internal/presentation/http (Router / HealthHandler)"]
    UseCase["internal/usecase (HealthUseCase)"]
    Domain["internal/domain (Models / Errors / Repository Ports / Pinger)"]
    PostgresIO["internal/infrastructure/postgres (OpenPool / Migrate / Repositories)"]
    PostgresPure["internal/infrastructure/postgres (Row DTO / Pure Mapper / MapError)"]
    PG[("PostgreSQL 16")]

    Main --> Config
    Main --> Migrations
    Main --> Presentation
    Main --> UseCase
    Main --> PostgresIO

    Presentation --> Domain
    UseCase --> Domain
    PostgresIO --> Domain
    PostgresIO --> PostgresPure
    PostgresPure --> Domain

    PostgresIO -->|"pgxpool (SQL / Ping)"| PG
```

- **依存方向の厳格化**: `internal/domain` は Go 1.27.5 標準ライブラリ（`context`, `errors`, `time`, `uuid`）のみに依存し、外部パッケージ・DB・HTTP の詳細を一切含まない。
- **I/O と純粋変換の分離**: `internal/infrastructure/postgres` 内で、DB 行 DTO ⇔ ドメインモデルの変換および PostgreSQL エラーコード変換を I/O 非依存の純粋関数へ分離する。
- **本番契約の直接配線**: `*pgxpool.Pool` は `Ping(ctx context.Context) error` をネイティブに実装するため、ラッパーを追加せず `usecase.NewHealthUseCase(pool)` へ直接注入し、`cmd/server/main.go` の `temporaryPinger` を削除する。

### 1.2 起動・終了シーケンス（Fail-fast）

```mermaid
sequenceDiagram
    participant OS as OS / Process
    participant Main as cmd/server/main.go
    participant Cfg as config.Load
    participant Pool as postgres.OpenPool
    participant Mig as postgres.Migrate
    participant HTTP as http.Server
    participant DB as PostgreSQL 16

    OS->>Main: 起動
    Main->>Cfg: Load(os.LookupEnv)
    alt 必須環境変数欠落・書式不正
        Cfg-->>Main: ErrInvalidConfig
        Main-->>OS: stderr 出力 → exit(1)
    end
    Main->>Pool: OpenPool(startupCtx, cfg.DatabaseURL)
    Pool->>DB: Connect & Ping
    alt DB 接続・疎通失敗
        Pool-->>Main: error
        Main-->>OS: stderr 出力 → exit(1)
    end
    Main->>Mig: Migrate(startupCtx, pool, migrations.Files)
    Mig->>DB: Advisory Lock → 冪等 DDL 適用 → schema_migrations 記録
    alt マイグレーション失敗
        Mig-->>Main: error (rollback)
        Main->>Pool: Close()
        Main-->>OS: stderr 出力 → exit(1)
    end
    Main->>HTTP: NewHealthUseCase(pool) → NewRouter → ListenAndServe
    OS->>Main: SIGINT / SIGTERM
    Main->>HTTP: Shutdown(shutdownCtx)
    Main->>Pool: Close()
    Main-->>OS: exit(0)
```

### 1.3 `ChallengeRepository.ConsumeByID` アトミック消費フロー

```mermaid
sequenceDiagram
    participant ReqA as Request A (同一 challengeId)
    participant ReqB as Request B (同一 challengeId)
    participant Repo as ChallengeRepository
    participant DB as PostgreSQL (webauthn_challenges)

    par 並行リクエスト
        ReqA->>Repo: ConsumeByID(ctx, id, now)
    and
        ReqB->>Repo: ConsumeByID(ctx, id, now)
    end
    Repo->>DB: DELETE ... WHERE id = $1 AND expires_at > $2 RETURNING *
    Note over DB: 行レベルロックにより単一ステートメントで直列化
    DB-->>ReqA: 1 行返却（削除確定）
    DB-->>ReqB: 0 行 (pgx.ErrNoRows)
    ReqA-->>ReqA: (*domain.ChallengeSession, nil)
    ReqB-->>ReqB: (nil, domain.ErrChallengeNotFoundOrExpired)
```

### 1.4 DB スキーマ ER 図（PostgreSQL 16）

```mermaid
erDiagram
    users ||--o{ webauthn_credentials : "has"
    users ||--o{ webauthn_challenges : "initiates"
    users ||--o{ sessions : "owns"
    users ||--o{ auth_events : "referenced_by"

    schema_migrations {
        text version PK
        timestamptz applied_at
    }

    users {
        uuid id PK
        bytea user_handle UK
        text username UK
        text display_name
        text role
        timestamptz created_at
    }

    webauthn_credentials {
        uuid id PK
        uuid user_id FK
        bytea credential_id UK
        bytea public_key
        text attestation_type
        uuid aaguid
        bigint sign_count
        boolean clone_warning
        text_array transports
        boolean backup_eligible
        boolean backup_state
        boolean is_discoverable
        text nickname
        timestamptz created_at
        timestamptz last_used_at
    }

    webauthn_challenges {
        uuid id PK
        text ceremony_type
        uuid user_id FK
        text challenge
        jsonb session_data
        timestamptz expires_at
        timestamptz created_at
    }

    sessions {
        uuid id PK
        uuid user_id FK
        bytea credential_id
        text_array amr
        timestamptz expires_at
        timestamptz created_at
    }

    auth_events {
        uuid id PK
        text event_type
        uuid user_id
        bytea credential_id
        text status
        text error_message
        jsonb ceremony_detail
        timestamptz created_at
    }
```

---

## 2. 依存パッケージ選定（最新安定版・一次情報ベース）

| 区分 | パッケージ / ランタイム | 採用バージョン | 選定根拠（一次情報・KISS 基準） |
| :--- | :--- | :--- | :--- |
| **Go Toolchain** | Go | `1.27.5` | 既存 `go.mod` に準拠（2026-12 時点の最新安定版）。 |
| **UUID** | Go 標準ライブラリ `uuid` (`import "uuid"`) | Go 1.27.5 標準 | Go 1.27 で RFC 9562 準拠の `uuid` パッケージ（`type UUID [16]byte`, `New`, `NewV4`, `NewV7`, `Parse`, `MarshalText` 等）が標準導入済み。`github.com/google/uuid` の追加を廃止し、`internal/domain` の外部依存をゼロに保つ。 |
| **PostgreSQL Driver / Pool** | `github.com/jackc/pgx/v5` | `v5.13.0` | 2026-11-11 リリース、2026-12 時点の最新安定版（`GHSA-w9rp-vfrh-q8vv` 修正済み）。`pgxpool`・`pgconn`・`pgtype` を単一依存で提供し、`*pgxpool.Pool` が `domain.Pinger` をそのまま満たす。 |
| **Migration / ORM / UUID Codec 拡張** | 採用しない | — | Go 標準 `embed.FS` + `schema_migrations` テーブル、`pgtype.UUID` の直接 `[16]byte` 変換で完結させ、外部 CLI・ORM・追加アダプタ依存を排除する（KISS）。 |

---

## 3. レイヤー別インターフェース・型定義

### 3.1 マイグレーション資産 (`migrations`)

```go
package migrations

import "embed"

// Files embeds ordered SQL migration files (*.sql) for PostgreSQL schema initialization.
var Files embed.FS
```

### 3.2 Domain 層 (`internal/domain`)

外部パッケージを一切 import しない。既存 `internal/domain/health.go`（`HealthStatus`, `Pinger`, `HealthUseCase`）は変更せずそのまま維持する。

#### (1) センチネルエラー (`internal/domain/errors.go`)

```go
package domain

import "errors"

var (
	ErrNotFound                   = errors.New("resource not found")
	ErrAlreadyExists              = errors.New("resource already exists")
	ErrChallengeNotFoundOrExpired = errors.New("challenge not found or expired")
	ErrInvalidInput               = errors.New("invalid input")
)
```

- `ErrNotFound`: 対象エンティティが存在しない場合（検索・更新・削除）に返す。
- `ErrAlreadyExists`: 一意制約違反（`username`, `user_handle`, `credential_id`, 主キー重複）時に返す。
- `ErrChallengeNotFoundOrExpired`: `ChallengeRepository.ConsumeByID` で未存在・消費済み・期限切れを単一のアトミック失敗として拒否する場合に返す。
- `ErrInvalidInput`: Repository 境界での不正引数（例: `limit <= 0`）または永続化データからドメイン型への変換不変条件違反（例: `sign_count` の `uint32` 範囲外、必須 UUID の NULL）時に返す。

#### (2) ドメインモデル & 定数 (`internal/domain/models.go`)

```go
package domain

import (
	"time"
	"uuid"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"

	CeremonyTypeRegistration               = "registration"
	CeremonyTypeAuthenticationDiscoverable = "authentication_discoverable"
	CeremonyTypeAuthenticationUsernamed    = "authentication_usernamed"
	CeremonyTypeStepUp                     = "step_up"

	AuthEventStatusSuccess = "success"
	AuthEventStatusFailure = "failure"
)

type User struct {
	ID          uuid.UUID
	UserHandle  []byte
	Username    string
	DisplayName string
	Role        string
	CreatedAt   time.Time
}

type Credential struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          uuid.UUID
	SignCount       uint32
	CloneWarning    bool
	Transports      []string
	BackupEligible  bool
	BackupState     bool
	IsDiscoverable  bool
	Nickname        string
	CreatedAt       time.Time
	LastUsedAt      *time.Time
}

type ChallengeSession struct {
	ID           uuid.UUID
	CeremonyType string
	UserID       *uuid.UUID
	Challenge    string
	SessionData  []byte
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

type AuthEvent struct {
	ID             uuid.UUID
	EventType      string
	UserID         *uuid.UUID
	CredentialID   []byte
	Status         string
	ErrorMessage   *string
	CeremonyDetail []byte
	CreatedAt      time.Time
}

type Session struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	CredentialID []byte
	AMR          []string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}
```

#### (3) Repository Port Interface (`internal/domain/ports.go`)

```go
package domain

import (
	"context"
	"time"
	"uuid"
)

type UserRepository interface {
	Create(ctx context.Context, user *User) error
	FindByID(ctx context.Context, id uuid.UUID) (*User, error)
	FindByUsername(ctx context.Context, username string) (*User, error)
	FindByUserHandle(ctx context.Context, userHandle []byte) (*User, error)
	ListAll(ctx context.Context) ([]User, error)
}

type CredentialRepository interface {
	Create(ctx context.Context, cred *Credential) error
	FindByCredentialID(ctx context.Context, credentialID []byte) (*Credential, error)
	ListByUserID(ctx context.Context, userID uuid.UUID) ([]Credential, error)
	ListAll(ctx context.Context) ([]Credential, error)
	UpdateUsage(ctx context.Context, credentialID []byte, signCount uint32, cloneWarning bool, backupState bool, usedAt time.Time) error
	UpdateNickname(ctx context.Context, id uuid.UUID, nickname string) error
	Delete(ctx context.Context, id uuid.UUID) error
}

type ChallengeRepository interface {
	Create(ctx context.Context, ch *ChallengeSession) error
	ConsumeByID(ctx context.Context, id uuid.UUID, now time.Time) (*ChallengeSession, error)
	ListActive(ctx context.Context, now time.Time) ([]ChallengeSession, error)
	DeleteExpired(ctx context.Context, now time.Time) error
}

type AuthEventRepository interface {
	Record(ctx context.Context, ev *AuthEvent) error
	ListRecent(ctx context.Context, limit int) ([]AuthEvent, error)
}

type SessionRepository interface {
	Create(ctx context.Context, s *Session) error
	FindValidByID(ctx context.Context, id uuid.UUID, now time.Time) (*Session, error)
	ListActive(ctx context.Context, now time.Time) ([]Session, error)
	Delete(ctx context.Context, id uuid.UUID) error
}
```

### 3.3 Infrastructure 層 (`internal/infrastructure/postgres`)

#### (1) DB 接続・マイグレーション・エラー変換 (`db.go`, `migrate.go`, `errors.go`)

```go
package postgres

import (
	"context"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
)

// OpenPool parses databaseURL, creates a pgxpool.Pool, and verifies connectivity via Ping (Fail-fast).
func OpenPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error)

// Migrate applies embedded *.sql migration files in lexical version order idempotently inside a locked transaction.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error

// MapError maps pgx/PostgreSQL sentinel errors to domain sentinel errors without I/O.
func MapError(err error) error
```

#### (2) DB 行 DTO と純粋変換関数 (`mapper.go`)

DB 通信（I/O）を一切持たず、`pgtype` と `domain` モデル間の相互変換および不変条件検証を担う。

```go
package postgres

import (
	"time"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgtype"
)

type UserRow struct {
	ID          pgtype.UUID
	UserHandle  []byte
	Username    string
	DisplayName string
	Role        string
	CreatedAt   time.Time
}

type CredentialRow struct {
	ID              pgtype.UUID
	UserID          pgtype.UUID
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          pgtype.UUID
	SignCount       int64
	CloneWarning    bool
	Transports      []string
	BackupEligible  bool
	BackupState     bool
	IsDiscoverable  bool
	Nickname        string
	CreatedAt       time.Time
	LastUsedAt      pgtype.Timestamptz
}

type ChallengeSessionRow struct {
	ID           pgtype.UUID
	CeremonyType string
	UserID       pgtype.UUID
	Challenge    string
	SessionData  []byte
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

type AuthEventRow struct {
	ID             pgtype.UUID
	EventType      string
	UserID         pgtype.UUID
	CredentialID   []byte
	Status         string
	ErrorMessage   pgtype.Text
	CeremonyDetail []byte
	CreatedAt      time.Time
}

type SessionRow struct {
	ID           pgtype.UUID
	UserID       pgtype.UUID
	CredentialID []byte
	AMR          []string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

func ToUserDomain(row UserRow) (domain.User, error)
func FromUserDomain(u domain.User) UserRow

func ToCredentialDomain(row CredentialRow) (domain.Credential, error)
func FromCredentialDomain(c domain.Credential) CredentialRow

func ToChallengeSessionDomain(row ChallengeSessionRow) (domain.ChallengeSession, error)
func FromChallengeSessionDomain(ch domain.ChallengeSession) ChallengeSessionRow

func ToAuthEventDomain(row AuthEventRow) (domain.AuthEvent, error)
func FromAuthEventDomain(ev domain.AuthEvent) AuthEventRow

func ToSessionDomain(row SessionRow) (domain.Session, error)
func FromSessionDomain(s domain.Session) SessionRow
```

#### (3) Repository コンストラクタ（I/O 層）

不要な汎用ラッパーインターフェースは作らず、具体的な `*pgxpool.Pool` を受け取り `domain.*Repository` を返す最小構成とする。

```go
package postgres

import (
	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

func NewUserRepository(pool *pgxpool.Pool) domain.UserRepository
func NewCredentialRepository(pool *pgxpool.Pool) domain.CredentialRepository
func NewChallengeRepository(pool *pgxpool.Pool) domain.ChallengeRepository
func NewAuthEventRepository(pool *pgxpool.Pool) domain.AuthEventRepository
func NewSessionRepository(pool *pgxpool.Pool) domain.SessionRepository
```

### 3.4 Composition Root (`cmd/server/main.go`)

- `temporaryPinger` 型を完全削除する。
- `config.Load(os.LookupEnv)` → `postgres.OpenPool(startupCtx, cfg.DatabaseURL)` → `postgres.Migrate(startupCtx, pool, migrations.Files)` を順に実行し、いずれか失敗時は即座に終了コード `1` で終了する（Fail-fast）。
- `usecase.NewHealthUseCase(pool)` へ `*pgxpool.Pool` を直接配線し、`GET /healthz` が実 PostgreSQL 16 への `Ping` 結果を反映するようにする。
- Graceful Shutdown 完了後に `pool.Close()` を確実に呼び出す。

---

## 4. 外部連携・データ仕様

### 4.1 PostgreSQL 16 スキーマ契約 (`migrations/0001_initial_schema.sql`)

全 DDL は `CREATE TABLE IF NOT EXISTS` / `CREATE INDEX IF NOT EXISTS` で記述し、以下のカラム・制約・インデックスを定義する。

#### (1) `users`
| カラム | 型 | NULL | 制約 / デフォルト | 備考 |
| :--- | :--- | :---: | :--- | :--- |
| `id` | `UUID` | NOT NULL | `PRIMARY KEY` | ユーザー主キー |
| `user_handle` | `BYTEA` | NOT NULL | `UNIQUE` | 64-byte ランダム（PII 非含有） |
| `username` | `TEXT` | NOT NULL | `UNIQUE` | ユーザー名 |
| `display_name` | `TEXT` | NOT NULL | — | 表示名 |
| `role` | `TEXT` | NOT NULL | `CHECK (role IN ('user', 'admin'))` | RBAC ロール |
| `created_at` | `TIMESTAMPTZ` | NOT NULL | — | 作成日時（UTC） |

#### (2) `webauthn_credentials`
| カラム | 型 | NULL | 制約 / デフォルト | 備考 |
| :--- | :--- | :---: | :--- | :--- |
| `id` | `UUID` | NOT NULL | `PRIMARY KEY` | 内部レコード ID |
| `user_id` | `UUID` | NOT NULL | `REFERENCES users(id) ON DELETE CASCADE` | 所有ユーザー |
| `credential_id` | `BYTEA` | NOT NULL | `UNIQUE` | WebAuthn Credential ID |
| `public_key` | `BYTEA` | NOT NULL | — | COSE 公開鍵バイト列 |
| `attestation_type` | `TEXT` | NOT NULL | — | Attestation 形式 |
| `aaguid` | `UUID` | NOT NULL | — | 認証器モデル識別子 |
| `sign_count` | `BIGINT` | NOT NULL | `CHECK (sign_count >= 0 AND sign_count <= 4294967295)` | WebAuthn 32-bit 符号なし整数 |
| `clone_warning` | `BOOLEAN` | NOT NULL | `DEFAULT FALSE` | クローン検知フラグ |
| `transports` | `TEXT[]` | NOT NULL | `DEFAULT '{}'` | `usb`, `hybrid`, `internal` 等 |
| `backup_eligible` | `BOOLEAN` | NOT NULL | `DEFAULT FALSE` | BE フラグ |
| `backup_state` | `BOOLEAN` | NOT NULL | `DEFAULT FALSE` | BS フラグ |
| `is_discoverable` | `BOOLEAN` | NOT NULL | `DEFAULT FALSE` | Discoverable (Passkey) 判定 |
| `nickname` | `TEXT` | NOT NULL | — | Inspector 表示用ニックネーム |
| `created_at` | `TIMESTAMPTZ` | NOT NULL | — | 登録日時 |
| `last_used_at` | `TIMESTAMPTZ` | NULL | — | 最終認証日時（未利用時 `NULL`） |

- インデックス: `idx_webauthn_credentials_user_id ON webauthn_credentials (user_id)`

#### (3) `webauthn_challenges`
| カラム | 型 | NULL | 制約 / デフォルト | 備考 |
| :--- | :--- | :---: | :--- | :--- |
| `id` | `UUID` | NOT NULL | `PRIMARY KEY` | `challengeId` |
| `ceremony_type` | `TEXT` | NOT NULL | `CHECK (ceremony_type IN ('registration', 'authentication_discoverable', 'authentication_usernamed', 'step_up'))` | Ceremony 種別 |
| `user_id` | `UUID` | NULL | `REFERENCES users(id) ON DELETE CASCADE` | Discoverable 開始時等は `NULL` |
| `challenge` | `TEXT` | NOT NULL | — | Base64URL Challenge 文字列 |
| `session_data` | `JSONB` | NOT NULL | — | WebAuthn セッション状態 JSON |
| `expires_at` | `TIMESTAMPTZ` | NOT NULL | — | 有効期限 |
| `created_at` | `TIMESTAMPTZ` | NOT NULL | — | 発行日時 |

- インデックス: `idx_webauthn_challenges_expires_at ON webauthn_challenges (expires_at)`

#### (4) `sessions`
| カラム | 型 | NULL | 制約 / デフォルト | 備考 |
| :--- | :--- | :---: | :--- | :--- |
| `id` | `UUID` | NOT NULL | `PRIMARY KEY` | セッション ID |
| `user_id` | `UUID` | NOT NULL | `REFERENCES users(id) ON DELETE CASCADE` | ログインユーザー |
| `credential_id` | `BYTEA` | NOT NULL | — | 認証時使用 Credential ID（スナップショット保持、FK なし） |
| `amr` | `TEXT[]` | NOT NULL | `DEFAULT '{}'` | 例: `["fido2", "uv"]` |
| `expires_at` | `TIMESTAMPTZ` | NOT NULL | — | セッション有効期限 |
| `created_at` | `TIMESTAMPTZ` | NOT NULL | — | 作成日時 |

- インデックス:
  - `idx_sessions_user_id ON sessions (user_id)`
  - `idx_sessions_expires_at ON sessions (expires_at)`

#### (5) `auth_events`
| カラム | 型 | NULL | 制約 / デフォルト | 備考 |
| :--- | :--- | :---: | :--- | :--- |
| `id` | `UUID` | NOT NULL | `PRIMARY KEY` | イベント ID |
| `event_type` | `TEXT` | NOT NULL | — | 例: `register_finish`, `login_finish` |
| `user_id` | `UUID` | NULL | — | 監査保全のため FK なし・NULL 許容 |
| `credential_id` | `BYTEA` | NULL | — | 認証未特定・失敗時は `NULL` |
| `status` | `TEXT` | NOT NULL | `CHECK (status IN ('success', 'failure'))` | 成否 |
| `error_message` | `TEXT` | NULL | — | 失敗理由（成功時は `NULL`） |
| `ceremony_detail` | `JSONB` | NOT NULL | — | デコード済みフラグ・SignCount 差分 JSON |
| `created_at` | `TIMESTAMPTZ` | NOT NULL | — | 記録日時 |

- インデックス: `idx_auth_events_created_at_id ON auth_events (created_at DESC, id DESC)`

#### (6) `schema_migrations`（マイグレーション管理テーブル）
| カラム | 型 | NULL | 制約 / デフォルト | 備考 |
| :--- | :--- | :---: | :--- | :--- |
| `version` | `TEXT` | NOT NULL | `PRIMARY KEY` | 適用済み SQL ファイル名（例: `0001_initial_schema.sql`） |
| `applied_at` | `TIMESTAMPTZ` | NOT NULL | `DEFAULT NOW()` | 適用日時 |

### 4.2 マイグレーション・クエリ動作契約

1. **マイグレーション冪等性 & 排他制御**:
   - `fsys` 内の `*.sql` ファイルをファイル名昇順で列挙する。該当ファイルが 0 件の場合は `domain.ErrInvalidInput` をラップして即座にエラー返却する（Fail-fast）。
   - 単一トランザクション内で `pg_advisory_xact_lock`（固定ロック ID）を取得し、`schema_migrations` を作成後に未適用バージョンのみを順次実行・記録する。
   - 既に記録済みのバージョンはスキップし、エラー時はロールバックして失敗を伝播する。
2. **有効期限の境界契約（`expires_at` vs `now`）**:
   - 有効: `expires_at > now`（厳密不等号）
   - 期限切れ: `expires_at <= now`
   - `ConsumeByID`, `ListActive`（Challenge / Session）, `FindValidByID`, `DeleteExpired` のすべてでこの単一境界を統一する。
3. **`ConsumeByID` のアトミック 1 回限り消費契約**:
   - 単一 SQL 文 `DELETE FROM webauthn_challenges WHERE id = $1 AND expires_at > $2 RETURNING ...` で消費する。
   - 返却行が 0 件（未存在・消費済み・期限切れ）の場合はすべて `domain.ErrChallengeNotFoundOrExpired` を返す。
4. **一覧取得の空スライス契約と決定的な並び順**:
   - 該当 0 件時は `nil` ではなく長さ 0 の非 `nil` スライス（`[]T{}`）を返す。
   - 並び順:
     - `UserRepository.ListAll`: `created_at ASC, id ASC`
     - `CredentialRepository.ListByUserID` / `ListAll`: `created_at ASC, id ASC`
     - `ChallengeRepository.ListActive`: `created_at DESC, id DESC`
     - `SessionRepository.ListActive`: `created_at DESC, id DESC`
     - `AuthEventRepository.ListRecent`: `created_at DESC, id DESC`（`limit <= 0` は `domain.ErrInvalidInput`）
5. **更新・削除の対象不在契約**:
   - `CredentialRepository.UpdateUsage`, `CredentialRepository.UpdateNickname`, `CredentialRepository.Delete`, `SessionRepository.Delete` は `RowsAffected() == 0` のとき `domain.ErrNotFound` を返す。
6. **PostgreSQL エラーコード変換契約 (`MapError`)**:
   - `nil` → `nil`
   - `pgx.ErrNoRows` → `domain.ErrNotFound`
   - `*pgconn.PgError` with `Code == "23505"` (`unique_violation`) → `domain.ErrAlreadyExists` をラップして返却
   - その他のエラー → 変換せずそのまま返却（生の原因を保持）

### 4.3 環境変数・テスト実行境界契約

- **実行時環境変数**: [monorepo_foundation.md](./monorepo_foundation.md) §4.1 の 6 必須キー（`APP_PORT`, `DATABASE_URL`, `WEBAUTHN_RP_ID`, `WEBAUTHN_RP_DISPLAY_NAME`, `WEBAUTHN_RP_ORIGINS`, `COOKIE_SECURE`）をそのまま維持する。追加の必須環境変数は増やさない。
- **単体テストと結合テストの責務境界**:
  - **純粋単体テスト（Docker / `.env` 非依存）**: `make test-backend` / `make check`（`go test -race ./...`）で常時実行。`internal/config`, `internal/usecase`, `internal/presentation/http`, および `internal/infrastructure/postgres` の純粋変換・エラー変換・空 FS 拒否を検証する。
  - **PostgreSQL 結合テスト（実 DB 検証）**: ビルドタグ `//go:build integration` で分離し、環境変数 `TEST_DATABASE_URL` を必須とする。`TEST_DATABASE_URL` 未設定時はサイレント SKIP せず `t.Fatal` で Fail-fast する。
  - **テスト間分離**: 結合テスト各ケースは `Migrate` 適用後、テスト対象 5 テーブルを `TRUNCATE ... CASCADE` で初期化してから実行する（並行 `ConsumeByID` 検証を実コミット済み行に対して行うため）。
- **`Makefile` 追加ターゲット契約**:
  - `test-backend-integration`: `cd backend/auth-server && go test -race -tags=integration -count=1 ./internal/infrastructure/postgres/...`（`TEST_DATABASE_URL` 未設定時は即座に非ゼロ終了コードで失敗させる）。
  - 既存 `make check` / `make test` / `make test-backend` は Docker 非依存のまま維持する。

---

## 5. 公開インターフェース全出力パターン網羅表

Engineer Agent は以下の全出力パターンを過不足なく検証するテストを実装すること。仕様外の推測に基づく防御的テストケースは追加しない。

### 5.1 純粋単体テスト契約（Docker 非依存 / `make check` で常時実行）

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **Infra (Pure)** | `postgres.MapError` | `nil` | `nil` を返す | 正常系 |
| **Infra (Pure)** | `postgres.MapError` | `pgx.ErrNoRows`（ラップ含む） | `errors.Is(err, domain.ErrNotFound) == true` | 定義済みエラー |
| **Infra (Pure)** | `postgres.MapError` | `&pgconn.PgError{Code: "23505"}`（ラップ含む） | `errors.Is(err, domain.ErrAlreadyExists) == true` | 定義済みエラー |
| **Infra (Pure)** | `postgres.MapError` | その他のエラー（例: 接続エラー、別 SQLSTATE `"23503"`） | ドメインセンチネルへ誤変換せず元エラーを保持して返す | 定義済みエラー |
| **Infra (Pure)** | `FromUserDomain` / `ToUserDomain` | 全フィールド有効な `domain.User` の往復変換 | `ID`, `UserHandle`, `Username`, `DisplayName`, `Role`, `CreatedAt` が完全一致し `err == nil` | 正常系 |
| **Infra (Pure)** | `ToUserDomain` | `UserRow.ID.Valid == false` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `FromCredentialDomain` / `ToCredentialDomain` | `LastUsedAt != nil`, `Transports` 複数件, `SignCount: 0` および `SignCount: math.MaxUint32` | 全フィールドが完全一致し `err == nil` | 正常系 / 境界値 |
| **Infra (Pure)** | `FromCredentialDomain` / `ToCredentialDomain` | `LastUsedAt == nil`, `Transports == nil` | `LastUsedAt == nil`, `Transports` が空非 `nil` スライス `[]string{}` となり `err == nil` | 境界値 |
| **Infra (Pure)** | `ToCredentialDomain` | `SignCount < 0` または `SignCount > math.MaxUint32` | `errors.Is(err, domain.ErrInvalidInput) == true` | 境界値 / エラー |
| **Infra (Pure)** | `ToCredentialDomain` | `ID`, `UserID`, `AAGUID` のいずれかが `Valid == false` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `FromChallengeSessionDomain` / `ToChallengeSessionDomain` | `UserID != nil` および `UserID == nil` の往復変換 | `UserID` の有無を含め全フィールドが完全一致し `err == nil` | 正常系 / 境界値 |
| **Infra (Pure)** | `ToChallengeSessionDomain` | `ChallengeSessionRow.ID.Valid == false` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `FromAuthEventDomain` / `ToAuthEventDomain` | `UserID != nil`, `CredentialID != nil`, `ErrorMessage != nil` および各々 `nil` の往復変換 | 全フィールドが完全一致し `err == nil` | 正常系 / 境界値 |
| **Infra (Pure)** | `ToAuthEventDomain` | `AuthEventRow.ID.Valid == false` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `FromSessionDomain` / `ToSessionDomain` | `AMR` 複数件および `AMR == nil` の往復変換 | `AMR == nil` は空非 `nil` スライス `[]string{}` となり、他フィールド完全一致かつ `err == nil` | 正常系 / 境界値 |
| **Infra (Pure)** | `ToSessionDomain` | `SessionRow.ID.Valid == false` または `UserID.Valid == false` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `postgres.Migrate` | `.sql` ファイルが 0 件の空 `fstest.MapFS` | DB アクセス前に `errors.Is(err, domain.ErrInvalidInput) == true` で Fail-fast | 定義済みエラー |

### 5.2 PostgreSQL 16 結合テスト契約（`//go:build integration` / `TEST_DATABASE_URL` 必須）

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **DB Pool** | `postgres.OpenPool` | 有効な `TEST_DATABASE_URL` | 非 `nil` の `*pgxpool.Pool` を返し `pool.Ping(ctx) == nil` | 正常系 |
| **DB Pool** | `postgres.OpenPool` | 不正 URL または到達不能ポートの URL | エラーを返して Fail-fast | 定義済みエラー |
| **Migration** | `postgres.Migrate` | `migrations.Files` を初回適用 → 続けて 2 回目を適用 | 1 回目で 5 テーブル + `schema_migrations` が作成され、2 回目もエラーなく冪等に成功する | 正常系 / 冪等性 |
| **Migration** | `postgres.Migrate` | 構文エラーを含む SQL を含むテスト用 `fs.FS` | エラーを返し、該当バージョンが `schema_migrations` に記録されない（ロールバック） | 定義済みエラー |
| **Health** | `usecase.NewHealthUseCase(pool).Check` | 稼働中 `*pgxpool.Pool` を直接注入 | `domain.HealthStatus{Status: "ok", Service: "auth-server"}` かつ `err == nil` | 正常系 |
| **Health** | `usecase.NewHealthUseCase(pool).Check` | `pool.Close()` 済みの `*pgxpool.Pool` を注入 | 非 `nil` エラーを返す | 定義済みエラー |
| **UserRepo** | `Create` / `FindByID` / `FindByUsername` / `FindByUserHandle` | 新規ユーザーを作成し各検索キーで取得 | 作成時の全フィールドと一致する `*domain.User` を返す | 正常系 |
| **UserRepo** | `Create` | 既存と重複する `username` または重複する `user_handle` | `errors.Is(err, domain.ErrAlreadyExists) == true` | 定義済みエラー |
| **UserRepo** | `FindByID` / `FindByUsername` / `FindByUserHandle` | 未存在の ID / Username / UserHandle | `errors.Is(err, domain.ErrNotFound) == true` | 定義済みエラー |
| **UserRepo** | `ListAll` | 0 件時、および異なる `created_at` を持つ複数ユーザー登録時 | 0 件時は空非 `nil` スライス、複数時は `created_at ASC, id ASC` 順で全件返却 | 空データ / 正常系 |
| **CredRepo** | `Create` / `FindByCredentialID` | 既存ユーザーに紐づく Credential を登録し `CredentialID` で取得 | `SignCount`, `AAGUID`, `Transports`, `BE/BS`, `IsDiscoverable`, `LastUsedAt` 等が完全一致 | 正常系 |
| **CredRepo** | `Create` | 既存と重複する `credential_id` | `errors.Is(err, domain.ErrAlreadyExists) == true` | 定義済みエラー |
| **CredRepo** | `FindByCredentialID` | 未存在の `credential_id` | `errors.Is(err, domain.ErrNotFound) == true` | 定義済みエラー |
| **CredRepo** | `ListByUserID` / `ListAll` | 0 件時、および 2 ユーザーに跨る複数 Credential 登録時 | 0 件時は空非 `nil` スライス、`ListByUserID` は対象ユーザー分のみ、`ListAll` は全件を `created_at ASC, id ASC` 順で返却 | 空データ / 正常系 |
| **CredRepo** | `UpdateUsage` | 既存 `credential_id` に対し `signCount`, `cloneWarning`, `backupState`, `usedAt` を更新 | 対象レコードの各列と `last_used_at` が更新される | 正常系 |
| **CredRepo** | `UpdateUsage` | 未存在の `credential_id` | `errors.Is(err, domain.ErrNotFound) == true` | 定義済みエラー |
| **CredRepo** | `UpdateNickname` | 既存 ID のニックネーム更新、および未存在 ID への更新 | 既存時は更新反映、未存在時は `errors.Is(err, domain.ErrNotFound) == true` | 正常系 / エラー |
| **CredRepo** | `Delete` | 既存 ID の削除 → 同一 ID の再削除 | 1 回目は `err == nil` で削除完了、2 回目は `errors.Is(err, domain.ErrNotFound) == true` | 正常系 / エラー |
| **ChallengeRepo** | `Create` / `ConsumeByID` | `UserID == nil` および `UserID != nil` の有効 Challenge（`expires_at > now`）を作成し消費 | 1 回目は登録内容を返し DB から削除、2 回目（再利用）は `errors.Is(err, domain.ErrChallengeNotFoundOrExpired) == true` | 正常系 / 再利用拒否 |
| **ChallengeRepo** | `ConsumeByID` | 境界値 `expires_at == now`、期限切れ `expires_at < now`、または未存在 ID | いずれも `errors.Is(err, domain.ErrChallengeNotFoundOrExpired) == true` | 境界値 / エラー |
| **ChallengeRepo** | `ConsumeByID`（並行安全性） | 同一の有効 Challenge に対し複数 goroutine（例: 16 並行）から同時呼び出し | 厳密に 1 件のみ成功（`err == nil`）、残り全件が `errors.Is(err, domain.ErrChallengeNotFoundOrExpired) == true` | 並行アトミック契約 |
| **ChallengeRepo** | `ListActive` | 有効（`expires_at > now`）・境界（`expires_at == now`）・期限切れ（`expires_at < now`）が混在、および 0 件時 | 0 件時は空非 `nil` スライス、混在時は有効分のみ `created_at DESC, id DESC` 順で返却 | 空データ / 境界値 |
| **ChallengeRepo** | `DeleteExpired` | 有効（`expires_at > now`）・境界（`expires_at == now`）・期限切れ（`expires_at < now`）が混在 | `expires_at <= now` のみ削除され、`expires_at > now` は残存する | 正常系 / 境界値 |
| **AuthEventRepo** | `Record` / `ListRecent` | 成功イベント（`ErrorMessage == nil`）と失敗イベント（`UserID == nil`, `CredentialID == nil`, `ErrorMessage != nil`）を記録し `limit` 指定取得 | 新しい順（`created_at DESC, id DESC`）で `limit` 件返却、0 件時は空非 `nil` スライス | 正常系 / 空データ |
| **AuthEventRepo** | `ListRecent` | `limit == 0` または `limit == -1` | `errors.Is(err, domain.ErrInvalidInput) == true` | 境界値 / エラー |
| **SessionRepo** | `Create` / `FindValidByID` | 有効セッション（`expires_at > now`）を作成し取得 | `AMR` 等を含む全フィールドが一致する `*domain.Session` を返す | 正常系 |
| **SessionRepo** | `FindValidByID` | 境界値 `expires_at == now`、期限切れ `expires_at < now`、または未存在 ID | いずれも `errors.Is(err, domain.ErrNotFound) == true` | 境界値 / エラー |
| **SessionRepo** | `ListActive` | 有効・期限切れ混在時、および 0 件時 | 0 件時は空非 `nil` スライス、混在時は `expires_at > now` のみ `created_at DESC, id DESC` 順で返却 | 空データ / 境界値 |
| **SessionRepo** | `Delete` | 既存セッション削除 → 同一 ID の再削除 | 1 回目は `err == nil` で削除完了、2 回目は `errors.Is(err, domain.ErrNotFound) == true` | 正常系 / エラー |
