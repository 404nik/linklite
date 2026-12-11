package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	tokenA      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	tokenB      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	legacyToken = "legacy-token-0000000000000000000"
)

func TestAuthenticateBearerDerivesStableDistinctOwners(t *testing.T) {
	first, err := authenticateBearer(requestWithBearer(tokenA), AuthConfig{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := authenticateBearer(requestWithBearer(tokenA), AuthConfig{})
	if err != nil {
		t.Fatal(err)
	}
	other, err := authenticateBearer(requestWithBearer(tokenB), AuthConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if first.OwnerID == "" {
		t.Fatal("owner ID is empty for ordinary token")
	}
	if first.OwnerID != second.OwnerID || first.Fingerprint != second.Fingerprint {
		t.Fatalf("identity not stable: first=%+v second=%+v", first, second)
	}
	if first.OwnerID == other.OwnerID || first.Fingerprint == other.Fingerprint {
		t.Fatalf("distinct tokens share identity: first=%+v other=%+v", first, other)
	}
}

func TestAuthenticateBearerRejectsMalformedAndWeakCredentials(t *testing.T) {
	tests := []string{
		"",
		"Basic " + tokenA,
		"Bearer short",
		"Bearer " + tokenA + " extra",
		"Bearer token\n",
	}
	for _, header := range tests {
		r := httptest.NewRequest("GET", "/stats", nil)
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		_, err := authenticateBearer(r, AuthConfig{})
		if !errors.Is(err, errUnauthorized) {
			t.Fatalf("header %q err = %v, want errUnauthorized", header, err)
		}
	}
}

func TestAuthenticateBearerMapsLegacyTokenToReservedOwner(t *testing.T) {
	legacy, err := authenticateBearer(requestWithBearer(legacyToken), AuthConfig{LegacyToken: legacyToken})
	if err != nil {
		t.Fatal(err)
	}
	if legacy.OwnerID != legacyOwnerID {
		t.Fatalf("legacy owner = %q, want reserved empty owner", legacy.OwnerID)
	}
	if legacy.Fingerprint != "legacy" {
		t.Fatalf("legacy fingerprint = %q, want legacy", legacy.Fingerprint)
	}

	ordinary, err := authenticateBearer(requestWithBearer(legacyToken), AuthConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if ordinary.OwnerID == legacyOwnerID {
		t.Fatal("legacy token without config mapped to reserved owner")
	}
}

func TestAuthConfigRejectsWeakLegacyToken(t *testing.T) {
	if err := (AuthConfig{LegacyToken: "too-short"}).Validate(); err == nil {
		t.Fatal("Validate err = nil, want weak legacy token error")
	}
}

func TestAuthErrorsAndFingerprintsDoNotContainSecret(t *testing.T) {
	secret := "secret-token-value-000000000000000"
	owner, err := authenticateBearer(requestWithBearer(secret), AuthConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(owner.OwnerID, secret) || strings.Contains(owner.Fingerprint, secret) {
		t.Fatalf("derived identity contains secret: %+v", owner)
	}
	_, err = authenticateBearer(requestWithBearer("short-secret"), AuthConfig{})
	if err == nil || strings.Contains(err.Error(), "short-secret") {
		t.Fatalf("auth error leaks secret: %v", err)
	}
}

func requestWithBearer(token string) *http.Request {
	r := httptest.NewRequest("GET", "/stats", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}
