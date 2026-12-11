package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const (
	// MinBearerTokenLength is intentionally high enough to rule out human words
	// and short identifiers as LinkLite owner capabilities.
	MinBearerTokenLength = 32
	legacyOwnerID        = ""
)

var errUnauthorized = errors.New("unauthorized")

// AuthConfig configures bearer-token authentication.
type AuthConfig struct {
	LegacyToken string
}

// Validate rejects configured credentials that would never authenticate.
func (c AuthConfig) Validate() error {
	if c.LegacyToken != "" && len(c.LegacyToken) < MinBearerTokenLength {
		return fmt.Errorf("legacy token must be at least %d characters", MinBearerTokenLength)
	}
	return nil
}

type ownerIdentity struct {
	OwnerID     string
	Fingerprint string
}

func authenticateBearer(r *http.Request, cfg AuthConfig) (ownerIdentity, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return ownerIdentity{}, errUnauthorized
	}
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t\r\n") {
		return ownerIdentity{}, errUnauthorized
	}
	if len(token) < MinBearerTokenLength {
		return ownerIdentity{}, errUnauthorized
	}
	if cfg.LegacyToken != "" && constantTimeEqual(token, cfg.LegacyToken) {
		return ownerIdentity{OwnerID: legacyOwnerID, Fingerprint: ownerFingerprint(legacyOwnerID)}, nil
	}
	ownerID := deriveOwnerID(token)
	return ownerIdentity{OwnerID: ownerID, Fingerprint: ownerFingerprint(ownerID)}, nil
}

func deriveOwnerID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func ownerFingerprint(ownerID string) string {
	if ownerID == legacyOwnerID {
		return "legacy"
	}
	sum := sha256.Sum256([]byte(ownerID))
	return hex.EncodeToString(sum[:6])
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
