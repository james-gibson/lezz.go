package main

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// strongKey is a valid 32-byte announcement key in the shape an operator pastes.
var strongKey = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte("k"), 32))

// strongToken is a token the front would accept.
var strongToken = strings.Repeat("t", MinSeedSecretBytes)

func deployableConfig() Config {
	cfg := defaultConfig()
	cfg.Registry = "http://127.0.0.1:18080"
	return cfg
}

// TestDeployableAllowsLoopbackDefaults pins the safe default: the shipped
// address is loopback, and a loopback plane needs no TLS.
func TestDeployableAllowsLoopbackDefaults(t *testing.T) {
	if err := CheckDeployable(deployableConfig()); err != nil {
		t.Fatalf("loopback defaults refused: %v", err)
	}
}

// TestDeployableRefusesAPublicBindWithoutTLS is the ingress-side rule the front
// already enforces; the plane that holds the token must not be looser.
func TestDeployableRefusesAPublicBindWithoutTLS(t *testing.T) {
	cfg := deployableConfig()
	cfg.Addr = "0.0.0.0:8080"
	cfg.Token = strongToken
	cfg.AnnounceKey = strongKey
	if err := CheckDeployable(cfg); err == nil {
		t.Fatal("a public bind without TLS was accepted")
	}

	cfg.AllowPlaintextWAN = true
	if err := CheckDeployable(cfg); err != nil {
		t.Fatalf("an explicit plaintext-WAN override was refused: %v", err)
	}

	cfg.AllowPlaintextWAN = false
	cfg.TLSCert = "/tmp/cert.pem"
	cfg.TLSKey = "/tmp/key.pem"
	if err := CheckDeployable(cfg); err != nil {
		t.Fatalf("a TLS-terminating public bind was refused: %v", err)
	}

	// Half of a TLS pair is not a TLS configuration.
	cfg.TLSKey = ""
	if err := CheckDeployable(cfg); err == nil {
		t.Fatal("tls_cert without tls_key was accepted")
	}
}

// TestDeployableRefusesShortTokens keeps the failure here instead of at the
// front: a short token is refused by the border anyway, and the far-end refusal
// reads as an upstream quarantine rather than as a config mistake.
func TestDeployableRefusesShortTokens(t *testing.T) {
	cfg := deployableConfig()
	cfg.Token = "invite-token" // 12 bytes — the shape the old tests used
	if err := CheckDeployable(cfg); err == nil {
		t.Fatal("a 12-byte token was accepted on loopback")
	}

	cfg.Token = strongToken
	if err := CheckDeployable(cfg); err != nil {
		t.Fatalf("a %d-byte token was refused: %v", MinSeedSecretBytes, err)
	}
}

// TestDeployableRefusesPlaceholders covers the template shapes: a published
// placeholder is a published credential, on any bind.
func TestDeployableRefusesPlaceholders(t *testing.T) {
	cfg := deployableConfig()
	cfg.Token = "REPLACE_WITH_AGREED_BEARER_TOKEN"
	if err := CheckDeployable(cfg); err == nil {
		t.Fatal("a placeholder token was accepted")
	}

	cfg.Token = strongToken
	cfg.AnnounceKey = "REPLACE_WITH_BASE64URL_32_BYTE_KEY_SHARED_WITH_THE_ANNOUNCER"
	if err := CheckDeployable(cfg); err == nil {
		t.Fatal("a placeholder announce key was accepted")
	}
}

// TestDeployableRefusesAShortAnnounceKey holds the HMAC floor at config time.
func TestDeployableRefusesAShortAnnounceKey(t *testing.T) {
	cfg := deployableConfig()
	cfg.AnnounceKey = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte("k"), 16))
	if err := CheckDeployable(cfg); err == nil {
		t.Fatal("a 16-byte announcement key was accepted")
	}
}

// TestValidateResolvedConfigCoversRuntimeRequirements is what -check-config
// runs: the same questions main would otherwise fatal on mid-startup.
func TestValidateResolvedConfigCoversRuntimeRequirements(t *testing.T) {
	cfg := deployableConfig()
	cfg.RequireAnnouncement = true
	cfg.Seed = "seed-42"
	cfg.DNSDomain = "_rot.seed-42.lab.example."
	cfg.AnnounceKey = strongKey
	if err := validateResolvedConfig(cfg); err != nil {
		t.Fatalf("a complete config was refused: %v", err)
	}

	noRegistry := cfg
	noRegistry.Registry = ""
	if err := validateResolvedConfig(noRegistry); err == nil {
		t.Fatal("a config with no registry passed")
	}

	noSeed := cfg
	noSeed.Seed = ""
	if err := validateResolvedConfig(noSeed); err == nil {
		t.Fatal("a config enforcing announcements with no seed passed")
	}

	noSource := cfg
	noSource.DNSDomain = ""
	noSource.MDNS = false
	if err := validateResolvedConfig(noSource); err == nil {
		t.Fatal("a config enforcing announcements with no DNS/mDNS source passed")
	}

	noKey := cfg
	noKey.AnnounceKey = ""
	if err := validateResolvedConfig(noKey); err == nil {
		t.Fatal("a config enforcing announcements with no key passed")
	}
}
