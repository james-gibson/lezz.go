package announce

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// TestDecodeKeyRefusesAWeakKey is the floor the address plane relies on: a
// short HMAC key is brute-forceable offline from one captured announcement, and
// the announcement is the only thing that makes an untrusted TXT record
// meaningful.
func TestDecodeKeyRefusesAWeakKey(t *testing.T) {
	weak := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte("k"), 16))
	if _, err := DecodeKey(weak); err == nil {
		t.Fatal("a 16-byte key was accepted; the floor is 32 bytes")
	} else if !strings.Contains(err.Error(), "at least 32") {
		t.Fatalf("error = %v, want the 32-byte floor named", err)
	}

	strong := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte("k"), 32))
	key, err := DecodeKey(strong)
	if err != nil {
		t.Fatalf("a 32-byte key was refused: %v", err)
	}
	if len(key) != 32 {
		t.Fatalf("decoded key = %d bytes, want 32", len(key))
	}

	// Both encodings are accepted, because an operator may paste either.
	padded := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 32))
	if _, err := DecodeKey(padded); err != nil {
		t.Fatalf("standard base64 refused: %v", err)
	}
}
