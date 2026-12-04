# FIDO2 / WebAuthn Playground — 構成設計 & 詳細タスク設計（WBS）

> **ステータス**: 構成・技術選定 確定済み（2026-12-04）
> - **Deploy Target**: Mac mini 上の既存 `k3d` クラスタ（`mac-mini-cluster`, OrbStack, `ingress-nginx`）
> - **ローカル永続化**: k3d ノード内マウント済みパス `/app/data/fido2-playground/postgres`
> - **HTTPS / ドメイン**: **Tailscale `serve`（`*.ts.net` + 自動 Let's Encrypt 証明書、外部ポート公開なしの Tailnet 閉域構成）**
> - **関連仕様書**:
>   - 共通 HTTP API レスポンス契約: [api_response_contract.md](./api_response_contract.md)
>   - 登録 BDD 仕様: [registration.feature](../../specs/registration.feature)
>   - 認証 BDD 仕様: [authentication.feature](../../specs/authentication.feature)
>   - Inspector BDD 仕様: [inspector.feature](../../specs/inspector.feature)
>   - 認可 & Step-up BDD 仕様: [authorization_and_stepup.feature](../../specs/authorization_and_stepup.feature)

---

## 1. 要件とゴール整理

### 1.1 目的
FIDO2 および W3C WebAuthentication API（WebAuthn）の仕様・挙動・データ構造を、実際のサービスに近い構成と実機認証器を用いて体系的に復習・検証できる Playground を自宅環境に構築する。

### 1.2 機能スコープ
| 区分 | 要件 | 具体的な検証内容 |
| :--- | :--- | :--- |
| **FIDO2 Identity 登録** | 実サービスに近い登録フロー | ユーザー登録（`userHandle` による PII 分離）＋複数認証器の登録・管理。`residentKey` / `userVerification` / `authenticatorAttachment` / `attestation` オプションを切り替えて挙動差を観測 |
| **2パターンの認証** | Discoverable & Non-discoverable 両対応 | **① ID 入力なし（Discoverable / Passkey）**: `allowCredentials` 空で `userHandle` からユーザー特定（Modal UI + Conditional UI）<br>**② ID 入力あり（通常 FIDO2）**: Username 指定で `allowCredentials` を返し、登録済み認証器で署名検証 |
| **対象認証器** | クロスプラットフォーム実機認証器 | **USB Security Key**（CTAP2 over USB HID）および **iPhone（BLE / Hybrid Transport: caBLE v2）** |
| **Storage 可視化** | Backend Storage & 登録状況の確認 UI | DB 内の Users / Credentials（COSE 公開鍵・AAGUID・`sign_count`・`BE`/`BS` フラグ・`transports`）/ Active Challenges / Ceremony ログを Frontend から閲覧・管理 |
| **発展系（認証認可）** | 通常 Web サービス相当の認証・認可 | Auth Server（IdP）と App Server（Resource Server）を分離し、JWT（JWKS 検証）・RBAC・Step-up 認証（重要操作時の `UV=required` 再認証）を実施 |

---

## 2. WebAuthn × 自宅 k3d × iPhone（BLE）における設計前提

- **HTTPS（信頼された証明書）と有効なドメイン名（RP ID）**:
  - WebAuthn は IP アドレス直打ち不可かつ信頼された HTTPS（Secure Context）必須。特に iPhone（BLE / Hybrid Transport）では、`localhost` や未信頼証明書だと Passkey 保存・Hybrid 認証が制限される。
  - 本構成では **`tailscale serve`（`mac-mini.<tailnet>.ts.net` + Let's Encrypt 自動証明書）** を採用し、外部へのポート公開を一切行わずに Tailnet 閉域（自宅 LAN 内ダイレクト通信）で実サービスと同等の HTTPS 環境を実現する。
- **BLE / Hybrid Transport（caBLE v2）の動作前提**:
  - BLE を近接検証に使用し、暗号化メッセージ交換は Apple / Google 提供のトンネルサーバーを経由する。自宅クラスタ自体の外部公開は不要だが、テスト端末（PC / iPhone）双方で Bluetooth ON ＋ インターネット接続が必要。
- **同一 Origin ルーティング（CORS / Cookie 簡素化）**:
  - `ingress-nginx` で単一ドメイン配下（`/` → Frontend, `/api/auth/*` & `/api/inspector/*` → Auth Server, `/api/app/*` → App Server）にルーティングし、CORS や Cross-Site Cookie の複雑さを排除する（KISS）。

---

## 3. 技術選定

| レイヤー | 採用技術 | 選定理由 |
| :--- | :--- | :--- |
| **Frontend** | **TypeScript + React (Vite)**<br>（Nginx 静的配信） | ・言語レベルで `interface` と厳密な静的型付けを持ち、Clean Architecture の抽象と具象の分離が明確<br>・ブラウザ標準 WebAuthn 型（`lib.dom.d.ts`）をそのまま扱える<br>・**生 `navigator.credentials.create/get` を薄い Adapter で直接呼び出す**ことで WebAuthn API 本来の学習効果を最大化<br>・SSR 不要の静的 SPA とし Backend との境界を明確化 |
| **Backend**<br>(Auth / App) | **Go (1.23+)**<br>・`net/http`（標準 ServeMux）<br>・`github.com/go-webauthn/webauthn`<br>・`jackc/pgx/v5`<br>・`golang-jwt/jwt/v5`（Milestone 3） | ・Go 標準ルーターにより余計なフレームワーク依存を排除（KISS）<br>・`go-webauthn/webauthn` により W3C WebAuthn L2/L3・Discoverable・BE/BS フラグ・AAGUID・Hybrid 検証に対応<br>・検証前後の `ClientDataJSON` / `AuthenticatorData` をデコードし観測ログとして DB 保存する構造を追加 |
| **Database** | **PostgreSQL 16**<br>（StatefulSet + ローカル PV） | ・JSONB（Ceremony 詳細ログ等）・`BYTEA`（`credential_id`, COSE 公開鍵）・配列型（`transports`）を自然に保持可能<br>・Frontend からの読み取りは Auth Server の Inspector Read API 経由（JSON）で安全かつ構造化して提供 |
| **Challenge Store** | **PostgreSQL (`webauthn_challenges` テーブル)** | ・Redis を別立てせず構成をシンプルに保つ（KISS）<br>・発行済み・待機中の Challenge を Frontend の Inspector 画面からそのまま観察可能<br>・`ChallengeRepository` interface で抽象化 |
| **Deploy Target** | **自宅 k3d Cluster (Mac mini / OrbStack)**<br>・Kustomize (`base/` + `overlays/home-k8s/`)<br>・ローカル永続化（`/app/data/fido2-playground/postgres`） | ・既存 `mac-mini-cluster` の `ingress-nginx` とマウント済み `/app/data` をそのまま活用<br>・開発時は `docker compose` で高速反復し、k3d へは `k3d image import` + Kustomize でデプロイ |

---

## 4. システム全体構成図

### 4.1 ネットワーク & デプロイ構成（自宅 k3d Cluster）

```mermaid
flowchart TD
    subgraph Client["クライアント端末（自宅 LAN / Tailnet 閉域）"]
        Browser["PC ブラウザ (Chrome / Safari)"]
        USBKey["USB Security Key (CTAP2 / USB HID)"]
        iPhone["iPhone (BLE + Hybrid Transport)"]
        Browser <-->|"USB HID"| USBKey
        Browser <-->|"QR + BLE / Hybrid"| iPhone
    end

    subgraph MacMiniHost["Mac mini ホスト"]
        TS["tailscale serve (HTTPS 終端: mac-mini.<tailnet>.ts.net)"]
        PV["ホスト永続化ディレクトリ (/app/data マウント元)"]
    end

    subgraph K8s["k3d Cluster: mac-mini-cluster (Namespace: fido2-playground)"]
        Ingress["ingress-nginx (単一 Origin パスルーティング)"]

        subgraph Phase1["Milestone 1: Core FIDO2 Playground"]
            FE["Frontend Pod (Nginx + Vite React SPA)"]
            AuthSrv["Auth Server Pod (Go: WebAuthn + Session + Inspector API)"]
            PG["PostgreSQL 16 StatefulSet"]
        end

        subgraph Phase2["Milestone 3: 発展系 認証認可"]
            AppSrv["App Server Pod (Go: Protected Resource + RBAC + Step-up)"]
        end

        Ingress -->|"/"| FE
        Ingress -->|"/api/auth/*, /api/inspector/*, /.well-known/jwks.json"| AuthSrv
        Ingress -->|"/api/app/*"| AppSrv

        AuthSrv -->|"SQL (pgx)"| PG
        AppSrv -->|"JWKS 公開鍵取得 (HTTP)"| AuthSrv
    end

    Browser -->|"HTTPS (LAN Direct)"| TS
    TS -->|"HTTP 127.0.0.1:80"| Ingress
    PG ---|"PVC (/app/data/fido2-playground/postgres)"| PV
```

### 4.2 認証フロー比較（Discoverable vs ID 指定）

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant FE as Frontend (Browser)
    participant Auth as 認証器 (USB Key / iPhone)
    participant Srv as Auth Server (Go)
    participant DB as PostgreSQL

    Note over User,DB: パターン A: Discoverable Credential 認証（ID 入力なし / Passkey）
    User->>FE: 「Passkey でログイン」クリック（ID 未入力）
    FE->>Srv: POST /api/auth/login/discoverable/begin
    Srv->>DB: Challenge 保存 (ceremony_type=authentication_discoverable)
    Srv-->>FE: PublicKeyCredentialRequestOptions (allowCredentials=[])
    FE->>Auth: navigator.credentials.get(options)
    Auth-->>FE: Assertion (credentialId, userHandle, authenticatorData, signature)
    FE->>Srv: POST /api/auth/login/discoverable/finish
    Srv->>DB: userHandle & credentialId で検索 + Challenge 消費
    Srv->>Srv: 署名・Origin・RPID・SignCount 検証
    Srv->>DB: sign_count 更新 + auth_events 記録 + session 発行
    Srv-->>FE: 200 OK (Set-Cookie + Ceremony Debug Trace)

    Note over User,DB: パターン B: 通常 FIDO2 認証（ID 指定あり / Non-discoverable 対応）
    User->>FE: Username 入力 → 「ID 指定でログイン」クリック
    FE->>Srv: POST /api/auth/login/usernamed/begin {username}
    Srv->>DB: User & 登録済み Credentials 取得 + Challenge 保存
    Srv-->>FE: PublicKeyCredentialRequestOptions (allowCredentials=[cred1, cred2...])
    FE->>Auth: navigator.credentials.get(options)
    Auth-->>FE: Assertion (credentialId, authenticatorData, signature)
    FE->>Srv: POST /api/auth/login/usernamed/finish
    Srv->>DB: Challenge 消費 + Credential 取得
    Srv->>Srv: 署名・Origin・RPID・SignCount 検証
    Srv->>DB: sign_count 更新 + auth_events 記録 + session 発行
    Srv-->>FE: 200 OK (Set-Cookie + Ceremony Debug Trace)
```

---

## 5. Clean Architecture 設計（層境界・公開インターフェース）

過剰な抽象化を避け、**I/O と変換ロジック（純粋関数）を分離**したシンプルな層構成を採用する。

### 5.1 ディレクトリ構成（モノレポ）
```text
fido2-playground/
├── backend/
│   ├── auth-server/
│   │   ├── cmd/server/main.go
│   │   ├── migrations/              # SQL マイグレーション (embed)
│   │   └── internal/
│   │       ├── domain/              # ドメインモデル & 公開 Interface
│   │       ├── usecase/             # ビジネスロジック
│   │       ├── infrastructure/
│   │       │   ├── postgres/        # DB I/O + DTO⇔Domain 純粋変換関数
│   │       │   ├── webauthn/        # go-webauthn Adapter + Trace デコーダ
│   │       │   └── token/           # JWT 署名 / JWKS (Milestone 3)
│   │       └── presentation/http/   # Handler, Request/Response DTO, Router
│   └── app-server/                  # Milestone 3: 保護リソースサーバー (Go)
├── frontend/
│   └── src/
│       ├── domain/                  # 型定義 & Gateway / WebAuthnClient Interface
│       ├── usecase/                 # 登録・認証・検査 UseCase（DOM 非依存）
│       ├── infrastructure/          # Fetch Gateway & 生 WebAuthn API Adapter
│       └── presentation/            # React Components / Pages / Hooks
├── deploy/
│   ├── docker-compose.yml           # ローカル開発用
│   └── k8s/
│       ├── base/                    # 共通 K8s マニフェスト
│       └── overlays/home-k8s/       # k3d ローカル PV / Ingress 設定
├── specs/                           # タスク別 Server Response Level BDD (.feature)
└── docs/
    └── designs/                     # 全体設計書・各 Feature 詳細設計書
```

### 5.2 主要ドメインモデル & 公開 Interface（Auth Server: Go）
```go
// internal/domain/models.go
type User struct {
    ID          uuid.UUID
    UserHandle  []byte // 64-byte random (PII 非含有)
    Username    string
    DisplayName string
    Role        string // "user" | "admin"
    CreatedAt   time.Time
}

type Credential struct {
    ID              uuid.UUID
    UserID          uuid.UUID
    CredentialID    []byte
    PublicKey       []byte // COSE format
    AttestationType string
    AAGUID          uuid.UUID
    SignCount       uint32
    CloneWarning    bool
    Transports      []string
    BackupEligible  bool // BE flag
    BackupState     bool // BS flag
    IsDiscoverable  bool
    Nickname        string
    CreatedAt       time.Time
    LastUsedAt      *time.Time
}

type ChallengeSession struct {
    ID           uuid.UUID
    CeremonyType string // "registration" | "authentication_discoverable" | "authentication_usernamed" | "step_up"
    UserID       *uuid.UUID
    Challenge    string
    SessionData  []byte // JSON
    ExpiresAt    time.Time
    CreatedAt    time.Time
}

type AuthEvent struct {
    ID             uuid.UUID
    EventType      string
    UserID         *uuid.UUID
    CredentialID   []byte
    Status         string // "success" | "failure"
    ErrorMessage   *string
    CeremonyDetail []byte // JSONB: ClientDataJSON, AuthData Flags (UP/UV/BE/BS/AT/ED), SignCount diff
    CreatedAt      time.Time
}

type Session struct {
    ID           uuid.UUID
    UserID       uuid.UUID
    CredentialID []byte
    AMR          []string // e.g. ["fido2", "uv"]
    ExpiresAt    time.Time
    CreatedAt    time.Time
}
```

```go
// internal/domain/ports.go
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

### 5.3 Frontend 公開 Interface（TypeScript + React）
```typescript
// src/domain/ports.ts
export interface WebAuthnClient {
  isSupported(): boolean;
  isConditionalMediationAvailable(): Promise<boolean>;
  createCredential(options: PublicKeyCredentialCreationOptionsJSON): Promise<RegistrationResponseJSON>;
  getAssertion(
    options: PublicKeyCredentialRequestOptionsJSON,
    mediation?: CredentialMediationRequirement
  ): Promise<AuthenticationResponseJSON>;
}

export interface AuthGateway {
  beginRegistration(req: BeginRegistrationRequest): Promise<BeginRegistrationResponse>;
  finishRegistration(req: FinishRegistrationRequest): Promise<CeremonyResult>;
  beginDiscoverableLogin(): Promise<BeginLoginResponse>;
  finishDiscoverableLogin(req: FinishLoginRequest): Promise<CeremonyResult>;
  beginUsernamedLogin(username: string): Promise<BeginLoginResponse>;
  finishUsernamedLogin(req: FinishLoginRequest): Promise<CeremonyResult>;
  getCurrentSession(): Promise<SessionInfo | null>;
  logout(): Promise<void>;
}

export interface InspectorGateway {
  fetchOverview(): Promise<StorageOverview>;
  fetchEvents(limit: number): Promise<AuthEventRecord[]>;
  renameCredential(id: string, nickname: string): Promise<void>;
  deleteCredential(id: string): Promise<void>;
}
```

---

## 6. DB スキーマ設計（PostgreSQL 16）

```mermaid
erDiagram
    users ||--o{ webauthn_credentials : "has"
    users ||--o{ webauthn_challenges : "initiates"
    users ||--o{ sessions : "owns"
    users ||--o{ auth_events : "records"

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

## 7. API エンドポイント & Frontend 画面構成

### 7.1 API エンドポイント一覧
| 種別 | Method & Path | 役割 | Milestone |
| :--- | :--- | :--- | :---: |
| Registration | `POST /api/auth/register/begin` | ユーザー新規/既存確認＋Challenge 発行＋CreationOptions 返却 | M1 |
| Registration | `POST /api/auth/register/finish` | Attestation 検証＋Credential 保存＋Ceremony 詳細返却 | M1 |
| Login (Discoverable) | `POST /api/auth/login/discoverable/begin` | ID 指定なし Challenge 発行（`allowCredentials: []`） | M1 |
| Login (Discoverable) | `POST /api/auth/login/discoverable/finish` | `userHandle` によるユーザー特定＋Assertion 検証＋Session 発行 | M1 |
| Login (Usernamed) | `POST /api/auth/login/usernamed/begin` | Username から `allowCredentials` 構築＋Challenge 発行 | M1 |
| Login (Usernamed) | `POST /api/auth/login/usernamed/finish` | Assertion 検証＋`sign_count` 更新＋Session 発行 | M1 |
| Session | `GET /api/auth/me` / `POST /api/auth/logout` | 現在のログイン状態取得 / ログアウト | M1 |
| Inspector | `GET /api/inspector/overview` | Users / Credentials / Active Challenges / Active Sessions 一括取得 | M1 |
| Inspector | `GET /api/inspector/events` | 最近の WebAuthn Ceremony ログ（デコード済みフラグ等）取得 | M1 |
| Inspector | `PATCH /api/inspector/credentials/{id}` | 認証器ニックネーム変更 | M1 |
| Inspector | `DELETE /api/inspector/credentials/{id}` | 登録済み Credential 削除 | M1 |
| AuthZ / Token | `GET /.well-known/jwks.json` | App Server 向け JWT 検証用公開鍵セット | M3 |
| AuthZ / Token | `POST /api/auth/token` | ログイン済み Session から短命 JWT Access Token 発行 | M3 |
| Step-up Auth | `POST /api/auth/step-up/begin`, `/finish` | 重要操作前の `UV=required` 再認証（`amr` 強化済みトークン発行） | M3 |
| Protected App | `GET /api/app/profile`, `GET /api/app/admin/audit`, `POST /api/app/sensitive-action` | App Server（Go）による JWT 検証・RBAC・Step-up 認可エンドポイント | M3 |

### 7.2 Frontend 画面構成（4タブ構成）
1. **Register タブ**: ユーザー作成・追加認証器登録、WebAuthn オプション切替（`residentKey`, `userVerification`, `authenticatorAttachment`, `attestation`）、送受信 JSON・Flags デコード表示
2. **Authenticate タブ**: Discoverable（Modal & Conditional UI）と ID 指定認証の 2 モード切替、`allowCredentials` 可視化、ログインセッション表示
3. **Storage Inspector タブ**: `Users` / `Credentials` / `Active Challenges` / `Sessions` / `Auth Events` の閲覧、COSE 公開鍵・AAGUID・`sign_count`・`BE`/`BS`・`transports` 表示、リネーム・削除、待機中 Challenge 検証モード
4. **Protected App タブ（Milestone 3）**: JWT Claims 可視化、一般 API / Admin API / Step-up 必須 API の呼び出し検証

---

## 8. 環境変数仕様（機密値ハードコード禁止）

| 対象 | 環境変数キー | 用途 | 格納先（k8s） |
| :--- | :--- | :--- | :--- |
| Auth Server | `APP_PORT` | Listen ポート（例: `8080`） | ConfigMap |
| Auth Server | `WEBAUTHN_RP_ID` | RP ID ドメイン（例: `mac-mini.<tailnet>.ts.net`） | ConfigMap |
| Auth Server | `WEBAUTHN_RP_DISPLAY_NAME` | RP 表示名（例: `FIDO2 Playground`） | ConfigMap |
| Auth Server | `WEBAUTHN_RP_ORIGINS` | 許可 Origin（カンマ区切り、例: `https://mac-mini.<tailnet>.ts.net`） | ConfigMap |
| Auth Server | `COOKIE_SECURE` | k3d 本番は `true`（ローカル `localhost` HTTP 時のみ `false`） | ConfigMap |
| Auth Server | `DATABASE_URL` | PostgreSQL 接続文字列 | **Secret** |
| Auth Server | `JWT_PRIVATE_KEY_PEM` | Milestone 3: JWT 署名秘密鍵（Ed25519 / RSA） | **Secret** |
| App Server | `AUTH_JWKS_URL` | Milestone 3: Auth Server の JWKS 取得先 URL | ConfigMap |

---

## 9. 詳細タスク設計（WBS）

- **Milestone 0**:
  - `[Task-01]` モノレポ初期化・ローカル開発環境構築
- **Milestone 1（Core FIDO2 Playground）**:
  - `[Task-02]` Auth Server 基盤・DB スキーマ・Repository 層実装（Go）
  - `[Task-03]` FIDO2 登録（Registration / Attestation）API 実装（Go） → [registration.feature](../../specs/registration.feature)
  - `[Task-04]` FIDO2 認証（Discoverable & ID 指定）& セッション API 実装（Go） → [authentication.feature](../../specs/authentication.feature)
  - `[Task-05]` Storage Inspector API 実装（Go） → [inspector.feature](../../specs/inspector.feature)
  - `[Task-06]` Frontend 基盤・WebAuthn クライアント層・登録/認証 UI 実装（TypeScript + React）
  - `[Task-07]` Frontend Storage Inspector UI 実装（TypeScript + React）
- **Milestone 2（自宅 k3d デプロイ & 実機検証）**:
  - `[Task-08]` コンテナイメージビルド & k3d マニフェスト（ローカル永続化・Tailscale HTTPS）構築
  - `[Task-09]` 実機 E2E 検証シナリオ実施（USB Security Key & iPhone BLE / Hybrid）
- **Milestone 3（発展系：Web サービス認証認可）**:
  - `[Task-10]` Auth Server 認可基盤拡張（JWT 発行・JWKS・RBAC・Step-up 認証） → [authorization_and_stepup.feature](../../specs/authorization_and_stepup.feature)
  - `[Task-11]` Application Server（Go）実装 & 認証認可連携 UI / k3d 拡張 → [authorization_and_stepup.feature](../../specs/authorization_and_stepup.feature)
