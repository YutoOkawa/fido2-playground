package webauthn_test

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"testing"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	infrawebauthn "fido2-playground/backend/auth-server/internal/infrastructure/webauthn"
)

func TestDecodeClientDataJSON_ValidCases(t *testing.T) {
	tests := []struct {
		name     string
		raw      []byte
		expected domain.ClientDataTrace
	}{
		{
			name: "crossOrigin omitted defaults to false",
			raw:  []byte(`{"type":"webauthn.create","challenge":"test-challenge","origin":"https://mac-mini.example.ts.net"}`),
			expected: domain.ClientDataTrace{
				Type:        "webauthn.create",
				Challenge:   "test-challenge",
				Origin:      "https://mac-mini.example.ts.net",
				CrossOrigin: false,
			},
		},
		{
			name: "crossOrigin false explicit",
			raw:  []byte(`{"type":"webauthn.create","challenge":"test-challenge","origin":"https://mac-mini.example.ts.net","crossOrigin":false}`),
			expected: domain.ClientDataTrace{
				Type:        "webauthn.create",
				Challenge:   "test-challenge",
				Origin:      "https://mac-mini.example.ts.net",
				CrossOrigin: false,
			},
		},
		{
			name: "crossOrigin true",
			raw:  []byte(`{"type":"webauthn.create","challenge":"test-challenge","origin":"https://mac-mini.example.ts.net","crossOrigin":true}`),
			expected: domain.ClientDataTrace{
				Type:        "webauthn.create",
				Challenge:   "test-challenge",
				Origin:      "https://mac-mini.example.ts.net",
				CrossOrigin: true,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := infrawebauthn.DecodeClientDataJSON(tc.raw)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.expected {
				t.Fatalf("expected %+v, got %+v", tc.expected, got)
			}
		})
	}
}

func TestDecodeClientDataJSON_InvalidInputs_ReturnsErrInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		raw  []byte
	}{
		{name: "empty bytes", raw: nil},
		{name: "malformed json", raw: []byte(`{bad-json`)},
		{name: "missing type", raw: []byte(`{"challenge":"c","origin":"https://mac-mini.example.ts.net"}`)},
		{name: "missing challenge", raw: []byte(`{"type":"webauthn.create","origin":"https://mac-mini.example.ts.net"}`)},
		{name: "missing origin", raw: []byte(`{"type":"webauthn.create","challenge":"c"}`)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := infrawebauthn.DecodeClientDataJSON(tc.raw)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestDecodeAuthenticatorFlags_BitMapping(t *testing.T) {
	tests := []struct {
		name     string
		flags    byte
		expected domain.AuthenticatorFlags
	}{
		{
			name:     "0x00 all false",
			flags:    0x00,
			expected: domain.AuthenticatorFlags{},
		},
		{
			name:  "0x5d UP UV BE BS AT",
			flags: 0x5d,
			expected: domain.AuthenticatorFlags{
				UP: true, UV: true, BE: true, BS: true, AT: true, ED: false,
			},
		},
		{
			name:  "0x41 UP AT",
			flags: 0x41,
			expected: domain.AuthenticatorFlags{
				UP: true, AT: true,
			},
		},
		{
			name:  "0xff all true including RFU bits",
			flags: 0xff,
			expected: domain.AuthenticatorFlags{
				UP: true, UV: true, BE: true, BS: true, AT: true, ED: true,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := infrawebauthn.DecodeAuthenticatorFlags(tc.flags)
			if got != tc.expected {
				t.Fatalf("expected %+v, got %+v", tc.expected, got)
			}
		})
	}
}

func TestDecodeAuthenticatorData_ValidAndBoundaryCases(t *testing.T) {
	rpIDHash := make([]byte, 32)
	for i := range rpIDHash {
		rpIDHash[i] = byte(i + 1)
	}

	t.Run("37 byte minimum without AT signCount 0", func(t *testing.T) {
		raw := make([]byte, 37)
		copy(raw[:32], rpIDHash)
		raw[32] = 0x01
		binary.BigEndian.PutUint32(raw[33:37], 0)

		got, err := infrawebauthn.DecodeAuthenticatorData(raw)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !slices.Equal(got.RPIDHash, rpIDHash) {
			t.Fatalf("unexpected rpIdHash: %x", got.RPIDHash)
		}
		if got.SignCount != 0 {
			t.Fatalf("expected signCount 0, got %d", got.SignCount)
		}
		if got.AAGUID != nil {
			t.Fatalf("expected nil AAGUID, got %v", got.AAGUID)
		}
		if !got.Flags.UP || got.Flags.AT {
			t.Fatalf("unexpected flags: %+v", got.Flags)
		}
	})

	t.Run("37 byte minimum without AT signCount MaxUint32", func(t *testing.T) {
		raw := make([]byte, 37)
		copy(raw[:32], rpIDHash)
		raw[32] = 0x05
		binary.BigEndian.PutUint32(raw[33:37], math.MaxUint32)

		got, err := infrawebauthn.DecodeAuthenticatorData(raw)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.SignCount != math.MaxUint32 {
			t.Fatalf("expected signCount %d, got %d", uint32(math.MaxUint32), got.SignCount)
		}
	})

	t.Run("with AT flag and AAGUID", func(t *testing.T) {
		expectedAAGUID := uuid.MustParse("12345678-1234-4123-8123-1234567890ab")
		credID := []byte("test-cred-id")
		coseKey := []byte{0xa1, 0x01, 0x02}

		raw := make([]byte, 37+16+2+len(credID)+len(coseKey))
		copy(raw[:32], rpIDHash)
		raw[32] = 0x5d
		binary.BigEndian.PutUint32(raw[33:37], 7)
		copy(raw[37:53], expectedAAGUID[:])
		binary.BigEndian.PutUint16(raw[53:55], uint16(len(credID)))
		copy(raw[55:55+len(credID)], credID)
		copy(raw[55+len(credID):], coseKey)

		got, err := infrawebauthn.DecodeAuthenticatorData(raw)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.SignCount != 7 {
			t.Fatalf("expected signCount 7, got %d", got.SignCount)
		}
		if got.AAGUID == nil || *got.AAGUID != expectedAAGUID {
			t.Fatalf("expected AAGUID %s, got %v", expectedAAGUID, got.AAGUID)
		}
	})
}

func TestDecodeAuthenticatorData_TruncatedInputs_ReturnsErrInvalidInput(t *testing.T) {
	t.Run("shorter than 37 bytes", func(t *testing.T) {
		_, err := infrawebauthn.DecodeAuthenticatorData(make([]byte, 36))
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("AT set but shorter than 55 bytes", func(t *testing.T) {
		raw := make([]byte, 54)
		raw[32] = 0x41
		_, err := infrawebauthn.DecodeAuthenticatorData(raw)
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("AT set but shorter than 55 + credIDLen", func(t *testing.T) {
		raw := make([]byte, 58)
		raw[32] = 0x41
		binary.BigEndian.PutUint16(raw[53:55], 10)
		_, err := infrawebauthn.DecodeAuthenticatorData(raw)
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput, got %v", err)
		}
	})
}
