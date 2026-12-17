package client

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"github.com/suyori-project/sdk-go/secrets"
)

const (
	// PKCEMethodS256 is the RFC 7636 SHA-256 PKCE code challenge method.
	PKCEMethodS256 = "S256"

	pkceMinVerifierLen = 43
	pkceMaxVerifierLen = 128
	pkceEntropyBytes   = 64 // Encodes to 86 base64url chars (512 bits of entropy).
)

// PKCEPair holds an RFC 7636 PKCE S256 verifier (redacted via secrets.SecretString)
// alongside its derived SHA-256 base64url code challenge.
type PKCEPair struct {
	Verifier  secrets.SecretString
	Challenge string
	Method    string
}

// GeneratePKCE generates a high-entropy RFC 7636 PKCE S256 verifier/challenge pair.
func GeneratePKCE() (PKCEPair, error) {
	buf := make([]byte, pkceEntropyBytes)
	if _, err := rand.Read(buf); err != nil {
		return PKCEPair{}, fmt.Errorf("generate PKCE entropy: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	challenge, err := DerivePKCEChallenge(verifier)
	if err != nil {
		return PKCEPair{}, err
	}
	return PKCEPair{
		Verifier:  secrets.New(verifier),
		Challenge: challenge,
		Method:    PKCEMethodS256,
	}, nil
}

// DerivePKCEChallenge validates verifier according to RFC 7636 Section 4.1
// and derives the S256 challenge BASE64URL-ENCODE(SHA256(ASCII(verifier))) without padding.
func DerivePKCEChallenge(verifier string) (string, error) {
	if len(verifier) < pkceMinVerifierLen || len(verifier) > pkceMaxVerifierLen {
		return "", fmt.Errorf(
			"invalid PKCE verifier length %d: must be between %d and %d characters",
			len(verifier),
			pkceMinVerifierLen,
			pkceMaxVerifierLen,
		)
	}
	for i := range len(verifier) {
		if !isPKCEUnreserved(verifier[i]) {
			return "", fmt.Errorf("invalid PKCE verifier character at index %d", i)
		}
	}
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

func isPKCEUnreserved(b byte) bool {
	return (b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		(b >= '0' && b <= '9') ||
		b == '-' || b == '.' || b == '_' || b == '~'
}
