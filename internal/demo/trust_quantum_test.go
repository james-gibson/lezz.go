package demo

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/james-gibson/isotope"
	"github.com/james-gibson/smoke-alarm/pkg/smokealarm"
)

// mldsaCertificateFixture provisions the certificate shape with post-quantum
// keys: an ML-DSA-65 root certifies an ML-DSA-65 cluster.
func mldsaCertificateFixture(t *testing.T, cluster string) (certB64, keyB64, rootName, rootKeyB64 string) {
	t.Helper()
	rootKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate root: %v", err)
	}
	clusterKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate cluster key: %v", err)
	}
	cert, err := isotope.SignCertificateMLDSA65(isotope.Certificate{
		Cluster:   cluster,
		PublicKey: base64.StdEncoding.EncodeToString(clusterKey.PublicKey().Bytes()),
		Issuer:    isotope.PublicSeedCluster,
		Scope:     []string{isotope.ScopeAttest},
	}, rootKey)
	if err != nil {
		t.Fatalf("sign certificate: %v", err)
	}
	body, err := json.Marshal(cert)
	if err != nil {
		t.Fatalf("marshal certificate: %v", err)
	}
	return base64.StdEncoding.EncodeToString(body),
		base64.StdEncoding.EncodeToString(clusterKey.Bytes()),
		isotope.PublicSeedCluster,
		base64.StdEncoding.EncodeToString(rootKey.PublicKey().Bytes())
}

// TestMLDSACertificateTrustIsProvisionedAndSurvivesRotation is the post-quantum
// certificate shape end to end: lezz carries the key, signs an ML-DSA receipt,
// and the alarm pins the ML-DSA root.
func TestMLDSACertificateTrustIsProvisionedAndSurvivesRotation(t *testing.T) {
	dir := t.TempDir()
	certB64, keyB64, root, rootKey := mldsaCertificateFixture(t, "lab-42")
	t.Setenv(envTrustCert, certB64)
	t.Setenv(envTrustKey, keyB64)
	t.Setenv(envTrustRoot, root)
	t.Setenv(envTrustRootKey, rootKey)

	trust, err := loadOrMintTrust(dir, "lab-42", TrustCertificate)
	if err != nil {
		t.Fatalf("loadOrMintTrust: %v", err)
	}
	if trust.kind() != TrustCertificate || !trust.ok() {
		t.Fatalf("trust = %+v, want a usable certificate shape", trust)
	}

	// The alarm config pins a 1952-byte ML-DSA key, and the alarm parses it.
	rendered := trust.yaml()
	if !strings.Contains(rendered, "roots:") || !strings.Contains(rendered, rootKey) {
		t.Fatalf("alarm config does not pin the ML-DSA root:\n%s", rendered)
	}
	if _, parseErr := smokealarm.ParseConfig([]byte("version: \"1\"\n" + rendered)); parseErr != nil {
		t.Fatalf("parse alarm config with an ML-DSA root: %v\n%s", parseErr, rendered)
	}

	endpoint := "127.0.0.1:19401"
	att := trust.attestation(endpoint)
	if att == nil || att.EffectiveScheme() != isotope.SchemeMLDSA65 {
		t.Fatalf("attestation = %+v, want ml-dsa-65", att)
	}
	rootPub, err := mldsa.NewPublicKey(mldsa.MLDSA65(), mustDecodeB64(t, rootKey))
	if err != nil {
		t.Fatalf("decode ML-DSA root: %v", err)
	}
	keyring := isotope.Keyring{MLDSARoots: map[string]*mldsa.PublicKey{root: rootPub}}
	if verifyErr := att.VerifyWith(keyring, endpoint, time.Now(), 0); verifyErr != nil {
		t.Fatalf("ML-DSA receipt does not verify against the pinned root: %v", verifyErr)
	}

	// Rotation reuses the state, not the environment.
	t.Setenv(envTrustCert, "")
	t.Setenv(envTrustKey, "")
	t.Setenv(envTrustRoot, "")
	t.Setenv(envTrustRootKey, "")
	rotated, err := loadOrMintTrust(dir, "lab-42", TrustCertificate)
	if err != nil {
		t.Fatalf("rotation: %v", err)
	}
	if string(rotated.KeyMaterial) != keyB64Decoded(t, keyB64) {
		t.Fatal("rotation minted a new signing key, which would invalidate the certificate")
	}
	if got := rotated.attestation(endpoint); got == nil {
		t.Fatal("rotation produced no attestation")
	} else if err := got.VerifyWith(keyring, endpoint, time.Now(), 0); err != nil {
		t.Fatalf("rotated receipt does not verify: %v", err)
	}
}

// TestEd25519RootCertifiesAnMLDSACluster is the migration shape lezz can hand
// out before the root itself is rotated.
func TestEd25519RootCertifiesAnMLDSACluster(t *testing.T) {
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate root: %v", err)
	}
	clusterKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate cluster key: %v", err)
	}
	cert, err := isotope.SignCertificate(isotope.Certificate{
		Cluster:   "lab-42",
		PublicKey: base64.StdEncoding.EncodeToString(clusterKey.PublicKey().Bytes()),
		Issuer:    isotope.PublicSeedCluster,
		Scope:     []string{isotope.ScopeAttest},
	}, rootPriv)
	if err != nil {
		t.Fatalf("sign certificate: %v", err)
	}
	body, err := json.Marshal(cert)
	if err != nil {
		t.Fatalf("marshal certificate: %v", err)
	}
	t.Setenv(envTrustCert, base64.StdEncoding.EncodeToString(body))
	t.Setenv(envTrustKey, base64.StdEncoding.EncodeToString(clusterKey.Bytes()))
	t.Setenv(envTrustRoot, isotope.PublicSeedCluster)
	t.Setenv(envTrustRootKey, base64.StdEncoding.EncodeToString(rootPub))

	trust, err := loadOrMintTrust(t.TempDir(), "lab-42", TrustCertificate)
	if err != nil {
		t.Fatalf("loadOrMintTrust: %v", err)
	}
	att := trust.attestation("127.0.0.1:19402")
	if att == nil || att.EffectiveScheme() != isotope.SchemeMLDSA65 {
		t.Fatalf("attestation = %+v, want ml-dsa-65 under an Ed25519 root", att)
	}
	keyring := isotope.Keyring{Roots: map[string]ed25519.PublicKey{isotope.PublicSeedCluster: rootPub}}
	if err := att.VerifyWith(keyring, "127.0.0.1:19402", time.Now(), 0); err != nil {
		t.Fatalf("ML-DSA receipt under an Ed25519 root does not verify: %v", err)
	}
}

func mustDecodeB64(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	return raw
}

func keyB64Decoded(t *testing.T, s string) string {
	t.Helper()
	return string(mustDecodeB64(t, s))
}
