package hostcmd

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/komari-monitor/komari-agent/core/credentials"
	securityv1 "github.com/r11234567/komari-proto/gen/go/komari/security/v1"
	"github.com/r11234567/komari-proto/signatures"
)

const panelUpgradeIntentSchema = "komari-agent-upgrade-v1"

// PanelUpgradeIntent is a panel-signed request asking komari-host to upgrade
// the local installation to an exact publisher-signed release tag. It does not
// replace release signature verification against ReleaseKeys.
type PanelUpgradeIntent struct {
	AgentID       string `json:"agent_id"`
	TargetVersion string `json:"target_version"`
	Nonce         string `json:"nonce"`
	IssuedAt      string `json:"issued_at"`
	ExpiresAt     string `json:"expires_at"`
	KeyID         string `json:"key_id"`
	Algorithm     string `json:"algorithm"`
	Signature     string `json:"signature"`
}

type appliedUpgradeRecord struct {
	Version string    `json:"version"`
	Nonce   string    `json:"nonce"`
	At      time.Time `json:"at"`
}

func panelUpgradeSigningBytes(intent PanelUpgradeIntent) ([]byte, error) {
	tuple := []string{
		panelUpgradeIntentSchema,
		intent.AgentID,
		intent.TargetVersion,
		intent.Nonce,
		intent.IssuedAt,
		intent.ExpiresAt,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tuple); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func parseUpgradeAlgorithm(name string) (securityv1.SignatureAlgorithm, error) {
	switch name {
	case "ML-DSA-65":
		return signatures.MLDSA65, nil
	case "Ed25519":
		return signatures.Ed25519, nil
	default:
		return securityv1.SignatureAlgorithm_SIGNATURE_ALGORITHM_UNSPECIFIED, fmt.Errorf("unsupported upgrade intent algorithm %q", name)
	}
}

func validateReleaseTag(version string) error {
	if version == "" || len(version) > 100 || strings.Contains(version, "..") {
		return errors.New("an exact release tag is required (release builds embed it; local builds require explicitly staged artifacts)")
	}
	for _, r := range version {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-+", r)) {
			return errors.New("invalid release tag")
		}
	}
	if version == "latest" || version == "." {
		return errors.New("an exact release tag is required")
	}
	return nil
}

func normalizeUpgradeVersion(version string) string {
	return strings.TrimPrefix(strings.TrimSpace(version), "v")
}

func verifyPanelUpgradeIntent(intent PanelUpgradeIntent, expectedAgentID string, panelKeys []credentials.PinnedKey, now time.Time) error {
	if expectedAgentID == "" || intent.AgentID != expectedAgentID {
		return errors.New("upgrade intent agent_id mismatch")
	}
	if err := validateReleaseTag(intent.TargetVersion); err != nil {
		return err
	}
	if strings.TrimSpace(intent.Nonce) == "" || len(intent.Nonce) > 128 {
		return errors.New("upgrade intent nonce is invalid")
	}
	if intent.KeyID == "" {
		return errors.New("upgrade intent key_id is required")
	}
	issuedAt, err := time.Parse(time.RFC3339, intent.IssuedAt)
	if err != nil {
		return fmt.Errorf("invalid upgrade intent issued_at: %w", err)
	}
	expiresAt, err := time.Parse(time.RFC3339, intent.ExpiresAt)
	if err != nil {
		return fmt.Errorf("invalid upgrade intent expires_at: %w", err)
	}
	if !expiresAt.After(issuedAt) {
		return errors.New("upgrade intent expires_at must be after issued_at")
	}
	if now.After(expiresAt) {
		return errors.New("upgrade intent has expired")
	}
	if issuedAt.After(now.Add(5 * time.Minute)) {
		return errors.New("upgrade intent issued_at is too far in the future")
	}
	alg, err := parseUpgradeAlgorithm(intent.Algorithm)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(intent.Signature)
	if err != nil {
		return fmt.Errorf("invalid upgrade intent signature encoding: %w", err)
	}
	message, err := panelUpgradeSigningBytes(intent)
	if err != nil {
		return err
	}
	for _, k := range panelKeys {
		if k.KeyID != intent.KeyID || k.Algorithm != int32(alg) {
			continue
		}
		if k.NotBefore.After(now) || (k.NotAfter != nil && !now.Before(*k.NotAfter)) {
			continue
		}
		pub, decErr := base64.StdEncoding.DecodeString(k.Value)
		if decErr != nil {
			continue
		}
		if signatures.Verify(alg, pub, message, sig) {
			return nil
		}
	}
	return errors.New("upgrade intent signature is not trusted by pinned panel keys")
}
