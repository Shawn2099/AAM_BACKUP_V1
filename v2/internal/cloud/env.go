package cloud

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

func validateAndCompactKey(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("gcs key is empty")
	}
	if len(trimmed) > 64*1024 {
		return "", errors.New("gcs key exceeds 64 KiB")
	}
	var obj struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
	}
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return "", errors.New("gcs key is not valid JSON")
	}
	if obj.Type != "service_account" {
		return "", errors.New("gcs key type must be service_account")
	}
	if obj.ClientEmail == "" || !strings.Contains(obj.ClientEmail, "@") {
		return "", errors.New("gcs key missing client_email")
	}
	if !strings.Contains(obj.PrivateKey, "PRIVATE KEY") {
		return "", errors.New("gcs key missing private_key")
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(trimmed)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func buildEnv(compactedKey string) []string {
	return []string{
		"RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage",
		"RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS=" + compactedKey,
		"RCLONE_CONFIG_AAM_GCS_BUCKET_POLICY_ONLY=true",
	}
}
