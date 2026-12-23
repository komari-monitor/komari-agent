package hostcmd

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/komari-monitor/komari-agent/core/credentials"
	securityv1 "github.com/r11234567/komari-proto/gen/go/komari/security/v1"
	"github.com/r11234567/komari-proto/signatures"
)

func signTestUpgradeIntent(t *testing.T, alg securityv1.SignatureAlgorithm, algName, keyID string, intent PanelUpgradeIntent) (PanelUpgradeIntent, []credentials.PinnedKey) {
	t.Helper()
	pub, priv, err := signatures.Generate(alg)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	intent.KeyID = keyID
	intent.Algorithm = algName
	msg, err := panelUpgradeSigningBytes(intent)
	if err != nil {
		t.Fatalf("signing bytes: %v", err)
	}
	sig, err := signatures.Sign(alg, priv, msg)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	intent.Signature = base64.StdEncoding.EncodeToString(sig)
	keys := []credentials.PinnedKey{{
		KeyID:     keyID,
		Algorithm: int32(alg),
		Value:     base64.StdEncoding.EncodeToString(pub),
	}}
	return intent, keys
}

func TestVerifyPanelUpgradeIntent(t *testing.T) {
	now := time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC)
	base := PanelUpgradeIntent{
		AgentID:       "agent-1",
		TargetVersion: "v2.4.11",
		Nonce:         "nonce-123",
		IssuedAt:      now.Add(-time.Minute).Format(time.RFC3339),
		ExpiresAt:     now.Add(time.Hour).Format(time.RFC3339),
	}

	t.Run("valid ML-DSA-65", func(t *testing.T) {
		intent, keys := signTestUpgradeIntent(t, signatures.MLDSA65, "ML-DSA-65", "pq-1", base)
		if err := verifyPanelUpgradeIntent(intent, "agent-1", keys, now); err != nil {
			t.Fatalf("expected valid intent, got %v", err)
		}
	})

	t.Run("valid Ed25519", func(t *testing.T) {
		intent, keys := signTestUpgradeIntent(t, signatures.Ed25519, "Ed25519", "ed-1", base)
		if err := verifyPanelUpgradeIntent(intent, "agent-1", keys, now); err != nil {
			t.Fatalf("expected valid intent, got %v", err)
		}
	})

	t.Run("wrong agent id rejected", func(t *testing.T) {
		intent, keys := signTestUpgradeIntent(t, signatures.Ed25519, "Ed25519", "ed-1", base)
		if err := verifyPanelUpgradeIntent(intent, "agent-2", keys, now); err == nil {
			t.Fatal("expected mismatch error")
		}
	})

	t.Run("expired rejected", func(t *testing.T) {
		intent, keys := signTestUpgradeIntent(t, signatures.Ed25519, "Ed25519", "ed-1", base)
		if err := verifyPanelUpgradeIntent(intent, "agent-1", keys, now.Add(2*time.Hour)); err == nil {
			t.Fatal("expected expired error")
		}
	})

	t.Run("tampered version rejected", func(t *testing.T) {
		intent, keys := signTestUpgradeIntent(t, signatures.Ed25519, "Ed25519", "ed-1", base)
		intent.TargetVersion = "v2.4.12"
		if err := verifyPanelUpgradeIntent(intent, "agent-1", keys, now); err == nil {
			t.Fatal("expected signature verification error")
		}
	})

	t.Run("invalid release tags rejected", func(t *testing.T) {
		for _, bad := range []string{"", "latest", ".", "v1..2", "v1/2"} {
			copyIntent := base
			copyIntent.TargetVersion = bad
			intent, keys := signTestUpgradeIntent(t, signatures.Ed25519, "Ed25519", "ed-1", copyIntent)
			if err := verifyPanelUpgradeIntent(intent, "agent-1", keys, now); err == nil {
				t.Fatalf("expected tag %q to be rejected", bad)
			}
		}
	})

	t.Run("expired key rejected", func(t *testing.T) {
		intent, keys := signTestUpgradeIntent(t, signatures.Ed25519, "Ed25519", "ed-1", base)
		past := now.Add(-time.Second)
		keys[0].NotAfter = &past
		if err := verifyPanelUpgradeIntent(intent, "agent-1", keys, now); err == nil {
			t.Fatal("expected expired key to be rejected")
		}
	})

	t.Run("version normalization", func(t *testing.T) {
		if normalizeUpgradeVersion("v2.4.11") != normalizeUpgradeVersion("2.4.11") {
			t.Fatal("expected normalized versions to match")
		}
	})
}
