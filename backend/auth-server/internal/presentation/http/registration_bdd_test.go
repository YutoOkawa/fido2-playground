package http_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	infrawebauthn "fido2-playground/backend/auth-server/internal/infrastructure/webauthn"
	presentationhttp "fido2-playground/backend/auth-server/internal/presentation/http"
	"fido2-playground/backend/auth-server/internal/usecase"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
)

const (
	bddRPID   = "mac-mini.example.ts.net"
	bddOrigin = "https://mac-mini.example.ts.net"
)

func TestRegistrationBDD_Scenarios(t *testing.T) {
	t.Run("Scenario 1: new user registers discoverable credential (passkey)", func(t *testing.T) {
		env := newRegistrationBDDEnv(t)

		beginStatus, beginBody := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "alice",
			"displayName":             "Alice",
			"nickname":                "iPhone Passkey",
			"residentKey":             "required",
			"userVerification":        "required",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		if beginStatus != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", beginStatus, string(beginBody))
		}

		var beginResp struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				RP struct {
					ID string `json:"id"`
				} `json:"rp"`
				User struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"user"`
				Challenge              string `json:"challenge"`
				AuthenticatorSelection struct {
					RequireResidentKey      bool   `json:"requireResidentKey"`
					ResidentKey             string `json:"residentKey"`
					UserVerification        string `json:"userVerification"`
					AuthenticatorAttachment string `json:"authenticatorAttachment"`
				} `json:"authenticatorSelection"`
				Attestation string `json:"attestation"`
			} `json:"publicKey"`
		}
		if err := json.Unmarshal(beginBody, &beginResp); err != nil {
			t.Fatalf("unmarshal begin response: %v", err)
		}
		if beginResp.ChallengeID == "" {
			t.Fatal("expected non-empty challengeId")
		}
		if beginResp.PublicKey.RP.ID != bddRPID {
			t.Fatalf("expected rp.id %q, got %q", bddRPID, beginResp.PublicKey.RP.ID)
		}
		if beginResp.PublicKey.User.Name != "alice" {
			t.Fatalf("expected user.name alice, got %q", beginResp.PublicKey.User.Name)
		}
		if strings.Contains(beginResp.PublicKey.User.ID, "=") {
			t.Fatalf("expected unpadded Base64URL user.id, got %q", beginResp.PublicKey.User.ID)
		}
		decodedUserHandle, err := base64.RawURLEncoding.DecodeString(beginResp.PublicKey.User.ID)
		if err != nil {
			t.Fatalf("decode user.id: %v", err)
		}
		if len(decodedUserHandle) != 64 || bytes.Contains(decodedUserHandle, []byte("alice")) {
			t.Fatalf("expected 64-byte PII-free userHandle, got len=%d", len(decodedUserHandle))
		}
		sel := beginResp.PublicKey.AuthenticatorSelection
		if sel.ResidentKey != "required" || !sel.RequireResidentKey || sel.UserVerification != "required" || sel.AuthenticatorAttachment != "" {
			t.Fatalf("unexpected authenticatorSelection: %+v", sel)
		}
		if beginResp.PublicKey.Attestation != "none" {
			t.Fatalf("expected attestation none, got %q", beginResp.PublicKey.Attestation)
		}

		// Flags: UP(0x01) | UV(0x04) | BE(0x08) | BS(0x10) | AT(0x40) = 0x5d
		credPayload := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge:  beginResp.PublicKey.Challenge,
			Origin:     bddOrigin,
			RPID:       bddRPID,
			Flags:      0x5d,
			SignCount:  0,
			Transports: []string{"hybrid", "internal"},
			Format:     "none",
			CredID:     []byte("bdd-cred-passkey-1"),
		})

		finishStatus, finishBody := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": beginResp.ChallengeID,
			"credential":  json.RawMessage(credPayload),
		})
		if finishStatus != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", finishStatus, string(finishBody))
		}

		var finishResp presentationhttp.FinishRegistrationResponseDTO
		if err := json.Unmarshal(finishBody, &finishResp); err != nil {
			t.Fatalf("unmarshal finish response: %v", err)
		}
		if finishResp.Credential.Nickname != "iPhone Passkey" || !finishResp.Credential.IsDiscoverable || !finishResp.Credential.BackupEligible || !finishResp.Credential.BackupState {
			t.Fatalf("unexpected credential metadata: %+v", finishResp.Credential)
		}
		if !slices.Equal(finishResp.Credential.Transports, []string{"hybrid", "internal"}) {
			t.Fatalf("unexpected transports: %v", finishResp.Credential.Transports)
		}
		wantFlags := presentationhttp.AuthenticatorFlagsDTO{UP: true, UV: true, BE: true, BS: true, AT: true, ED: false}
		if finishResp.CeremonyTrace.Flags == nil || *finishResp.CeremonyTrace.Flags != wantFlags {
			t.Fatalf("expected flags %+v, got %+v", wantFlags, finishResp.CeremonyTrace.Flags)
		}
		if finishResp.CeremonyTrace.ClientData == nil || finishResp.CeremonyTrace.ClientData.Origin != bddOrigin {
			t.Fatalf("unexpected ceremonyTrace.clientData: %+v", finishResp.CeremonyTrace.ClientData)
		}
		if len(env.authEvents.events) != 1 || env.authEvents.events[0].EventType != "register_finish" || env.authEvents.events[0].Status != "success" {
			t.Fatalf("expected 1 success register_finish event, got %+v", env.authEvents.events)
		}
	})

	t.Run("Scenario 2: existing user adds non-discoverable USB security key with excludeCredentials", func(t *testing.T) {
		env := newRegistrationBDDEnv(t)

		existingUserID := uuid.MustParse("10000000-0000-7000-8000-000000000002")
		_ = env.users.Create(context.Background(), &domain.User{
			ID:          existingUserID,
			UserHandle:  bytes.Repeat([]byte{0x42}, 64),
			Username:    "alice",
			DisplayName: "Alice",
			Role:        domain.RoleUser,
			CreatedAt:   env.now,
		})
		_ = env.credentials.Create(context.Background(), &domain.Credential{
			ID:              uuid.MustParse("20000000-0000-7000-8000-000000000002"),
			UserID:          existingUserID,
			CredentialID:    []byte("cred-1"),
			PublicKey:       []byte("existing-pk"),
			AttestationType: "none",
			AAGUID:          uuid.Nil(),
			Transports:      []string{"internal"},
			CreatedAt:       env.now,
		})

		beginStatus, beginBody := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "alice",
			"displayName":             "Alice",
			"nickname":                "YubiKey 5C NFC",
			"residentKey":             "discouraged",
			"userVerification":        "preferred",
			"authenticatorAttachment": "cross-platform",
			"attestation":             "direct",
		})
		if beginStatus != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", beginStatus, string(beginBody))
		}

		var beginResp struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				Challenge              string `json:"challenge"`
				AuthenticatorSelection struct {
					RequireResidentKey      bool   `json:"requireResidentKey"`
					ResidentKey             string `json:"residentKey"`
					AuthenticatorAttachment string `json:"authenticatorAttachment"`
				} `json:"authenticatorSelection"`
				Attestation        string `json:"attestation"`
				ExcludeCredentials []struct {
					ID   string `json:"id"`
					Type string `json:"type"`
				} `json:"excludeCredentials"`
			} `json:"publicKey"`
		}
		if err := json.Unmarshal(beginBody, &beginResp); err != nil {
			t.Fatalf("unmarshal begin response: %v", err)
		}
		if beginResp.PublicKey.AuthenticatorSelection.ResidentKey != "discouraged" ||
			beginResp.PublicKey.AuthenticatorSelection.RequireResidentKey ||
			beginResp.PublicKey.AuthenticatorSelection.AuthenticatorAttachment != "cross-platform" ||
			beginResp.PublicKey.Attestation != "direct" {
			t.Fatalf("unexpected begin publicKey options: %+v", beginResp.PublicKey)
		}
		wantExcludedID := base64.RawURLEncoding.EncodeToString([]byte("cred-1"))
		if len(beginResp.PublicKey.ExcludeCredentials) != 1 || beginResp.PublicKey.ExcludeCredentials[0].ID != wantExcludedID {
			t.Fatalf("expected excludeCredentials containing %q, got %+v", wantExcludedID, beginResp.PublicKey.ExcludeCredentials)
		}

		// Flags: UP(0x01) | AT(0x40) = 0x41, signCount=1, transports=["usb"], self-signed packed attestation
		credPayload := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge:  beginResp.PublicKey.Challenge,
			Origin:     bddOrigin,
			RPID:       bddRPID,
			Flags:      0x41,
			SignCount:  1,
			Transports: []string{"usb"},
			Format:     "packed",
			CredID:     []byte("bdd-cred-yubikey-2"),
		})

		finishStatus, finishBody := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": beginResp.ChallengeID,
			"credential":  json.RawMessage(credPayload),
		})
		if finishStatus != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", finishStatus, string(finishBody))
		}

		var finishResp presentationhttp.FinishRegistrationResponseDTO
		if err := json.Unmarshal(finishBody, &finishResp); err != nil {
			t.Fatalf("unmarshal finish response: %v", err)
		}
		if finishResp.Credential.IsDiscoverable || finishResp.Credential.BackupEligible || finishResp.Credential.SignCount != 1 {
			t.Fatalf("unexpected credential metadata: %+v", finishResp.Credential)
		}
		if !slices.Equal(finishResp.Credential.Transports, []string{"usb"}) {
			t.Fatalf("unexpected transports: %v", finishResp.Credential.Transports)
		}
	})

	t.Run("Scenario 3: expired or already-consumed challengeId is rejected with 400 invalid_or_expired_challenge", func(t *testing.T) {
		env := newRegistrationBDDEnv(t)

		// Expired challenge case
		_, expiredBeginBody := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "bob",
			"displayName":             "Bob",
			"nickname":                "Expired Key",
			"residentKey":             "preferred",
			"userVerification":        "preferred",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		var expiredBegin struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		}
		_ = json.Unmarshal(expiredBeginBody, &expiredBegin)

		// Advance deterministic clock past 5 minute TTL
		env.now = env.now.Add(6 * time.Minute)
		credPayload := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge: expiredBegin.PublicKey.Challenge,
			Origin:    bddOrigin,
			RPID:      bddRPID,
			Flags:     0x5d,
			Format:    "none",
			CredID:    []byte("bdd-cred-bob-1"),
		})
		status, body := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": expiredBegin.ChallengeID,
			"credential":  json.RawMessage(credPayload),
		})
		assertErrorResponse(t, status, body, http.StatusBadRequest, "invalid_or_expired_challenge")

		// Already-consumed challenge replay case
		_, freshBeginBody := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "bob",
			"displayName":             "Bob",
			"nickname":                "Fresh Key",
			"residentKey":             "preferred",
			"userVerification":        "preferred",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		var freshBegin struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		}
		_ = json.Unmarshal(freshBeginBody, &freshBegin)
		freshPayload := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge: freshBegin.PublicKey.Challenge,
			Origin:    bddOrigin,
			RPID:      bddRPID,
			Flags:     0x5d,
			Format:    "none",
			CredID:    []byte("bdd-cred-bob-2"),
		})

		firstStatus, _ := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": freshBegin.ChallengeID,
			"credential":  json.RawMessage(freshPayload),
		})
		if firstStatus != http.StatusCreated {
			t.Fatalf("expected first finish to succeed with 201, got %d", firstStatus)
		}

		replayStatus, replayBody := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": freshBegin.ChallengeID,
			"credential":  json.RawMessage(freshPayload),
		})
		assertErrorResponse(t, replayStatus, replayBody, http.StatusBadRequest, "invalid_or_expired_challenge")
	})

	t.Run("Scenario 4: mismatched origin returns 400 webauthn_verification_failed and records failure event", func(t *testing.T) {
		env := newRegistrationBDDEnv(t)

		_, beginBody := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "charlie",
			"displayName":             "Charlie",
			"nickname":                "Evil Origin Key",
			"residentKey":             "required",
			"userVerification":        "required",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		var beginResp struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		}
		_ = json.Unmarshal(beginBody, &beginResp)

		badOriginPayload := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge: beginResp.PublicKey.Challenge,
			Origin:    "https://evil.example.com",
			RPID:      bddRPID,
			Flags:     0x5d,
			Format:    "none",
			CredID:    []byte("bdd-cred-charlie-1"),
		})
		status, body := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": beginResp.ChallengeID,
			"credential":  json.RawMessage(badOriginPayload),
		})
		assertErrorResponse(t, status, body, http.StatusBadRequest, "webauthn_verification_failed")

		if len(env.authEvents.events) != 1 {
			t.Fatalf("expected 1 auth event, got %d", len(env.authEvents.events))
		}
		ev := env.authEvents.events[0]
		if ev.EventType != "register_finish" || ev.Status != "failure" || ev.ErrorMessage == nil || *ev.ErrorMessage == "" {
			t.Fatalf("unexpected failure auth event: %+v", ev)
		}
		if !bytes.Contains(ev.CeremonyDetail, []byte("https://evil.example.com")) {
			t.Fatalf("expected ceremonyDetail to record mismatched origin, got %s", string(ev.CeremonyDetail))
		}
	})

	t.Run("DoD HTTP contract: invalid options return 400 invalid_request and duplicate credential returns 409", func(t *testing.T) {
		env := newRegistrationBDDEnv(t)

		badOptStatus, badOptBody := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "dave",
			"displayName":             "Dave",
			"nickname":                "Bad Options Key",
			"residentKey":             "invalid-enum",
			"userVerification":        "required",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		assertErrorResponse(t, badOptStatus, badOptBody, http.StatusBadRequest, "invalid_request")

		sharedCredID := []byte("bdd-shared-cred-id")

		_, begin1Body := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "dave",
			"displayName":             "Dave",
			"nickname":                "First Key",
			"residentKey":             "required",
			"userVerification":        "required",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		var begin1 struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		}
		_ = json.Unmarshal(begin1Body, &begin1)

		payload1 := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge: begin1.PublicKey.Challenge,
			Origin:    bddOrigin,
			RPID:      bddRPID,
			Flags:     0x5d,
			Format:    "none",
			CredID:    sharedCredID,
		})
		if st, _ := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": begin1.ChallengeID,
			"credential":  json.RawMessage(payload1),
		}); st != http.StatusCreated {
			t.Fatalf("expected 201 for first registration, got %d", st)
		}

		_, begin2Body := env.postJSON("/api/auth/register/begin", map[string]any{
			"username":                "erin",
			"displayName":             "Erin",
			"nickname":                "Duplicate Key",
			"residentKey":             "required",
			"userVerification":        "required",
			"authenticatorAttachment": "unspecified",
			"attestation":             "none",
		})
		var begin2 struct {
			ChallengeID string `json:"challengeId"`
			PublicKey   struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		}
		_ = json.Unmarshal(begin2Body, &begin2)

		payload2 := buildVirtualAttestation(t, virtualAttestationParams{
			Challenge: begin2.PublicKey.Challenge,
			Origin:    bddOrigin,
			RPID:      bddRPID,
			Flags:     0x5d,
			Format:    "none",
			CredID:    sharedCredID,
		})
		dupStatus, dupBody := env.postJSON("/api/auth/register/finish", map[string]any{
			"challengeId": begin2.ChallengeID,
			"credential":  json.RawMessage(payload2),
		})
		assertErrorResponse(t, dupStatus, dupBody, http.StatusConflict, "credential_already_exists")

		lastEvent := env.authEvents.events[len(env.authEvents.events)-1]
		if lastEvent.EventType != "register_finish" || lastEvent.Status != "failure" {
			t.Fatalf("expected failure register_finish event for duplicate credential, got %+v", lastEvent)
		}
	})
}

type registrationBDDEnv struct {
	router      http.Handler
	users       *inMemoryUserRepo
	credentials *inMemoryCredentialRepo
	challenges  *inMemoryChallengeRepo
	authEvents  *inMemoryAuthEventRepo
	now         time.Time
}

func newRegistrationBDDEnv(t *testing.T) *registrationBDDEnv {
	t.Helper()

	provider, err := infrawebauthn.NewRegistrationProvider(infrawebauthn.Config{
		RPID:          bddRPID,
		RPDisplayName: "FIDO2 Playground",
		RPOrigins:     []string{bddOrigin},
		Timeout:       5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("NewRegistrationProvider failed: %v", err)
	}

	env := &registrationBDDEnv{
		users:       newInMemoryUserRepo(),
		credentials: newInMemoryCredentialRepo(),
		challenges:  newInMemoryChallengeRepo(),
		authEvents:  &inMemoryAuthEventRepo{},
		now:         time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
	}

	regUseCase := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
		Users:        env.users,
		Credentials:  env.credentials,
		Challenges:   env.challenges,
		AuthEvents:   env.authEvents,
		Provider:     provider,
		Now:          func() time.Time { return env.now },
		ChallengeTTL: 5 * time.Minute,
	})

	env.router = presentationhttp.NewRouter(presentationhttp.RouterDeps{
		HealthUseCase:       stubHealthUseCase{status: domain.HealthStatus{Status: "ok", Service: "auth-server"}},
		RegistrationUseCase: regUseCase,
	})
	return env
}

func (e *registrationBDDEnv) postJSON(path string, payload any) (int, []byte) {
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func assertErrorResponse(t *testing.T, status int, body []byte, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("expected status %d, got %d (%s)", wantStatus, status, string(body))
	}
	var resp presentationhttp.ErrorResponseDTO
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("unmarshal error response: %v", err)
	}
	if resp.Error.Code != wantCode {
		t.Fatalf("expected error.code %q, got %q", wantCode, resp.Error.Code)
	}
}

type virtualAttestationParams struct {
	Challenge  string
	Origin     string
	RPID       string
	Flags      byte
	SignCount  uint32
	Transports []string
	Format     string
	CredID     []byte
}

func buildVirtualAttestation(t *testing.T, p virtualAttestationParams) []byte {
	t.Helper()

	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ECDSA key: %v", err)
	}

	xBytes := make([]byte, 32)
	yBytes := make([]byte, 32)
	privKey.X.FillBytes(xBytes)
	privKey.Y.FillBytes(yBytes)

	cosePubKey, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{
			KeyType:   2,
			Algorithm: -7,
		},
		Curve:  1,
		XCoord: xBytes,
		YCoord: yBytes,
	})
	if err != nil {
		t.Fatalf("marshal COSE key: %v", err)
	}

	rpIDHash := sha256.Sum256([]byte(p.RPID))
	aaguid := make([]byte, 16)
	authData := make([]byte, 0, 37+16+2+len(p.CredID)+len(cosePubKey))
	authData = append(authData, rpIDHash[:]...)
	authData = append(authData, p.Flags)
	var signCountBuf [4]byte
	binary.BigEndian.PutUint32(signCountBuf[:], p.SignCount)
	authData = append(authData, signCountBuf[:]...)
	authData = append(authData, aaguid...)
	var credLenBuf [2]byte
	binary.BigEndian.PutUint16(credLenBuf[:], uint16(len(p.CredID)))
	authData = append(authData, credLenBuf[:]...)
	authData = append(authData, p.CredID...)
	authData = append(authData, cosePubKey...)

	clientDataJSON, err := json.Marshal(map[string]any{
		"type":        "webauthn.create",
		"challenge":   p.Challenge,
		"origin":      p.Origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientDataJSON: %v", err)
	}

	attStmt := map[string]any{}
	if p.Format == "packed" {
		clientDataHash := sha256.Sum256(clientDataJSON)
		signedInput := slices.Concat(authData, clientDataHash[:])
		digest := sha256.Sum256(signedInput)
		sig, signErr := ecdsa.SignASN1(rand.Reader, privKey, digest[:])
		if signErr != nil {
			t.Fatalf("sign packed attestation: %v", signErr)
		}
		attStmt = map[string]any{
			"alg": int64(-7),
			"sig": sig,
		}
	}

	attestationObject, err := webauthncbor.Marshal(map[string]any{
		"fmt":      p.Format,
		"attStmt":  attStmt,
		"authData": authData,
	})
	if err != nil {
		t.Fatalf("marshal attestationObject: %v", err)
	}

	credIDEncoded := base64.RawURLEncoding.EncodeToString(p.CredID)
	payload, err := json.Marshal(map[string]any{
		"id":    credIDEncoded,
		"rawId": credIDEncoded,
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientDataJSON),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestationObject),
			"transports":        p.Transports,
		},
		"clientExtensionResults": map[string]any{},
	})
	if err != nil {
		t.Fatalf("marshal credential payload: %v", err)
	}
	return payload
}

type inMemoryUserRepo struct {
	mu         sync.Mutex
	byID       map[uuid.UUID]domain.User
	byUsername map[string]uuid.UUID
}

func newInMemoryUserRepo() *inMemoryUserRepo {
	return &inMemoryUserRepo{
		byID:       make(map[uuid.UUID]domain.User),
		byUsername: make(map[string]uuid.UUID),
	}
}

func (r *inMemoryUserRepo) Create(_ context.Context, user *domain.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byUsername[user.Username]; exists {
		return domain.ErrAlreadyExists
	}
	cp := *user
	cp.UserHandle = slices.Clone(user.UserHandle)
	r.byID[user.ID] = cp
	r.byUsername[user.Username] = user.ID
	return nil
}

func (r *inMemoryUserRepo) FindByID(_ context.Context, id uuid.UUID) (*domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.byID[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := u
	cp.UserHandle = slices.Clone(u.UserHandle)
	return &cp, nil
}

func (r *inMemoryUserRepo) FindByUsername(_ context.Context, username string) (*domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.byUsername[username]
	if !ok {
		return nil, domain.ErrNotFound
	}
	u := r.byID[id]
	cp := u
	cp.UserHandle = slices.Clone(u.UserHandle)
	return &cp, nil
}

func (r *inMemoryUserRepo) FindByUserHandle(_ context.Context, _ []byte) (*domain.User, error) {
	return nil, domain.ErrNotFound
}

func (r *inMemoryUserRepo) ListAll(_ context.Context) ([]domain.User, error) {
	return nil, nil
}

type inMemoryCredentialRepo struct {
	mu   sync.Mutex
	list []domain.Credential
}

func newInMemoryCredentialRepo() *inMemoryCredentialRepo {
	return &inMemoryCredentialRepo{}
}

func (r *inMemoryCredentialRepo) Create(_ context.Context, cred *domain.Credential) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.list {
		if bytes.Equal(existing.CredentialID, cred.CredentialID) {
			return domain.ErrAlreadyExists
		}
	}
	cp := *cred
	cp.CredentialID = slices.Clone(cred.CredentialID)
	cp.PublicKey = slices.Clone(cred.PublicKey)
	cp.Transports = slices.Clone(cred.Transports)
	r.list = append(r.list, cp)
	return nil
}

func (r *inMemoryCredentialRepo) FindByCredentialID(_ context.Context, _ []byte) (*domain.Credential, error) {
	return nil, domain.ErrNotFound
}

func (r *inMemoryCredentialRepo) ListByUserID(_ context.Context, userID uuid.UUID) ([]domain.Credential, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.Credential
	for _, c := range r.list {
		if c.UserID == userID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *inMemoryCredentialRepo) ListAll(_ context.Context) ([]domain.Credential, error) {
	return nil, nil
}

func (r *inMemoryCredentialRepo) UpdateUsage(_ context.Context, _ []byte, _ uint32, _ bool, _ bool, _ time.Time) error {
	return nil
}

func (r *inMemoryCredentialRepo) UpdateNickname(_ context.Context, _ uuid.UUID, _ string) error {
	return nil
}

func (r *inMemoryCredentialRepo) Delete(_ context.Context, _ uuid.UUID) error {
	return nil
}

type inMemoryChallengeRepo struct {
	mu    sync.Mutex
	items map[uuid.UUID]domain.ChallengeSession
}

func newInMemoryChallengeRepo() *inMemoryChallengeRepo {
	return &inMemoryChallengeRepo{
		items: make(map[uuid.UUID]domain.ChallengeSession),
	}
}

func (r *inMemoryChallengeRepo) Create(_ context.Context, ch *domain.ChallengeSession) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *ch
	cp.SessionData = slices.Clone(ch.SessionData)
	r.items[ch.ID] = cp
	return nil
}

func (r *inMemoryChallengeRepo) ConsumeByID(_ context.Context, id uuid.UUID, now time.Time) (*domain.ChallengeSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch, ok := r.items[id]
	if !ok {
		return nil, domain.ErrChallengeNotFoundOrExpired
	}
	delete(r.items, id)
	if !ch.ExpiresAt.After(now) {
		return nil, domain.ErrChallengeNotFoundOrExpired
	}
	return &ch, nil
}

func (r *inMemoryChallengeRepo) ListActive(_ context.Context, _ time.Time) ([]domain.ChallengeSession, error) {
	return nil, nil
}

func (r *inMemoryChallengeRepo) DeleteExpired(_ context.Context, _ time.Time) error {
	return nil
}

type inMemoryAuthEventRepo struct {
	mu     sync.Mutex
	events []domain.AuthEvent
}

func (r *inMemoryAuthEventRepo) Record(_ context.Context, ev *domain.AuthEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *ev
	cp.CredentialID = slices.Clone(ev.CredentialID)
	cp.CeremonyDetail = slices.Clone(ev.CeremonyDetail)
	r.events = append(r.events, cp)
	return nil
}

func (r *inMemoryAuthEventRepo) ListRecent(_ context.Context, _ int) ([]domain.AuthEvent, error) {
	return nil, nil
}
