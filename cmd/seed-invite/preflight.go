package main

import (
	"fmt"
	"net"
	"strings"

	"github.com/james-gibson/lezz.go/internal/announce"
)

// MinSeedSecretBytes is the floor for the operator token this plane injects on
// the outbound hop. The front refuses a shorter one anyway, so failing here is
// the earlier and clearer error: a 12-byte token configured here surfaces as an
// "upstream" quarantine at the edge instead of as a config mistake.
const MinSeedSecretBytes = 32

// placeholderMarkers are the shapes a config carries before an operator has
// filled it in. A published repository is the threat model: these strings are
// known, so serving with one is serving with a public credential.
var placeholderMarkers = []string{"replace_with", "changeme", "generate_with", "<token>", "<key>", "example"}

// CheckDeployable refuses a configuration that would put an unauthenticated or
// weakly authenticated address plane on the WAN. It is a fail-closed preflight:
// the process exits non-zero with the reason and the fix, rather than starting
// and hoping an operator notices.
//
// The rules are about the *effect* of the bind, not the intent:
//
//   - loopback is always allowed; the request path stays fail-closed there
//   - a non-loopback bind must terminate TLS here, or say out loud that TLS is
//     terminated in front of it (AllowPlaintextWAN)
//   - the token, when set, is at least MinSeedSecretBytes — it is a credential
//     to the front, and a short one is refused at the far end of the hop
//   - the announcement key must meet announce.MinKeyBytes, because it is the
//     only thing that makes a TXT record meaningful (the transport is untrusted)
//   - placeholder values are refused everywhere, because a placeholder is a
//     published credential no matter how narrow the bind
func CheckDeployable(cfg Config) error {
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return fmt.Errorf("tls_cert and tls_key must be set together")
	}
	if isPlaceholder(cfg.Token) {
		return fmt.Errorf("token is a placeholder (%q); generate one with: openssl rand -base64 32", cfg.Token)
	}
	if isPlaceholder(cfg.AnnounceKey) {
		return fmt.Errorf("announce_key is a placeholder; generate one with: openssl rand -base64 32")
	}
	if cfg.Token != "" && len(cfg.Token) < MinSeedSecretBytes {
		return fmt.Errorf("token is %d bytes, need at least %d; the front refuses a shorter one anyway", len(cfg.Token), MinSeedSecretBytes)
	}
	// An unset key is only an error when announcements are enforced, which
	// validateResolvedConfig reports; a set one is always held to the floor.
	if cfg.AnnounceKey != "" {
		if _, err := announce.DecodeKey(cfg.AnnounceKey); err != nil {
			return fmt.Errorf("announce key: %w", err)
		}
	}

	public, err := isPublicBind(cfg.Addr)
	if err != nil {
		return err
	}
	if !public {
		return nil
	}
	if cfg.TLSCert == "" && !cfg.AllowPlaintextWAN {
		return fmt.Errorf("refusing to bind %q without TLS: set tls_cert/tls_key, or set allow_plaintext_wan with TLS terminated in front", cfg.Addr)
	}
	return nil
}

// validateResolvedConfig is the whole "can this config serve" question, in the
// order an operator wants the answer: deployable first, then the requirements
// main would otherwise fatal on mid-startup. -check-config runs exactly this,
// so a supervisor is never installed around a config that cannot serve.
func validateResolvedConfig(cfg Config) error {
	if err := CheckDeployable(cfg); err != nil {
		return err
	}
	if cfg.Registry == "" {
		return fmt.Errorf("-registry is required")
	}
	if cfg.RequireAnnouncement {
		if cfg.Seed == "" {
			return fmt.Errorf("seed is required when announcements are enforced")
		}
		if cfg.DNSDomain == "" && !cfg.MDNS {
			return fmt.Errorf("configure dns-domain or mdns so a signed expectation can arrive")
		}
		if _, err := announce.DecodeKey(cfg.AnnounceKey); err != nil {
			return fmt.Errorf("announce key: %w", err)
		}
	}
	return nil
}

// isPublicBind reports whether an address is reachable beyond the loopback
// interface. The empty host means every interface.
func isPublicBind(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, fmt.Errorf("addr %q is not host:port: %w", addr, err)
	}
	if host == "" {
		return true, nil
	}
	if strings.EqualFold(host, "localhost") {
		return false, nil
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		// A hostname we cannot resolve at startup: treat as public, so the
		// strict rules apply rather than guessing it is loopback.
		return true, nil
	}
	return !ip.IsLoopback(), nil
}

func isPlaceholder(value string) bool {
	if value == "" {
		return false
	}
	lower := strings.ToLower(value)
	for _, marker := range placeholderMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
