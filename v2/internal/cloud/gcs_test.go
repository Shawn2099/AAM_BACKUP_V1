package cloud_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"aam/internal/cloud"
	"aam/internal/core/target"
)

type fakeSecrets struct {
	vals map[string]string
	err  error
}

func (f fakeSecrets) Get(name string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.vals[name], nil
}

const validServiceAccountKey = `{"type":"service_account","client_email":"aam@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nABC\n-----END PRIVATE KEY-----\n"}`

// TestCLD001_012_RootRemoteEnv verifies Root, Remote, Name, Kind, and Env before/after Prepare.
func TestCLD001_012_RootRemoteEnv(t *testing.T) {
	g := cloud.New(cloud.Options{
		Bucket:     "my-bkt",
		Prefix:     "firm/data",
		SourceMode: "fy",
		Secrets:    fakeSecrets{vals: map[string]string{"gcs_key_json": validServiceAccountKey}},
	})

	if g.Name() != "cloud" || g.Kind() != "gcs" {
		t.Fatalf("Name=%q Kind=%q", g.Name(), g.Kind())
	}
	if got := g.Root(); got != "aam_gcs:my-bkt/firm/data" {
		t.Errorf("Root = %q", got)
	}
	if got := g.Remote(target.Pass{FY: "FY26-27"}); got != "aam_gcs:my-bkt/firm/data/FY26-27" {
		t.Errorf("Remote(FY) = %q", got)
	}
	if got := g.Remote(target.Pass{}); got != "aam_gcs:my-bkt/firm/data" {
		t.Errorf("Remote(whole_drive) = %q", got)
	}
	if g.Env() != nil {
		t.Errorf("Env before Prepare = %v, want nil", g.Env())
	}

	gNoPfx := cloud.New(cloud.Options{Bucket: "bkt2", SourceMode: "whole_drive"})
	if gNoPfx.Root() != "aam_gcs:bkt2" {
		t.Errorf("Root without prefix = %q", gNoPfx.Root())
	}

	if err := g.Prepare(context.Background(), nil, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	env := g.Env()
	if len(env) != 3 {
		t.Fatalf("Env len = %d, want 3: %v", len(env), env)
	}
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage") ||
		!strings.Contains(joined, "RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS=") ||
		!strings.Contains(joined, "RCLONE_CONFIG_AAM_GCS_BUCKET_POLICY_ONLY=true") {
		t.Errorf("unexpected Env: %v", env)
	}
	if len(g.RedactValues()) != 1 {
		t.Errorf("RedactValues = %v", g.RedactValues())
	}
}

// TestCLD013_018_PrepareFailuresFreeBytesFinish verifies Prepare errors, FreeBytes, DestIsLocal, Finish.
func TestCLD013_018_PrepareFailuresFreeBytesFinish(t *testing.T) {
	ctx := context.Background()

	// Missing / invalid key -> AAM-CLD-04
	for _, bad := range []string{"", "not json", `{"type":"authorized_user","client_email":"a@b","private_key":"k"}`} {
		g := cloud.New(cloud.Options{
			Bucket:  "b",
			Secrets: fakeSecrets{vals: map[string]string{"gcs_key_json": bad}},
		})
		err := g.Prepare(ctx, nil, target.PrepareOptions{})
		var fe *target.FaultError
		if !errors.As(err, &fe) || fe.Code != "AAM-CLD-04" {
			t.Errorf("bad key %q -> err=%v, want AAM-CLD-04", bad, err)
		}
		if g.Env() != nil {
			t.Errorf("Env must remain nil on failed Prepare")
		}
	}

	// Secret store error -> AAM-SYS-14
	gErr := cloud.New(cloud.Options{
		Bucket:  "b",
		Secrets: fakeSecrets{err: errors.New("dpapi failed")},
	})
	err := gErr.Prepare(ctx, nil, target.PrepareOptions{})
	var fe *target.FaultError
	if !errors.As(err, &fe) || fe.Code != "AAM-SYS-14" {
		t.Errorf("secrets err -> %v, want AAM-SYS-14", err)
	}

	fb, err := gErr.FreeBytes(ctx)
	if err != nil || fb != -1 {
		t.Errorf("FreeBytes = (%d, %v), want (-1, nil)", fb, err)
	}
	local, err := gErr.DestIsLocal(ctx, gErr.Root())
	if err != nil || local {
		t.Errorf("DestIsLocal = (%v, %v), want (false, nil)", local, err)
	}
	fin, err := gErr.Finish(ctx, target.FinishInput{OK: true})
	if err != nil || fin.Skipped != "not_applicable" {
		t.Errorf("Finish = (%+v, %v)", fin, err)
	}
}
