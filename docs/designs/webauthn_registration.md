# FIDO2 / WebAuthn 登録 API 詳細設計書 (`webauthn_registration`)

> **対象スコープ**: Auth Server (`backend/auth-server`, Go 1.27.5) における FIDO2 Registration / Attestation API（`POST /api/auth/register/begin`, `POST /api/auth/register/finish`）の Clean Architecture 設計、`github.com/go-webauthn/webauthn` Adapter と純粋デコーダ（`ClientDataJSON` / `AuthenticatorData` フラグ）、`RegistrationUseCase`、HTTP Presentation 層（Handler・DTO・エラーマッピング・Router 登録）、`cmd/server/main.go` への実配線、および既存 BDD 仕様との整合レビュー
> **関連仕様書**:
> - 全体構成・WBS: [architecture_and_wbs.md](./architecture_and_wbs.md)
> - 共通 HTTP API 契約: [api_response_contract.md](./api_response_contract.md)
> - ストレージ基盤・ドメイン層設計: [auth_storage_and_domain.md](./auth_storage_and_domain.md)
> - 登録 BDD 仕様: [registration.feature](../../specs/registration.feature)

---

## 1. システム構造図 (Mermaid)

### 1.1 コンポーネント構成と依存方向

```mermaid
flowchart TD
    Main["cmd/server/main.go (Composition Root)"]
    Config["internal/config (Config / Load)"]
    Presentation["internal/presentation/http (Router / RegistrationHandler / DTO / MapErrorToHTTP)"]
    UseCase["internal/usecase (HealthUseCase / RegistrationUseCase / Pure Validators)"]
    Domain["internal/domain (Models / Errors / Repository Ports / RegistrationProvider / UseCases)"]
    WebAuthnAdapter["internal/infrastructure/webauthn (RegistrationProvider Adapter / Pure Mappers)"]
    WebAuthnDecoder["internal/infrastructure/webauthn (Pure ClientDataJSON & AuthenticatorData Decoder)"]
    PostgresRepo["internal/infrastructure/postgres (User / Credential / Challenge / AuthEvent Repositories)"]
    GoWebAuthn["github.com/go-webauthn/webauthn v0.18.2"]
    PG[("PostgreSQL 16")]

    Main --> Config
    Main --> Presentation
    Main --> UseCase
    Main --> WebAuthnAdapter
    Main --> PostgresRepo

    Presentation --> Domain
    UseCase --> Domain
    WebAuthnAdapter --> Domain
    WebAuthnAdapter --> WebAuthnDecoder
    WebAuthnAdapter --> GoWebAuthn
    WebAuthnDecoder --> Domain
    PostgresRepo --> Domain
    PostgresRepo --> PG
```

- **依存方向の厳格化**: `internal/domain` は Go 1.27.5 標準ライブラリ（`context`, `errors`, `time`, `uuid`）のみに依存し、外部パッケージ（`go-webauthn`, `pgx` 等）を一切 import しない。
- **`UseCase` 層の SDK 非依存化**: `internal/usecase` は `domain.RegistrationProvider` ポートのみに依存し、`go-webauthn` の具象型を一切参照しない。
- **I/O・SDK と純粋ロジックの分離**:
  - `internal/infrastructure/webauthn` 内で、`ClientDataJSON` / `AuthenticatorData` バイナリデコードおよびオプション変換を外部 I/O 非依存の純粋関数として分離する。
  - `internal/presentation/http` 内で、DTO ⇔ ドメイン変換およびドメインエラー ⇔ HTTP ステータス/エラーコード変換を純粋関数として分離する。

### 1.2 Registration Begin / Finish シーケンス

```mermaid
sequenceDiagram
    participant Client as クライアント / 仮想認証器
    participant HTTP as Presentation HTTP
    participant UC as RegistrationUseCase
    participant WA as WebAuthn Provider Adapter
    participant DB as PostgreSQL Repositories

    Note over Client,DB: 1. POST /api/auth/register/begin
    Client->>HTTP: JSON (username, displayName, nickname, options)
    HTTP->>UC: Begin(ctx, BeginRegistrationInput)
    UC->>UC: ValidateBeginRegistrationInput (Fail-fast)
    alt 必須欠落・不正列挙値
        UC-->>HTTP: ErrInvalidInput
        HTTP-->>Client: 400 invalid_request
    end
    UC->>DB: Users.FindByUsername(username)
    alt 新規ユーザー (ErrNotFound)
        UC->>UC: 64-byte crypto/rand userHandle 生成 (PII 非含有)
        UC->>DB: Users.Create(user)
    else 既存ユーザー
        UC->>DB: Credentials.ListByUserID(user.ID)
    end
    UC->>WA: BeginRegistration(user, existingCredentials, opts)
    WA-->>UC: challenge, publicKeyOptionsJSON, webauthnSessionJSON
    UC->>DB: Challenges.Create(ceremony_type="registration", user_id, session_data, expires_at)
    UC-->>HTTP: BeginRegistrationResult (challengeId, publicKeyOptions)
    HTTP-->>Client: 200 OK { challengeId, publicKey }

    Note over Client,DB: 2. POST /api/auth/register/finish
    Client->>HTTP: JSON { challengeId, credential }
    HTTP->>UC: Finish(ctx, FinishRegistrationInput)
    UC->>DB: Challenges.ConsumeByID(challengeId, now)
    alt 未存在 / 期限切れ / 消費済み / Ceremony種別不一致
        UC-->>HTTP: ErrChallengeNotFoundOrExpired
        HTTP-->>Client: 400 invalid_or_expired_challenge
    end
    UC->>DB: Users.FindByID(challenge.UserID)
    UC->>WA: VerifyRegistration(user, webauthnSessionJSON, attestationPayload)
    alt Attestation 検証失敗 (Origin / RP ID / Challenge / 署名 / UV 不正等)
        WA-->>UC: (partialTrace, ErrWebAuthnVerificationFailed)
        UC->>DB: AuthEvents.Record(register_finish, failure, errorMessage, ceremonyDetail)
        UC-->>HTTP: ErrWebAuthnVerificationFailed
        HTTP-->>Client: 400 webauthn_verification_failed
    end
    WA-->>UC: VerifiedRegistrationCredential + RegistrationCeremonyTrace
    UC->>DB: Credentials.Create(cred)
    alt 既登録 credential_id 重複 (ErrAlreadyExists)
        UC->>DB: AuthEvents.Record(register_finish, failure, "credential already exists", ceremonyDetail)
        UC-->>HTTP: ErrAlreadyExists
        HTTP-->>Client: 409 credential_already_exists
    end
    UC->>DB: AuthEvents.Record(register_finish, success, nil, ceremonyDetail)
    UC-->>HTTP: FinishRegistrationResult (user, credential, ceremonyTrace)
    HTTP-->>Client: 201 Created { user, credential, ceremonyTrace }
```

---

## 2. 依存パッケージ選定（最新安定版・一次情報ベース）

| 区分 | パッケージ / ランタイム | 採用バージョン | 選定根拠（一次情報・KISS 基準） |
| :--- | :--- | :--- | :--- |
| **Go Toolchain** | Go | `1.27.5` | 既存 `backend/auth-server/go.mod` に準拠。標準ライブラリ `uuid` を継続利用し、`internal/domain` の外部依存ゼロを維持。 |
| **WebAuthn RP Library** | `github.com/go-webauthn/webauthn` | `v0.18.2` | 2026-09-19 リリース、2026-12 時点の公式最新安定版（Go 1.27+ 公式サポート、W3C WebAuthn L2/L3・BE/BS フラグ・AAGUID・Hybrid Transport 対応）。`webauthn.Config` では `v0.18` の Safari/WebKit 等による未要求クライアント拡張返却エラーを防ぐため `ExtensionsUnsolicitedOutputPolicy: protocol.UnsolicitedOutputPolicyIgnore` を明示設定する。 |
| **追加の CBOR / 外部検証ライブラリ** | 直接依存は追加しない | — | Attestation CBOR パースおよび COSE 署名検証は `go-webauthn/webauthn` に委譲し、`ClientDataJSON` / `AuthenticatorData` の純粋デコードは Go 標準ライブラリ（`encoding/json`, `encoding/binary`, `uuid`）のみで完結させる（KISS）。 |

---

## 3. レイヤー別インターフェース・型定義

### 3.1 Domain 層 (`internal/domain`)

既存の `internal/domain/health.go` および `internal/domain/ports.go` は一切変更しない（非破壊）。`errors.go` と `models.go` への非破壊な定数・エラー追加、および `registration.go` の新規作成のみを行う。

#### (1) センチネルエラー追加 (`internal/domain/errors.go`)

```go
package domain

import "errors"

var (
	ErrNotFound                   = errors.New("resource not found")
	ErrAlreadyExists              = errors.New("resource already exists")
	ErrChallengeNotFoundOrExpired = errors.New("challenge not found or expired")
	ErrInvalidInput               = errors.New("invalid input")
	ErrWebAuthnVerificationFailed = errors.New("webauthn verification failed")
)
```

#### (2) イベント種別定数追加 (`internal/domain/models.go`)

既存定数・構造体は維持し、以下を追加する。

```go
const (
	AuthEventTypeRegisterFinish = "register_finish"
)
```

#### (3) Registration ドメインモデル & ポート (`internal/domain/registration.go`)

```go
package domain

import (
	"context"
	"uuid"
)

type ResidentKeyRequirement string

const (
	ResidentKeyRequired    ResidentKeyRequirement = "required"
	ResidentKeyPreferred   ResidentKeyRequirement = "preferred"
	ResidentKeyDiscouraged ResidentKeyRequirement = "discouraged"
)

type UserVerificationRequirement string

const (
	UserVerificationRequired    UserVerificationRequirement = "required"
	UserVerificationPreferred   UserVerificationRequirement = "preferred"
	UserVerificationDiscouraged UserVerificationRequirement = "discouraged"
)

type AuthenticatorAttachment string

const (
	AuthenticatorAttachmentUnspecified   AuthenticatorAttachment = "unspecified"
	AuthenticatorAttachmentPlatform      AuthenticatorAttachment = "platform"
	AuthenticatorAttachmentCrossPlatform AuthenticatorAttachment = "cross-platform"
)

type AttestationPreference string

const (
	AttestationNone       AttestationPreference = "none"
	AttestationIndirect   AttestationPreference = "indirect"
	AttestationDirect     AttestationPreference = "direct"
	AttestationEnterprise AttestationPreference = "enterprise"
)

type ClientDataTrace struct {
	Type        string
	Challenge   string
	Origin      string
	CrossOrigin bool
}

type AuthenticatorFlags struct {
	UP bool
	UV bool
	BE bool
	BS bool
	AT bool
	ED bool
}

type AuthenticatorDataTrace struct {
	RPIDHash  []byte
	Flags     AuthenticatorFlags
	SignCount uint32
	AAGUID    *uuid.UUID
}

type RegistrationCeremonyTrace struct {
	ClientData        *ClientDataTrace
	Flags             *AuthenticatorFlags
	RPIDHash          []byte
	SignCount         uint32
	AAGUID            *uuid.UUID
	AttestationFormat string
}

type RegistrationOptions struct {
	ResidentKey             ResidentKeyRequirement
	UserVerification        UserVerificationRequirement
	AuthenticatorAttachment AuthenticatorAttachment
	Attestation             AttestationPreference
}

type RegistrationBeginOutput struct {
	Challenge        string
	PublicKeyOptions []byte
	SessionData      []byte
}

type VerifiedRegistrationCredential struct {
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          uuid.UUID
	SignCount       uint32
	Transports      []string
	BackupEligible  bool
	BackupState     bool
}

type RegistrationVerifyOutput struct {
	Credential    VerifiedRegistrationCredential
	CeremonyTrace RegistrationCeremonyTrace
}

// RegistrationProvider abstracts WebAuthn registration ceremony creation and attestation verification.
// On verification failure, VerifyRegistration returns an error wrapping ErrWebAuthnVerificationFailed
// and populates RegistrationVerifyOutput.CeremonyTrace (and Credential.CredentialID when parseable)
// so callers can record diagnostic audit events.
type RegistrationProvider interface {
	BeginRegistration(user User, existingCredentials []Credential, opts RegistrationOptions) (RegistrationBeginOutput, error)
	VerifyRegistration(user User, sessionData []byte, attestationPayload []byte) (RegistrationVerifyOutput, error)
}

type BeginRegistrationInput struct {
	Username                string
	DisplayName             string
	Nickname                string
	ResidentKey             ResidentKeyRequirement
	UserVerification        UserVerificationRequirement
	AuthenticatorAttachment AuthenticatorAttachment
	Attestation             AttestationPreference
}

type BeginRegistrationResult struct {
	ChallengeID      uuid.UUID
	PublicKeyOptions []byte
}

type FinishRegistrationInput struct {
	ChallengeID        uuid.UUID
	AttestationPayload []byte
}

type FinishRegistrationResult struct {
	User          User
	Credential    Credential
	CeremonyTrace RegistrationCeremonyTrace
}

type RegistrationUseCase interface {
	Begin(ctx context.Context, input BeginRegistrationInput) (BeginRegistrationResult, error)
	Finish(ctx context.Context, input FinishRegistrationInput) (FinishRegistrationResult, error)
}
```

### 3.2 Infrastructure 層 (`internal/infrastructure/webauthn`)

SDK 通信/検証（`provider.go`）と、W3C 仕様に基づく純粋デコード/マッピング処理（`decoder.go`, `mapper.go`）を分離する。

#### (1) 純粋デコーダ (`internal/infrastructure/webauthn/decoder.go`)

Go 標準ライブラリおよび `internal/domain` のみに依存する純粋関数群。

```go
package webauthn

import "fido2-playground/backend/auth-server/internal/domain"

// DecodeClientDataJSON decodes raw UTF-8 clientDataJSON bytes and validates required fields (type, challenge, origin).
func DecodeClientDataJSON(raw []byte) (domain.ClientDataTrace, error)

// DecodeAuthenticatorFlags extracts W3C WebAuthn §6.1 bit flags (UP, UV, BE, BS, AT, ED) from the flags byte.
func DecodeAuthenticatorFlags(b byte) domain.AuthenticatorFlags

// DecodeAuthenticatorData decodes raw binary authenticatorData (minimum 37 bytes; >=55 bytes + credIDLen when AT=true).
func DecodeAuthenticatorData(raw []byte) (domain.AuthenticatorDataTrace, error)
```

#### (2) 純粋オプション・Descriptor 変換 (`internal/infrastructure/webauthn/mapper.go`)

```go
package webauthn

import (
	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/go-webauthn/webauthn/protocol"
)

func BuildAuthenticatorSelection(opts domain.RegistrationOptions) (protocol.AuthenticatorSelection, error)
func MapConveyancePreference(pref domain.AttestationPreference) (protocol.ConveyancePreference, error)
func ToCredentialDescriptors(creds []domain.Credential) []protocol.CredentialDescriptor
```

#### (3) `go-webauthn` Adapter (`internal/infrastructure/webauthn/provider.go`)

```go
package webauthn

import (
	"time"

	"fido2-playground/backend/auth-server/internal/domain"
)

type Config struct {
	RPID          string
	RPDisplayName string
	RPOrigins     []string
	Timeout       time.Duration
}

// NewRegistrationProvider initializes github.com/go-webauthn/webauthn and returns domain.RegistrationProvider (Fail-fast).
func NewRegistrationProvider(cfg Config) (domain.RegistrationProvider, error)
```

- **Adapter 動作契約**:
  - `NewRegistrationProvider`: `RPID`, `RPDisplayName`, `RPOrigins` の必須検証および `webauthn.New(...)` の初期化エラーを Fail-fast で返す。`ExtensionsUnsolicitedOutputPolicy` に `protocol.UnsolicitedOutputPolicyIgnore` を設定する。
  - `BeginRegistration`: `webauthn.User` アダプタ（`WebAuthnID()` に `user.UserHandle` を返却、`EncodeUserIDAsString: false` により `protocol.URLEncodedBase64` として Base64URL パディングなしエンコード）を構築し、`WithAuthenticatorSelection`・`WithConveyancePreference`・（既存認証器が存在する場合のみ）`WithExclusions` を指定して `BeginRegistration` を実行する。`creation.Response`（`PublicKeyCredentialCreationOptions`）を JSON 化して `PublicKeyOptions` に、`*webauthn.SessionData` を JSON 化して `SessionData` に返す。
  - `VerifyRegistration`:
    1. `protocol.ParseCredentialCreationResponseBytes(attestationPayload)` でクライアント応答をパースする。
    2. パース成功時点で `DecodeClientDataJSON`（`Raw.RegistrationResponse.ClientDataJSON`）および `DecodeAuthenticatorData`（`Response.AttestationObject.RawAuthData`）を実行し、`RegistrationCeremonyTrace`（`ClientData`, `Flags`, `RPIDHash`, `SignCount`, `AAGUID`, `AttestationFormat`）を構築する。
    3. `sessionData` を `webauthn.SessionData` へアンマーシャルし、`webAuthn.CreateCredential(userAdapter, session, parsedResponse)` を実行して Origin / RP ID / Challenge / Attestation 署名 / UV 要件等を検証する。
    4. `userAdapter.WebAuthnCredentials()` は `VerifyRegistration` 時には空スライスを返し、既登録 `credential_id` の重複検知を後段 `CredentialRepository.Create`（`domain.ErrAlreadyExists` → HTTP `409`）へ一元化する。
    5. パース失敗または `CreateCredential` 検証失敗時は、`domain.ErrWebAuthnVerificationFailed` をラップしたエラーとともに取得済み `RegistrationCeremonyTrace`（およびパース済みの場合は `CredentialID`）を返す。
    6. 成功時は `VerifiedRegistrationCredential` の `AAGUID` を 16 バイト `uuid.UUID` へ変換し（空または 0 バイト列は `uuid.Nil()`）、`Transports` は未設定時 `[]string{}`（非 `nil`）として返す。

### 3.3 UseCase 層 (`internal/usecase`)

```go
package usecase

import (
	"time"

	"fido2-playground/backend/auth-server/internal/domain"
)

const (
	DefaultRegistrationChallengeTTL = 5 * time.Minute
	UserHandleByteLength            = 64
)

type RegistrationUseCaseDeps struct {
	Users        domain.UserRepository
	Credentials  domain.CredentialRepository
	Challenges   domain.ChallengeRepository
	AuthEvents   domain.AuthEventRepository
	Provider     domain.RegistrationProvider
	Now          func() time.Time
	ChallengeTTL time.Duration
}

func NewRegistrationUseCase(deps RegistrationUseCaseDeps) domain.RegistrationUseCase

// ValidateBeginRegistrationInput validates required text fields and WebAuthn option enums without fallbacks.
func ValidateBeginRegistrationInput(input domain.BeginRegistrationInput) (domain.BeginRegistrationInput, error)

// ResolveDiscoverable deterministically resolves credential.is_discoverable from residentKey requirement and BE flag.
func ResolveDiscoverable(residentKey domain.ResidentKeyRequirement, backupEligible bool) bool
```

- **UseCase ビジネスルール契約**:
  1. **入力バリデーション（仕様外フォールバック禁止）**:
     - `Username`, `DisplayName`, `Nickname` は前後空白トリム後に空文字であってはならない。
     - `ResidentKey` ∈ `{"required", "preferred", "discouraged"}`
     - `UserVerification` ∈ `{"required", "preferred", "discouraged"}`
     - `AuthenticatorAttachment` ∈ `{"unspecified", "platform", "cross-platform"}`
     - `Attestation` ∈ `{"none", "indirect", "direct", "enterprise"}`
     - 1 項目でも欠落または許容値外の場合は即座に `domain.ErrInvalidInput` を返す。
  2. **新規 / 既存ユーザー解決（`Begin`）**:
     - `Users.FindByUsername` が `domain.ErrNotFound` を返した場合、新規 `domain.User`（`ID: uuid.NewV7()`, `UserHandle`: `crypto/rand` による 64 バイトランダム値, `Role: domain.RoleUser`, `CreatedAt: now`）を `Users.Create` で永続化し、既存 Credential 一覧は空とする。
     - 既存ユーザーが存在する場合は、`Credentials.ListByUserID` で登録済み Credential 一覧を取得して `Provider.BeginRegistration` へ渡す（`excludeCredentials` に反映）。
  3. **ChallengeSession 永続化（`Begin`）**:
     - `webauthn_challenges.session_data`（JSONB）には、Provider の `SessionData`・`nickname`・`residentKey` を格納した JSON エンベロープを保存する。
     - `CeremonyType: domain.CeremonyTypeRegistration`、`UserID: &user.ID`、`ExpiresAt: now.Add(challengeTTL)`、`CreatedAt: now` として `Challenges.Create` を呼ぶ。
  4. **1 回限り Challenge 消費（`Finish`）**:
     - `input.ChallengeID == uuid.Nil()` または `len(input.AttestationPayload) == 0` は `domain.ErrInvalidInput`。
     - `Challenges.ConsumeByID(ctx, input.ChallengeID, now)` でアトミックに消費する。未存在・期限切れ・消費済み、または `CeremonyType != domain.CeremonyTypeRegistration` / `UserID == nil` の場合は `domain.ErrChallengeNotFoundOrExpired` を返す。
  5. **Attestation 検証・永続化・監査記録（`Finish`）**:
     - `Provider.VerifyRegistration` 失敗時は `AuthEvents.Record` へ `EventType: "register_finish"`, `Status: "failure"`, `UserID: &user.ID`, `CredentialID`（取得可能時）, `ErrorMessage`（失敗理由）, `CeremonyDetail`（デコード済みトレース JSON）を記録した上で `domain.ErrWebAuthnVerificationFailed` を返す。
     - `IsDiscoverable` は `ResolveDiscoverable(residentKey, verified.BackupEligible)` で決定する（`required` → `true`, `discouraged` → `false`, `preferred` → `backupEligible`）。
     - `Credentials.Create` が `domain.ErrAlreadyExists` を返した場合は `AuthEvents.Record` へ `register_finish` / `failure`（`"credential already exists"`）を記録した上で `domain.ErrAlreadyExists` を返す。
     - `Credentials.Create` 成功時は `AuthEvents.Record` へ `EventType: "register_finish"`, `Status: "success"`, `UserID: &user.ID`, `CredentialID: cred.CredentialID`, `ErrorMessage: nil`, `CeremonyDetail`（デコード済みトレース JSON）を記録して `FinishRegistrationResult` を返す。

### 3.4 Presentation 層 (`internal/presentation/http`)

#### (1) Router 拡張 (`internal/presentation/http/router.go`)

```go
package http

import (
	"net/http"

	"fido2-playground/backend/auth-server/internal/domain"
)

type RouterDeps struct {
	HealthUseCase       domain.HealthUseCase
	RegistrationUseCase domain.RegistrationUseCase
}

func NewRouter(deps RouterDeps) http.Handler
```

登録ルート:
- `GET /healthz`（既存契約を維持）
- `POST /api/auth/register/begin`
- `POST /api/auth/register/finish`

#### (2) DTO と純粋変換関数 (`internal/presentation/http/registration_dto.go`)

```go
package http

import (
	"encoding/json"

	"fido2-playground/backend/auth-server/internal/domain"
)

type BeginRegistrationRequestDTO struct {
	Username                string `json:"username"`
	DisplayName             string `json:"displayName"`
	Nickname                string `json:"nickname"`
	ResidentKey             string `json:"residentKey"`
	UserVerification        string `json:"userVerification"`
	AuthenticatorAttachment string `json:"authenticatorAttachment"`
	Attestation             string `json:"attestation"`
}

type BeginRegistrationResponseDTO struct {
	ChallengeID string          `json:"challengeId"`
	PublicKey   json.RawMessage `json:"publicKey"`
}

type FinishRegistrationRequestDTO struct {
	ChallengeID string          `json:"challengeId"`
	Credential  json.RawMessage `json:"credential"`
}

type RegisteredUserDTO struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	UserHandle  string `json:"userHandle"`
	Role        string `json:"role"`
}

type RegisteredCredentialDTO struct {
	ID              string   `json:"id"`
	CredentialID    string   `json:"credentialId"`
	AttestationType string   `json:"attestationType"`
	AAGUID          string   `json:"aaguid"`
	SignCount       uint32   `json:"signCount"`
	Transports      []string `json:"transports"`
	BackupEligible  bool     `json:"backupEligible"`
	BackupState     bool     `json:"backupState"`
	IsDiscoverable  bool     `json:"isDiscoverable"`
	Nickname        string   `json:"nickname"`
	CreatedAt       string   `json:"createdAt"`
}

type ClientDataTraceDTO struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

type AuthenticatorFlagsDTO struct {
	UP bool `json:"up"`
	UV bool `json:"uv"`
	BE bool `json:"be"`
	BS bool `json:"bs"`
	AT bool `json:"at"`
	ED bool `json:"ed"`
}

type RegistrationCeremonyTraceDTO struct {
	ClientData        *ClientDataTraceDTO    `json:"clientData,omitempty"`
	Flags             *AuthenticatorFlagsDTO `json:"flags,omitempty"`
	RPIDHash          string                 `json:"rpIdHash,omitempty"`
	SignCount         uint32                 `json:"signCount"`
	AAGUID            string                 `json:"aaguid,omitempty"`
	AttestationFormat string                 `json:"attestationFormat,omitempty"`
}

type FinishRegistrationResponseDTO struct {
	User          RegisteredUserDTO            `json:"user"`
	Credential    RegisteredCredentialDTO      `json:"credential"`
	CeremonyTrace RegistrationCeremonyTraceDTO `json:"ceremonyTrace"`
}

func ToBeginRegistrationInput(dto BeginRegistrationRequestDTO) domain.BeginRegistrationInput
func ToFinishRegistrationInput(dto FinishRegistrationRequestDTO) (domain.FinishRegistrationInput, error)
func ToBeginRegistrationResponseDTO(result domain.BeginRegistrationResult) BeginRegistrationResponseDTO
func ToFinishRegistrationResponseDTO(result domain.FinishRegistrationResult) FinishRegistrationResponseDTO
```

- **DTO 変換契約**:
  - `ToFinishRegistrationInput`: `dto.ChallengeID` を `uuid.Parse` で検証（空文字・不正 UUID は `domain.ErrInvalidInput`）し、`dto.Credential` が非空の JSON オブジェクト（`{...}`）であることを検証する（空、`null`、配列等は `domain.ErrInvalidInput`）。
  - `ToFinishRegistrationResponseDTO`:
    - `user.userHandle`, `credential.credentialId`, `ceremonyTrace.rpIdHash` はすべて `base64.RawURLEncoding`（Base64URL パディングなし）でエンコードする。
    - `credential.createdAt` は UTC の RFC3339 形式（`time.RFC3339`）とする。
    - `credential.transports` は `nil` の場合も空配列 `[]`（非 `nil` スライス）としてシリアライズする。

#### (3) HTTP エラーマッピング (`internal/presentation/http/errors.go`)

```go
package http

// MapErrorToHTTP maps domain sentinel errors to HTTP status codes and common error response DTOs.
func MapErrorToHTTP(err error) (int, ErrorResponseDTO)
```

### 3.5 Composition Root (`cmd/server/main.go`)

起動シーケンス（Fail-fast）:
1. `config.Load(os.LookupEnv)`
2. `postgres.OpenPool(startupCtx, cfg.DatabaseURL)`
3. `postgres.Migrate(startupCtx, pool, migrations.Files)`
4. `infrawebauthn.NewRegistrationProvider(infrawebauthn.Config{RPID: cfg.WebAuthnRPID, RPDisplayName: cfg.WebAuthnRPDisplayName, RPOrigins: cfg.WebAuthnRPOrigins, Timeout: usecase.DefaultRegistrationChallengeTTL})`（失敗時は終了コード `1` で即終了）
5. Postgres Repositories（`NewUserRepository`, `NewCredentialRepository`, `NewChallengeRepository`, `NewAuthEventRepository`）を生成
6. `usecase.NewHealthUseCase(pool)` および `usecase.NewRegistrationUseCase(...)`（`Now: time.Now`, `ChallengeTTL: usecase.DefaultRegistrationChallengeTTL`）を生成
7. `presentationhttp.NewRouter(presentationhttp.RouterDeps{HealthUseCase: ..., RegistrationUseCase: ...})` へ配線して HTTP サーバーを起動

---

## 4. 外部連携・データ仕様

### 4.1 エンドポイント契約

すべてのレスポンスは `Content-Type: application/json; charset=utf-8` を返し、バイナリ値はすべて **Base64URL（パディング `=` なし、RFC 4648 Section 5）** で表現する。

#### (1) `POST /api/auth/register/begin`

- **Request Body**（全 7 フィールド必須・未知フィールド拒否）:
```json
{
  "username": "alice",
  "displayName": "Alice",
  "nickname": "iPhone Passkey",
  "residentKey": "required",
  "userVerification": "required",
  "authenticatorAttachment": "unspecified",
  "attestation": "none"
}
```
- **Response (`200 OK`)**:
```json
{
  "challengeId": "01941234-5678-7abc-def0-123456789abc",
  "publicKey": {
    "rp": { "name": "FIDO2 Playground", "id": "mac-mini.example.ts.net" },
    "user": { "name": "alice", "displayName": "Alice", "id": "<base64url 64-byte random>" },
    "challenge": "<base64url>",
    "pubKeyCredParams": [ { "type": "public-key", "alg": -7 } ],
    "timeout": 300000,
    "excludeCredentials": [
      { "type": "public-key", "id": "<base64url credential_id>", "transports": ["usb"] }
    ],
    "authenticatorSelection": {
      "requireResidentKey": true,
      "residentKey": "required",
      "userVerification": "required"
    },
    "attestation": "none"
  }
}
```
  - `authenticatorAttachment: "unspecified"` の場合、`publicKey.authenticatorSelection.authenticatorAttachment` は JSON から省略する。`"platform"` または `"cross-platform"` の場合のみ出力する。
  - `residentKey: "required"` の場合、`requireResidentKey: true` とする。`"preferred"` / `"discouraged"` の場合は `requireResidentKey: false` とする。
  - 既存 Credential が 0 件の場合、`excludeCredentials` は省略または空配列とする。1 件以上の場合は全登録済み `credential_id`（Base64URL パディングなし）を含める。

#### (2) `POST /api/auth/register/finish`

- **Request Body**（2 フィールド必須・未知フィールド拒否）:
```json
{
  "challengeId": "01941234-5678-7abc-def0-123456789abc",
  "credential": {
    "id": "<base64url credentialId>",
    "rawId": "<base64url credentialId>",
    "type": "public-key",
    "response": {
      "clientDataJSON": "<base64url>",
      "attestationObject": "<base64url>",
      "transports": ["hybrid", "internal"]
    },
    "clientExtensionResults": {}
  }
}
```
- **Response (`201 Created`)**:
```json
{
  "user": {
    "id": "01941234-5678-7abc-def0-123456789aaa",
    "username": "alice",
    "displayName": "Alice",
    "userHandle": "<base64url 64-byte random>",
    "role": "user"
  },
  "credential": {
    "id": "01941234-5678-7abc-def0-123456789bbb",
    "credentialId": "<base64url>",
    "attestationType": "none",
    "aaguid": "00000000-0000-0000-0000-000000000000",
    "signCount": 0,
    "transports": ["hybrid", "internal"],
    "backupEligible": true,
    "backupState": true,
    "isDiscoverable": true,
    "nickname": "iPhone Passkey",
    "createdAt": "2026-12-30T10:00:00Z"
  },
  "ceremonyTrace": {
    "clientData": {
      "type": "webauthn.create",
      "challenge": "<base64url>",
      "origin": "https://mac-mini.example.ts.net",
      "crossOrigin": false
    },
    "flags": {
      "up": true,
      "uv": true,
      "be": true,
      "bs": true,
      "at": true,
      "ed": false
    },
    "rpIdHash": "<base64url 32-byte sha256>",
    "signCount": 0,
    "aaguid": "00000000-0000-0000-0000-000000000000",
    "attestationFormat": "none"
  }
}
```

### 4.2 永続化 JSONB フォーマット契約

1. **`webauthn_challenges.session_data`（JSONB）**:
```json
{
  "webauthnSession": { "...go-webauthn SessionData JSON..." },
  "nickname": "iPhone Passkey",
  "residentKey": "required"
}
```
2. **`auth_events.ceremony_detail`（JSONB）**:
   - `FinishRegistrationResponseDTO.ceremonyTrace` と同一構造（`clientData`, `flags`, `rpIdHash`, `signCount`, `aaguid`, `attestationFormat`）を保存する。
   - 検証失敗時であっても、構造パースに成功した部分（例: 不正な `clientData.origin` や `flags`）を保持して記録する。

### 4.3 HTTP エラーレスポンス契約（`api_response_contract.md` 準拠）

| 発生条件 / Domain Error | HTTP Status | `error.code` | 備考 |
| :--- | :---: | :--- | :--- |
| 不正 JSON・未知フィールド・必須欠落・不正列挙値・不正 UUID (`domain.ErrInvalidInput`) | `400` | `invalid_request` | 仕様外フォールバックなし |
| 未存在・期限切れ・消費済み・Ceremony 種別不一致 `challengeId` (`domain.ErrChallengeNotFoundOrExpired`) | `400` | `invalid_or_expired_challenge` | `ConsumeByID` でアトミック消費 |
| Attestation パース・Origin / RP ID / Challenge / 署名 / UV 検証失敗 (`domain.ErrWebAuthnVerificationFailed`) | `400` | `webauthn_verification_failed` | `auth_events` に `failure` 記録 |
| 既登録 `credential_id` の重複登録 (`domain.ErrAlreadyExists`) | `409` | `credential_already_exists` | `auth_events` に `failure` 記録 |
| 上記以外の予期しない内部エラー | `500` | `internal_error` | 生の内部詳細を外部へ漏洩しない |

### 4.4 環境変数・テスト実行境界契約

- **環境変数**: 既存 `internal/config` の 6 必須キー（`APP_PORT`, `DATABASE_URL`, `WEBAUTHN_RP_ID`, `WEBAUTHN_RP_DISPLAY_NAME`, `WEBAUTHN_RP_ORIGINS`, `COOKIE_SECURE`）をそのまま使用する。新規の必須環境変数は追加しない。
- **テスト実行境界（Docker 非依存で `make check` 完遂）**:
  - 純粋ロジック単体テスト（Decoder・Mapper・Validator・DTO 変換・Error Mapping）
  - `RegistrationUseCase` 単体テスト（Repository / Provider スタブ + 決定的 Clock）
  - **HTTP API レベル BDD テスト**（`internal/presentation/http/registration_bdd_test.go`）: 実 `infrawebauthn.NewRegistrationProvider` + 実 `usecase.NewRegistrationUseCase` + 実 `presentationhttp.NewRouter` + テスト専用インメモリ Repository フェイク（`*_test.go` 内に局所化）+ 仮想認証器ヘルパー（実 ECDSA P-256 鍵生成・COSE 公開鍵エンコード・`authenticatorData` / `attestationObject` CBOR / `clientDataJSON` 生成）を用いて Docker 非依存で実行する。

---

## 5. 既存 BDD 仕様（`specs/registration.feature`）整合レビュー

`specs/registration.feature` 全 4 シナリオ、共通 HTTP API 契約（`docs/designs/api_response_contract.md`）、およびストレージ基盤設計（`docs/designs/auth_storage_and_domain.md`）の突合レビューを実施した。

### 5.1 シナリオ別整合確認

| シナリオ | 整合判定 | 確認内容および設計上の明確化事項 |
| :--- | :---: | :--- |
| **Scenario 1**: 新規ユーザーが Discoverable Credential (Passkey) を登録する | **整合** | `begin` 応答の `challengeId`・`publicKey.rp.id`・`user.name`・64 バイト PII 非含有 `user.id`（Base64URL）・`residentKey="required"`・`requireResidentKey=true`・`userVerification="required"`・`attestation="none"`、および `finish` の HTTP 201・`credential` 各属性・`ceremonyTrace.flags` の 6 キー完全一致を契約化済み。 |
| **Scenario 2**: 既存ユーザーが 2 つ目の認証器として Non-discoverable な USB Security Key を追加登録する | **整合** | 既存ユーザー検出時の `excludeCredentials` 返却、`authenticatorAttachment="cross-platform"`、`attestation="direct"`、`isDiscoverable=false`、`backupEligible=false`、`signCount=1`、`transports=["usb"]` を契約化済み。**明確化**: `excludeCredentials[].id` は `api_response_contract.md` §1 に従い `credential_id` バイト列の Base64URL（パディングなし）表現とする。また `attestation="direct"` の検証では仮想 USB 認証器で `"packed"` 自己署名 Attestation（実 ECDSA 署名）または `"none"` を生成し実検証を通す。 |
| **Scenario 3**: 期限切れまたは消費済みの `challengeId` による登録完了リクエストを拒否する | **整合** | `ChallengeRepository.ConsumeByID` の `expires_at > now` アトミック消費契約および `400 invalid_or_expired_challenge` と完全一致。BDD テストでは決定的 Clock による期限切れケースに加え、1 回成功後の同一 `challengeId` 再利用ケースも検証する。 |
| **Scenario 4**: 不正な Origin を持つ Attestation 応答を拒否し失敗イベントを記録する | **整合** | `400 webauthn_verification_failed` および `auth_events`（`event_type="register_finish"`, `status="failure"`, `error_message` 非空, `ceremony_detail` に不正 Origin 等のデコード詳細）の記録契約と完全一致。 |

### 5.2 レビュー結論
- **既存 `specs/registration.feature` の改変は不要**（矛盾・破壊的不整合なし）。
- `specs/registration.feature` に明記されていない DoD 追加契約（`POST /api/auth/register/finish` の `{ "challengeId", "credential" }` リクエスト構造、`400 invalid_request`、`409 credential_already_exists`）は本設計書 §4 および §6 の網羅表で明確に補完した。

---

## 6. 公開インターフェース全出力パターン網羅表

Engineer Agent は以下の全出力パターンを過不足なく検証するテストを実装すること。仕様外の推測に基づく防御的テストケースは追加しない。

### 6.1 Infrastructure 層（Pure Decoder / Pure Mapper / Provider）

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **Infra (Pure)** | `webauthn.DecodeClientDataJSON` | 有効な `webauthn.create` JSON（`crossOrigin: false` / `true` / 省略） | `Type`, `Challenge`, `Origin`, `CrossOrigin` が一致し `err == nil` | 正常系 / 境界値 |
| **Infra (Pure)** | `webauthn.DecodeClientDataJSON` | 不正 JSON、空バイト列、または `type` / `challenge` / `origin` のいずれかが欠落 | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `webauthn.DecodeAuthenticatorFlags` | `0x00`, `0x5d` (`UP,UV,BE,BS,AT`), `0x41` (`UP,AT`), `0xff`（RFU ビット含む全立） | 各ビットが `UP(0x01)`, `UV(0x04)`, `BE(0x08)`, `BS(0x10)`, `AT(0x40)`, `ED(0x80)` に正確対応 | 正常系 / 境界値 |
| **Infra (Pure)** | `webauthn.DecodeAuthenticatorData` | 37 バイト最小長（`AT=false`、`signCount=0` および `math.MaxUint32`） | `RPIDHash`(32B), `Flags`, `SignCount` 一致、`AAGUID == nil`、`err == nil` | 正常系 / 境界値 |
| **Infra (Pure)** | `webauthn.DecodeAuthenticatorData` | `AT=true`（37B + 16B AAGUID + 2B credIDLen + credID + COSE 鍵） | `RPIDHash`, `Flags`, `SignCount`, `AAGUID` 一致、`err == nil` | 正常系 |
| **Infra (Pure)** | `webauthn.DecodeAuthenticatorData` | 長さ `< 37`、または `AT=true` で長さ `< 55`、または `len < 55 + credIDLen` | `errors.Is(err, domain.ErrInvalidInput) == true` | 境界値 / エラー |
| **Infra (Pure)** | `webauthn.BuildAuthenticatorSelection` | `residentKey`: `required` / `preferred` / `discouraged`、`attachment`: `unspecified` / `platform` / `cross-platform`、`uv`: `required` / `preferred` / `discouraged` | `required` 時のみ `*RequireResidentKey == true`、`unspecified` 時は `AuthenticatorAttachment == ""` | 正常系 / 境界値 |
| **Infra (Pure)** | `webauthn.BuildAuthenticatorSelection` | 許容外の `residentKey` / `userVerification` / `authenticatorAttachment` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `webauthn.MapConveyancePreference` | `none` / `indirect` / `direct` / `enterprise` | 対応する `protocol.ConveyancePreference` を返し `err == nil` | 正常系 |
| **Infra (Pure)** | `webauthn.MapConveyancePreference` | 許容外の文字列（空文字含む） | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Infra (Pure)** | `webauthn.ToCredentialDescriptors` | 0 件および複数件（`Transports` あり・なし） | 0 件時は空スライス、複数件時は `Type="public-key"`・`CredentialID`・`Transport` を正確変換 | 空データ / 正常系 |
| **Infra (SDK)** | `webauthn.NewRegistrationProvider` | 有効な `RPID`, `RPDisplayName`, `RPOrigins`, `Timeout` | 非 `nil` の `domain.RegistrationProvider` を返し `err == nil` | 正常系 |
| **Infra (SDK)** | `webauthn.NewRegistrationProvider` | `RPID` 空 / `RPDisplayName` 空 / `RPOrigins` 空または不正スキーム | 非 `nil` エラーで Fail-fast | 定義済みエラー |

### 6.2 UseCase 層（Pure Logic & RegistrationUseCase）

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **UseCase (Pure)** | `usecase.ValidateBeginRegistrationInput` | 有効な全 7 フィールド | トリム済み入力を返し `err == nil` | 正常系 |
| **UseCase (Pure)** | `usecase.ValidateBeginRegistrationInput` | `Username` / `DisplayName` / `Nickname` 空または空白のみ、あるいはいずれかの列挙値が空・不正値 | `errors.Is(err, domain.ErrInvalidInput) == true`（フォールバックなし） | 定義済みエラー |
| **UseCase (Pure)** | `usecase.ResolveDiscoverable` | `(required, false)`, `(discouraged, true)`, `(preferred, true)`, `(preferred, false)` | 順に `true`, `false`, `true`, `false` | 正常系 / 境界値 |
| **UseCase** | `RegistrationUseCase.Begin` | 新規ユーザー（`Users.FindByUsername` が `ErrNotFound`） | 64 バイトランダム（username 非含有）`UserHandle` と `Role="user"` で `Users.Create`、既存 Credential 空で `Provider.BeginRegistration`、`ceremony_type="registration"`・`ExpiresAt=now+TTL` で `Challenges.Create`、結果返却 | 正常系 |
| **UseCase** | `RegistrationUseCase.Begin` | 既存ユーザー（登録済み Credential 複数件あり） | `Users.Create` を呼ばず `Credentials.ListByUserID` の結果を `Provider.BeginRegistration` へ渡し、`Challenges.Create` 後に結果返却 | 正常系 |
| **UseCase** | `RegistrationUseCase.Begin` | 不正な入力（必須欠落・不正列挙値） | いずれの Repository / Provider も呼ばず `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **UseCase** | `RegistrationUseCase.Begin` | Repository / Provider が内部エラーを返す | エラーをそのまま伝播（Fail-fast） | 定義済みエラー |
| **UseCase** | `RegistrationUseCase.Finish` | 有効 Challenge + 検証成功（新規 `credential_id`） | `Challenges.ConsumeByID` → `Provider.VerifyRegistration` → `Credentials.Create`（`Nickname`, `IsDiscoverable`, `AAGUID`, `SignCount`, `Transports`, `BE/BS` 反映）→ `AuthEvents.Record`（`register_finish`, `success`）→ `FinishRegistrationResult` 返却 | 正常系 |
| **UseCase** | `RegistrationUseCase.Finish` | `ChallengeID == uuid.Nil()` または `AttestationPayload` が空 | Repository を呼ばず `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **UseCase** | `RegistrationUseCase.Finish` | `Challenges.ConsumeByID` が `ErrChallengeNotFoundOrExpired`、または `CeremonyType != "registration"` / `UserID == nil` | `errors.Is(err, domain.ErrChallengeNotFoundOrExpired) == true` | 定義済みエラー |
| **UseCase** | `RegistrationUseCase.Finish` | `Provider.VerifyRegistration` が `ErrWebAuthnVerificationFailed`（デコード済みトレース付き）を返す | `Credentials.Create` を呼ばず `AuthEvents.Record` に `register_finish`・`failure`・`ErrorMessage`・`CeremonyDetail` を記録し、`errors.Is(err, domain.ErrWebAuthnVerificationFailed) == true` | 定義済みエラー |
| **UseCase** | `RegistrationUseCase.Finish` | `Credentials.Create` が `ErrAlreadyExists` を返す | `AuthEvents.Record` に `register_finish`・`failure` を記録し、`errors.Is(err, domain.ErrAlreadyExists) == true` | 定義済みエラー |

### 6.3 Presentation 層（DTO 変換 / Error Mapping / HTTP Handler）

| レイヤー | 対象公開 IF | 入力・前提条件 | 期待される出力・振る舞い | 区分 |
| :--- | :--- | :--- | :--- | :---: |
| **Presentation (Pure)** | `ToBeginRegistrationInput` | `BeginRegistrationRequestDTO` 全フィールド | `domain.BeginRegistrationInput` へ全フィールド一致変換 | 正常系 |
| **Presentation (Pure)** | `ToFinishRegistrationInput` | 有効 UUID + JSON オブジェクト `credential` | `domain.FinishRegistrationInput` を返し `err == nil` | 正常系 |
| **Presentation (Pure)** | `ToFinishRegistrationInput` | 不正 UUID / 空 `challengeId` / 空・`null`・非オブジェクト `credential` | `errors.Is(err, domain.ErrInvalidInput) == true` | 定義済みエラー |
| **Presentation (Pure)** | `ToBeginRegistrationResponseDTO` | `domain.BeginRegistrationResult` | UUID 文字列 `ChallengeID` と `PublicKey` JSON が一致 | 正常系 |
| **Presentation (Pure)** | `ToFinishRegistrationResponseDTO` | `domain.FinishRegistrationResult`（`Transports` あり・`nil` 境界含む） | `UserHandle`・`CredentialID`・`RPIDHash` がパディングなし Base64URL、`Transports` は非 `nil` スライス、`CreatedAt` は UTC RFC3339、`Flags` 6 項目一致 | 正常系 / 境界値 |
| **Presentation (Pure)** | `MapErrorToHTTP` | `ErrInvalidInput`, `ErrChallengeNotFoundOrExpired`, `ErrWebAuthnVerificationFailed`, `ErrAlreadyExists`, その他任意エラー | 順に `(400, invalid_request)`, `(400, invalid_or_expired_challenge)`, `(400, webauthn_verification_failed)`, `(409, credential_already_exists)`, `(500, internal_error)` | 定義済みエラー |
| **Presentation (HTTP)** | `POST /api/auth/register/begin` | 不正 JSON / 未知フィールドを含む JSON | HTTP `400`、`Content-Type: application/json; charset=utf-8`、`error.code == "invalid_request"` | 定義済みエラー |
| **Presentation (HTTP)** | `POST /api/auth/register/finish` | 不正 JSON / 未知フィールド / 不正 UUID `challengeId` | HTTP `400`、`Content-Type: application/json; charset=utf-8`、`error.code == "invalid_request"` | 定義済みエラー |
| **Presentation (HTTP)** | `GET /healthz` | 既存ヘルスチェック正常 / 異常 | 既存契約通り HTTP `200` (`status: "ok"`) / `503` (`service_unavailable`) を維持 | 回帰確認 |

### 6.4 HTTP API レベル BDD テスト（Docker 非依存・仮想認証器）

| 対象シナリオ / 契約 | 前提・リクエスト | 期待される HTTP 応答・永続状態 | 区分 |
| :--- | :--- | :--- | :---: |
| **`specs/registration.feature` Scenario 1** | 空 DB、`POST /register/begin` (`alice`, `residentKey=required`, `uv=required`, `attachment=unspecified`, `attestation=none`) → 仮想認証器 (`UP,UV,BE,BS,AT`, `hybrid,internal`) → `POST /register/finish` | `begin` 200（`rp.id`, `user.name`, 64B PII 非含有 `user.id` Base64URL パディングなし, `residentKey=required`, `requireResidentKey=true`, `authenticatorAttachment` 省略）、`finish` 201（`nickname`, `isDiscoverable=true`, `backupEligible=true`, `backupState=true`, `transports` に `hybrid`/`internal`, `ceremonyTrace.flags` 6 項目完全一致, `clientData` デコード済み）、`auth_events` に `register_finish`/`success` 記録 | BDD 正常系 |
| **`specs/registration.feature` Scenario 2** | `alice` が `cred-1` を登録済み、`POST /register/begin` (`residentKey=discouraged`, `uv=preferred`, `attachment=cross-platform`, `attestation=direct`) → 仮想 USB 認証器 (`UP,AT`, `signCount=1`, `usb`, packed 自己署名 Attestation) → `POST /register/finish` | `begin` 200（`residentKey=discouraged`, `requireResidentKey=false`, `authenticatorAttachment=cross-platform`, `attestation=direct`, `excludeCredentials` に `cred-1` の Base64URL ID を含む）、`finish` 201（`isDiscoverable=false`, `backupEligible=false`, `signCount=1`, `transports` に `usb`） | BDD 正常系 |
| **`specs/registration.feature` Scenario 3** | `bob` で `begin` 後、Clock を TTL 超過へ進めて `finish`（および有効期限内で 1 回 `finish` 成功後に同一 `challengeId` で再 `finish`） | いずれも HTTP `400`、`error.code == "invalid_or_expired_challenge"` | BDD 異常系 |
| **`specs/registration.feature` Scenario 4** | `charlie` で `begin` 後、仮想認証器が不正 Origin `https://evil.example.com` で Attestation 生成し `finish` | HTTP `400`、`error.code == "webauthn_verification_failed"`、`auth_events` に `eventType="register_finish"`, `status="failure"`, 非空 `errorMessage`, 不正 Origin を含む `ceremonyDetail` が記録 | BDD 異常系 |
| **DoD 追加 HTTP 契約（不正オプション）** | `POST /register/begin` で必須フィールド欠落または不正列挙値（例: `residentKey: "invalid"`）を送信 | HTTP `400`、`error.code == "invalid_request"` | DoD エラー契約 |
| **DoD 追加 HTTP 契約（重複 Credential ID）** | 既登録 `credential_id` を含む有効 Attestation で `POST /register/finish` を実行 | HTTP `409`、`error.code == "credential_already_exists"`、`auth_events` に `register_finish`/`failure` 記録 | DoD エラー契約 |
