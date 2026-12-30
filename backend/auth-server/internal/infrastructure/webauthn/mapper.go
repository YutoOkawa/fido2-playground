package webauthn

import (
	"fmt"
	"slices"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/go-webauthn/webauthn/protocol"
)

// BuildAuthenticatorSelection converts domain registration options into protocol.AuthenticatorSelection without fallbacks.
func BuildAuthenticatorSelection(opts domain.RegistrationOptions) (protocol.AuthenticatorSelection, error) {
	var rk protocol.ResidentKeyRequirement
	var rrk *bool
	switch opts.ResidentKey {
	case domain.ResidentKeyRequired:
		rk = protocol.ResidentKeyRequirementRequired
		rrk = protocol.ResidentKeyRequired()
	case domain.ResidentKeyPreferred:
		rk = protocol.ResidentKeyRequirementPreferred
		rrk = protocol.ResidentKeyNotRequired()
	case domain.ResidentKeyDiscouraged:
		rk = protocol.ResidentKeyRequirementDiscouraged
		rrk = protocol.ResidentKeyNotRequired()
	default:
		return protocol.AuthenticatorSelection{}, fmt.Errorf("%w: invalid residentKey %q", domain.ErrInvalidInput, opts.ResidentKey)
	}

	var uv protocol.UserVerificationRequirement
	switch opts.UserVerification {
	case domain.UserVerificationRequired:
		uv = protocol.VerificationRequired
	case domain.UserVerificationPreferred:
		uv = protocol.VerificationPreferred
	case domain.UserVerificationDiscouraged:
		uv = protocol.VerificationDiscouraged
	default:
		return protocol.AuthenticatorSelection{}, fmt.Errorf("%w: invalid userVerification %q", domain.ErrInvalidInput, opts.UserVerification)
	}

	var attachment protocol.AuthenticatorAttachment
	switch opts.AuthenticatorAttachment {
	case domain.AuthenticatorAttachmentUnspecified:
		attachment = ""
	case domain.AuthenticatorAttachmentPlatform:
		attachment = protocol.Platform
	case domain.AuthenticatorAttachmentCrossPlatform:
		attachment = protocol.CrossPlatform
	default:
		return protocol.AuthenticatorSelection{}, fmt.Errorf("%w: invalid authenticatorAttachment %q", domain.ErrInvalidInput, opts.AuthenticatorAttachment)
	}

	return protocol.AuthenticatorSelection{
		AuthenticatorAttachment: attachment,
		RequireResidentKey:      rrk,
		ResidentKey:             rk,
		UserVerification:        uv,
	}, nil
}

// MapConveyancePreference converts domain AttestationPreference into protocol.ConveyancePreference without fallbacks.
func MapConveyancePreference(pref domain.AttestationPreference) (protocol.ConveyancePreference, error) {
	switch pref {
	case domain.AttestationNone:
		return protocol.PreferNoAttestation, nil
	case domain.AttestationIndirect:
		return protocol.PreferIndirectAttestation, nil
	case domain.AttestationDirect:
		return protocol.PreferDirectAttestation, nil
	case domain.AttestationEnterprise:
		return protocol.PreferEnterpriseAttestation, nil
	default:
		return "", fmt.Errorf("%w: invalid attestation %q", domain.ErrInvalidInput, pref)
	}
}

// ToCredentialDescriptors converts domain credentials into WebAuthn exclusion descriptors.
func ToCredentialDescriptors(creds []domain.Credential) []protocol.CredentialDescriptor {
	descriptors := make([]protocol.CredentialDescriptor, 0, len(creds))
	for _, cred := range creds {
		var transports []protocol.AuthenticatorTransport
		if len(cred.Transports) > 0 {
			transports = make([]protocol.AuthenticatorTransport, 0, len(cred.Transports))
			for _, t := range cred.Transports {
				transports = append(transports, protocol.AuthenticatorTransport(t))
			}
		}
		descriptors = append(descriptors, protocol.CredentialDescriptor{
			Type:         protocol.PublicKeyCredentialType,
			CredentialID: slices.Clone(cred.CredentialID),
			Transport:    transports,
		})
	}
	return descriptors
}
