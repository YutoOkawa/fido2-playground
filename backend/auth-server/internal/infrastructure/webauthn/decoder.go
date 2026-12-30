package webauthn

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
)

const (
	minAuthDataLength     = 37
	minAttestedAuthLength = 55

	flagBitUP byte = 1 << 0
	flagBitUV byte = 1 << 2
	flagBitBE byte = 1 << 3
	flagBitBS byte = 1 << 4
	flagBitAT byte = 1 << 6
	flagBitED byte = 1 << 7
)

type rawClientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

// DecodeClientDataJSON decodes raw UTF-8 clientDataJSON bytes and validates required fields (type, challenge, origin).
func DecodeClientDataJSON(raw []byte) (domain.ClientDataTrace, error) {
	if len(raw) == 0 {
		return domain.ClientDataTrace{}, fmt.Errorf("%w: clientDataJSON must not be empty", domain.ErrInvalidInput)
	}

	var parsed rawClientData
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.ClientDataTrace{}, fmt.Errorf("%w: invalid clientDataJSON: %v", domain.ErrInvalidInput, err)
	}

	if parsed.Type == "" || parsed.Challenge == "" || parsed.Origin == "" {
		return domain.ClientDataTrace{}, fmt.Errorf("%w: clientDataJSON missing required fields (type, challenge, origin)", domain.ErrInvalidInput)
	}

	return domain.ClientDataTrace{
		Type:        parsed.Type,
		Challenge:   parsed.Challenge,
		Origin:      parsed.Origin,
		CrossOrigin: parsed.CrossOrigin,
	}, nil
}

// DecodeAuthenticatorFlags extracts W3C WebAuthn §6.1 bit flags (UP, UV, BE, BS, AT, ED) from the flags byte.
func DecodeAuthenticatorFlags(b byte) domain.AuthenticatorFlags {
	return domain.AuthenticatorFlags{
		UP: b&flagBitUP != 0,
		UV: b&flagBitUV != 0,
		BE: b&flagBitBE != 0,
		BS: b&flagBitBS != 0,
		AT: b&flagBitAT != 0,
		ED: b&flagBitED != 0,
	}
}

// DecodeAuthenticatorData decodes raw binary authenticatorData (minimum 37 bytes; >=55 bytes + credIDLen when AT=true).
func DecodeAuthenticatorData(raw []byte) (domain.AuthenticatorDataTrace, error) {
	if len(raw) < minAuthDataLength {
		return domain.AuthenticatorDataTrace{}, fmt.Errorf("%w: authenticatorData too short (%d bytes)", domain.ErrInvalidInput, len(raw))
	}

	flags := DecodeAuthenticatorFlags(raw[32])
	trace := domain.AuthenticatorDataTrace{
		RPIDHash:  slices.Clone(raw[:32]),
		Flags:     flags,
		SignCount: binary.BigEndian.Uint32(raw[33:37]),
	}

	if flags.AT {
		if len(raw) < minAttestedAuthLength {
			return domain.AuthenticatorDataTrace{}, fmt.Errorf("%w: attested authenticatorData too short (%d bytes)", domain.ErrInvalidInput, len(raw))
		}
		credIDLen := int(binary.BigEndian.Uint16(raw[53:55]))
		if len(raw) < minAttestedAuthLength+credIDLen {
			return domain.AuthenticatorDataTrace{}, fmt.Errorf("%w: authenticatorData truncated before credentialId end", domain.ErrInvalidInput)
		}
		var aaguid uuid.UUID
		copy(aaguid[:], raw[37:53])
		trace.AAGUID = &aaguid
	}

	return trace, nil
}
