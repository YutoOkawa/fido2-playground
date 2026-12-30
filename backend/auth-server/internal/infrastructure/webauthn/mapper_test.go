package webauthn_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"fido2-playground/backend/auth-server/internal/domain"
	infrawebauthn "fido2-playground/backend/auth-server/internal/infrastructure/webauthn"
	"github.com/go-webauthn/webauthn/protocol"
)

func TestBuildAuthenticatorSelection_ValidCombinations(t *testing.T) {
	tests := []struct {
		name               string
		opts               domain.RegistrationOptions
		wantRequireRK      bool
		wantRK             protocol.ResidentKeyRequirement
		wantUV             protocol.UserVerificationRequirement
		wantAttachment     protocol.AuthenticatorAttachment
	}{
		{
			name: "required rk and unspecified attachment",
			opts: domain.RegistrationOptions{
				ResidentKey:             domain.ResidentKeyRequired,
				UserVerification:        domain.UserVerificationRequired,
				AuthenticatorAttachment: domain.AuthenticatorAttachmentUnspecified,
				Attestation:             domain.AttestationNone,
			},
			wantRequireRK:  true,
			wantRK:         protocol.ResidentKeyRequirementRequired,
			wantUV:         protocol.VerificationRequired,
			wantAttachment: "",
		},
		{
			name: "preferred rk and platform attachment",
			opts: domain.RegistrationOptions{
				ResidentKey:             domain.ResidentKeyPreferred,
				UserVerification:        domain.UserVerificationPreferred,
				AuthenticatorAttachment: domain.AuthenticatorAttachmentPlatform,
				Attestation:             domain.AttestationNone,
			},
			wantRequireRK:  false,
			wantRK:         protocol.ResidentKeyRequirementPreferred,
			wantUV:         protocol.VerificationPreferred,
			wantAttachment: protocol.Platform,
		},
		{
			name: "discouraged rk and cross-platform attachment",
			opts: domain.RegistrationOptions{
				ResidentKey:             domain.ResidentKeyDiscouraged,
				UserVerification:        domain.UserVerificationDiscouraged,
				AuthenticatorAttachment: domain.AuthenticatorAttachmentCrossPlatform,
				Attestation:             domain.AttestationDirect,
			},
			wantRequireRK:  false,
			wantRK:         protocol.ResidentKeyRequirementDiscouraged,
			wantUV:         protocol.VerificationDiscouraged,
			wantAttachment: protocol.CrossPlatform,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := infrawebauthn.BuildAuthenticatorSelection(tc.opts)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.RequireResidentKey == nil || *got.RequireResidentKey != tc.wantRequireRK {
				t.Fatalf("expected RequireResidentKey %v, got %v", tc.wantRequireRK, got.RequireResidentKey)
			}
			if got.ResidentKey != tc.wantRK {
				t.Fatalf("expected ResidentKey %q, got %q", tc.wantRK, got.ResidentKey)
			}
			if got.UserVerification != tc.wantUV {
				t.Fatalf("expected UserVerification %q, got %q", tc.wantUV, got.UserVerification)
			}
			if got.AuthenticatorAttachment != tc.wantAttachment {
				t.Fatalf("expected AuthenticatorAttachment %q, got %q", tc.wantAttachment, got.AuthenticatorAttachment)
			}
		})
	}
}

func TestBuildAuthenticatorSelection_InvalidEnums_ReturnsErrInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		opts domain.RegistrationOptions
	}{
		{
			name: "invalid residentKey",
			opts: domain.RegistrationOptions{
				ResidentKey:             "invalid",
				UserVerification:        domain.UserVerificationRequired,
				AuthenticatorAttachment: domain.AuthenticatorAttachmentUnspecified,
			},
		},
		{
			name: "invalid userVerification",
			opts: domain.RegistrationOptions{
				ResidentKey:             domain.ResidentKeyRequired,
				UserVerification:        "invalid",
				AuthenticatorAttachment: domain.AuthenticatorAttachmentUnspecified,
			},
		},
		{
			name: "invalid authenticatorAttachment",
			opts: domain.RegistrationOptions{
				ResidentKey:             domain.ResidentKeyRequired,
				UserVerification:        domain.UserVerificationRequired,
				AuthenticatorAttachment: "invalid",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := infrawebauthn.BuildAuthenticatorSelection(tc.opts)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestMapConveyancePreference(t *testing.T) {
	valid := []struct {
		in   domain.AttestationPreference
		want protocol.ConveyancePreference
	}{
		{domain.AttestationNone, protocol.PreferNoAttestation},
		{domain.AttestationIndirect, protocol.PreferIndirectAttestation},
		{domain.AttestationDirect, protocol.PreferDirectAttestation},
		{domain.AttestationEnterprise, protocol.PreferEnterpriseAttestation},
	}

	for _, tc := range valid {
		got, err := infrawebauthn.MapConveyancePreference(tc.in)
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("expected %q, got %q", tc.want, got)
		}
	}

	for _, bad := range []domain.AttestationPreference{"", "unknown"} {
		_, err := infrawebauthn.MapConveyancePreference(bad)
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for %q, got %v", bad, err)
		}
	}
}

func TestToCredentialDescriptors(t *testing.T) {
	empty := infrawebauthn.ToCredentialDescriptors(nil)
	if len(empty) != 0 {
		t.Fatalf("expected empty descriptors, got %d", len(empty))
	}

	creds := []domain.Credential{
		{
			CredentialID: []byte("test-cred-1"),
			Transports:   []string{"usb", "nfc"},
		},
		{
			CredentialID: []byte("test-cred-2"),
			Transports:   nil,
		},
	}

	got := infrawebauthn.ToCredentialDescriptors(creds)
	if len(got) != 2 {
		t.Fatalf("expected 2 descriptors, got %d", len(got))
	}
	if got[0].Type != protocol.PublicKeyCredentialType || !slices.Equal(got[0].CredentialID, []byte("test-cred-1")) {
		t.Fatalf("unexpected first descriptor: %+v", got[0])
	}
	if len(got[0].Transport) != 2 || got[0].Transport[0] != protocol.USB || got[0].Transport[1] != protocol.NFC {
		t.Fatalf("unexpected first descriptor transports: %+v", got[0].Transport)
	}
	if len(got[1].Transport) != 0 {
		t.Fatalf("expected empty transports for second descriptor, got %+v", got[1].Transport)
	}
}

func TestNewRegistrationProvider(t *testing.T) {
	provider, err := infrawebauthn.NewRegistrationProvider(infrawebauthn.Config{
		RPID:          "mac-mini.example.ts.net",
		RPDisplayName: "[TEST] FIDO2 Playground",
		RPOrigins:     []string{"https://mac-mini.example.ts.net"},
		Timeout:       5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if provider == nil {
		t.Fatal("expected non-nil provider")
	}

	invalidConfigs := []struct {
		name string
		cfg  infrawebauthn.Config
	}{
		{
			name: "empty RPID",
			cfg: infrawebauthn.Config{
				RPID:          "",
				RPDisplayName: "[TEST] Playground",
				RPOrigins:     []string{"https://mac-mini.example.ts.net"},
			},
		},
		{
			name: "empty RPDisplayName",
			cfg: infrawebauthn.Config{
				RPID:          "mac-mini.example.ts.net",
				RPDisplayName: "   ",
				RPOrigins:     []string{"https://mac-mini.example.ts.net"},
			},
		},
		{
			name: "empty RPOrigins",
			cfg: infrawebauthn.Config{
				RPID:          "mac-mini.example.ts.net",
				RPDisplayName: "[TEST] Playground",
				RPOrigins:     nil,
			},
		},
		{
			name: "invalid RPOrigin scheme",
			cfg: infrawebauthn.Config{
				RPID:          "mac-mini.example.ts.net",
				RPDisplayName: "[TEST] Playground",
				RPOrigins:     []string{"ftp://mac-mini.example.ts.net"},
			},
		},
	}

	for _, tc := range invalidConfigs {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := infrawebauthn.NewRegistrationProvider(tc.cfg); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
