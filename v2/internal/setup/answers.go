package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aam/internal/config"
	"aam/internal/secrets"
)

// Answers holds the installer's JSON answers file (03 s10.8).
type Answers struct {
	FirmName       string   `json:"firm_name"`
	SourceMode     string   `json:"source_mode"`
	SourcePath     string   `json:"source_path"`
	CloudBucket    string   `json:"cloud_bucket"`
	CloudPrefix    string   `json:"cloud_prefix"`
	CloudSchedule  string   `json:"cloud_schedule"`
	SMTPHost       string   `json:"smtp_host"`
	SMTPPort       int      `json:"smtp_port"`
	SMTPUsername   string   `json:"smtp_username"`
	Sender         string   `json:"sender"`
	Alerts         []string `json:"alerts"`
	Reports        []string `json:"reports"`
	HealthcheckURL string   `json:"healthcheck_url"`
	DashboardListen string  `json:"dashboard_listen"`
	PublicURL      string   `json:"public_url"`
	SMTPPassword   string   `json:"smtp_password"`
	GCSKeyJSON     string   `json:"gcs_key_json"`
	ServiceAccount string   `json:"service_account"`
}

// ReadAnswers reads the JSON answers file, then overwrites it with zeros, syncs, closes, and deletes it.
func ReadAnswers(path string) (Answers, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Answers{}, err
	}
	// Destroy the answers file before doing anything else.
	if err := shredAndRemove(path, len(raw)); err != nil {
		return Answers{}, fmt.Errorf("setup: destroy answers file: %w", err)
	}
	var a Answers
	if err := json.Unmarshal(raw, &a); err != nil {
		return Answers{}, fmt.Errorf("setup: parse answers: %w", err)
	}
	if strings.TrimSpace(a.FirmName) == "" || strings.TrimSpace(a.SourcePath) == "" || strings.TrimSpace(a.CloudBucket) == "" {
		return Answers{}, errors.New("setup: answers missing required fields (firm_name, source_path, cloud_bucket)")
	}
	return a, nil
}

func shredAndRemove(path string, length int) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if length > 0 {
		zeros := make([]byte, length)
		_, _ = f.WriteAt(zeros, 0)
		_ = f.Sync()
	}
	_ = f.Close()
	return os.Remove(path)
}

// ToConfig builds a validated Config from Answers.
func (a Answers) ToConfig() config.Config {
	cfg := config.Default()
	cfg.SchemaVersion = 1
	cfg.FirmName = a.FirmName
	if a.SourceMode != "" {
		cfg.Source.Mode = a.SourceMode
	} else {
		cfg.Source.Mode = "whole_drive"
	}
	cfg.Source.Path = filepath.Clean(a.SourcePath)
	cfg.Cloud.Bucket = a.CloudBucket
	cfg.Cloud.Prefix = a.CloudPrefix
	if a.CloudSchedule != "" {
		cfg.Cloud.Schedule = a.CloudSchedule
	}
	if a.SMTPHost != "" {
		cfg.Notifications.SMTPHost = a.SMTPHost
	}
	if a.SMTPPort > 0 {
		cfg.Notifications.SMTPPort = a.SMTPPort
	}
	cfg.Notifications.SMTPUsername = a.SMTPUsername
	if a.Sender != "" {
		cfg.Notifications.Sender = a.Sender
	} else {
		cfg.Notifications.Sender = a.SMTPUsername
	}
	cfg.Notifications.Alerts = append([]string(nil), a.Alerts...)
	cfg.Notifications.Reports = append([]string(nil), a.Reports...)
	cfg.Notifications.HealthcheckURL = a.HealthcheckURL
	if a.DashboardListen != "" {
		cfg.Dashboard.Listen = a.DashboardListen
	}
	cfg.Dashboard.PublicURL = a.PublicURL
	return cfg
}

// ApplySecrets writes SMTPPassword and GCSKeyJSON from Answers into st.
func (a Answers) ApplySecrets(st *secrets.Store) error {
	if st == nil {
		return errors.New("setup: nil secrets store")
	}
	if a.SMTPPassword != "" {
		if _, err := st.Set(secrets.NameSMTPPassword, []byte(a.SMTPPassword)); err != nil {
			return err
		}
	}
	if a.GCSKeyJSON != "" {
		if _, err := st.Set(secrets.NameGCSKeyJSON, []byte(a.GCSKeyJSON)); err != nil {
			return err
		}
	}
	return nil
}

// SplitAccount splits ".\AamBackupSvc" into (".", "AamBackupSvc").
func SplitAccount(a string) (domain, user string) {
	if idx := strings.IndexByte(a, '\\'); idx >= 0 {
		return a[:idx], a[idx+1:]
	}
	return ".", a
}
