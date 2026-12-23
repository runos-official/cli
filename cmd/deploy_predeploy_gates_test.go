package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/deploy"
)

// ---------------------------------------------------------------------------
// preDeployCodeDriftCheck, sidecar-vs-server cliUploadID comparison
// ---------------------------------------------------------------------------

// fakeArchivesEndpoint stands up an httptest.Server that serves
// ListCliArchives (path suffix /cli-archives) and returns an empty app
// payload for any other path so LoadLocalApp's downstream callers don't
// blow up. The yaml itself is loaded via apps.LoadLocalApp before the
// gate makes any HTTP call.
func fakeArchivesEndpoint(t *testing.T, archives []apps.CliArchive) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if olderServerDeployState(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		if strings.HasSuffix(r.URL.Path, "/cli-archives") {
			// Match the conductor's 9.0.0+ envelope shape that
			// ListCliArchives now expects (I8-K).
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cid":      "test-cid",
				"appId":    "test-id",
				"appName":  "test",
				"archives": archives,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPreDeployCodeDriftCheck_NoSidecarSkips(t *testing.T) {
	dir := t.TempDir()
	// Yaml is shaped right but no sidecar exists.
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")

	// Server should never be hit, but provide one anyway.
	srv := fakeArchivesEndpoint(t, []apps.CliArchive{{CliUploadID: "newer", PushTime: "2026-04-28T10:00:00Z"}})
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, false, false); err != nil {
		t.Errorf("expected nil (no baseline → skip), got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_NoNewerArchivesReturnsNil(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "v1"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	srv := fakeArchivesEndpoint(t, []apps.CliArchive{
		{CliUploadID: "v0", PushTime: "2026-04-26T10:00:00Z"},
		{CliUploadID: "v1", PushTime: "2026-04-27T10:00:00Z"}, // recorded
	})
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, false, false); err != nil {
		t.Errorf("expected nil (no newer archives), got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_RefusesWhenNewerArchivesExist(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "v1"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	srv := fakeArchivesEndpoint(t, []apps.CliArchive{
		{CliUploadID: "v1", PushTime: "2026-04-27T10:00:00Z"}, // recorded
		{CliUploadID: "v2", PushTime: "2026-04-27T11:00:00Z"}, // newer
		{CliUploadID: "v3", PushTime: "2026-04-28T09:00:00Z"}, // newer
	})
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, false, false)
	if err == nil {
		t.Fatal("expected refusal when server has newer deploys")
	}
	if !strings.Contains(err.Error(), "code drift") {
		t.Errorf("error should mention code drift; got: %v", err)
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("error should mention --force; got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_ForceBypasses(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "v1"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	srv := fakeArchivesEndpoint(t, []apps.CliArchive{
		{CliUploadID: "v1", PushTime: "2026-04-27T10:00:00Z"},
		{CliUploadID: "v2", PushTime: "2026-04-27T11:00:00Z"},
	})
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, true, false); err != nil {
		t.Errorf("expected nil with --force despite newer archives; got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_RecordedIdNotInListRefusesWithoutForce(t *testing.T) {
	// Pre-fix the gate silently skipped when the recorded source version
	// wasn't in the archive list, which made it trivially bypassable
	// (hand-edit `.source-version` to garbage and the gate goes silent).
	// The fix refuses without --force; --force is the explicit consent
	// path to deploy local source as a fresh archive.
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	// Sidecar references a cliUploadID the server no longer reports.
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "purged-id"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	srv := fakeArchivesEndpoint(t, []apps.CliArchive{
		{CliUploadID: "v2", PushTime: "2026-04-27T11:00:00Z"},
	})
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, false, false); err == nil {
		t.Errorf("expected refusal when recorded id isn't in archive list (without --force)")
	} else if !strings.Contains(err.Error(), "--force") {
		t.Errorf("refusal should mention --force, got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_RecordedIdNotInListProceedsWithForce(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "purged-id"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	srv := fakeArchivesEndpoint(t, []apps.CliArchive{
		{CliUploadID: "v2", PushTime: "2026-04-27T11:00:00Z"},
	})
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, true, false); err != nil {
		t.Errorf("expected --force to bypass the recorded-id-missing gate; got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_FetchFailureRefusesWithoutForce(t *testing.T) {
	// Code drift is the deploy payload: the deploy itself does not recheck
	// for upstream archives, so a fail-open here would silently let through
	// the very thing this gate exists to prevent. Refuse without --force.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()
	t.Setenv("RUNOS_API_URL", srv.URL)

	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "v1"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, false, false)
	if err == nil {
		t.Fatal("expected error when archive listing fails without --force")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("error should mention --force, got: %v", err)
	}
}

func TestPreDeployCodeDriftCheck_FetchFailureProceedsWithForce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()
	t.Setenv("RUNOS_API_URL", srv.URL)

	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	if err := apps.WriteSourceVersion(dir, "k1", "ab12c", "v1"); err != nil {
		t.Fatalf("seed sidecar: %v", err)
	}

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployCodeDriftCheck(testConfigPhase(cfg, "tok", "k1"), "k1", yamlPath, true, false); err != nil {
		t.Errorf("expected nil with --force on fetch failure, got: %v", err)
	}
}

// Regression test for I2-4e' / I2-4e”' (TEST_LOG.md): the
// destructive-removal WARNING block must print whenever a custom-
// domain removal is detected, regardless of --force / --yes / non-tty.
// Round-6 also pins the source endpoint as /:aid/domains rather than
// /:aid/:cid/apps/:id/network-access (round-5 regression). Since story
// 490 that endpoint is the 404 fallback; the fake is an older server.
func TestPreDeployDomainRemovalGate_ForceStillSurfacesWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if olderServerDeployState(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode([]deploy.Domain{
			{
				ID:               "d1",
				Fqdn:             "going.example.com",
				TargetIngressURL: "http://app-abc12.app-abc12.svc.cluster.local:3000",
			},
		})
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "tok", "mycluster2", "aid")
	c := &deploy.DeployConfig{ID: "abc12"}

	stderr := captureStderr(t, func() {
		// Force=true, skipPrompt=true: we must still see the warning,
		// not get a silent skip.
		if err := preDeployDomainRemovalGate(testStatePhase(svc, srv.URL), c, false, true, true); err != nil {
			t.Fatalf("expected nil with --force, got: %v", err)
		}
	})

	for _, want := range []string{
		"WARNING: this deploy will REMOVE",
		"going.example.com",
		"--force passed; proceeding without prompt.",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q, got:\n%s", want, stderr)
		}
	}
}

// I2-4e' partner: when no removal is detected, the gate stays silent
// regardless of flags.
func TestPreDeployDomainRemovalGate_NoRemovalNoOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if olderServerDeployState(w, r) {
			return
		}
		// Server has the same domain the local yaml declares.
		_ = json.NewEncoder(w).Encode([]deploy.Domain{
			{
				ID:               "d1",
				Fqdn:             "kept.example.com",
				TargetIngressURL: "http://app-abc12.app-abc12.svc.cluster.local:3000",
			},
		})
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "tok", "mycluster2", "aid")
	c := &deploy.DeployConfig{
		ID:     "abc12",
		Domain: deploy.StringOrSlice{"kept.example.com"},
	}

	stderr := captureStderr(t, func() {
		if err := preDeployDomainRemovalGate(testStatePhase(svc, srv.URL), c, false, true, false); err != nil {
			t.Fatalf("got: %v", err)
		}
	})
	if strings.Contains(stderr, "WARNING") {
		t.Errorf("no removal but WARNING surfaced:\n%s", stderr)
	}
}

// FCR 3972: the server compares names without case and without the last
// dot, so another spelling in runos.yaml removes nothing.
func TestPreDeployDomainRemovalGate_OtherSpellingIsNoRemoval(t *testing.T) {
	w := newStateWorld(t)
	srv := w.serve()
	c := &deploy.DeployConfig{ID: worldAppID, Domain: deploy.StringOrSlice{" Old.Example.com. "}}
	stderr := captureStderr(t, func() {
		if err := preDeployDomainRemovalGate(testStatePhase(deploy.NewService(srv.URL, "tok", "k1", "acc1"), srv.URL), c, false, false, true); err != nil {
			t.Fatalf("got: %v", err)
		}
	})
	if strings.Contains(stderr, "REMOVE") || strings.Contains(stderr, "gate skipped") {
		t.Errorf("another spelling of the same name is no removal, got:\n%s", stderr)
	}
	if c.Domain[0] != " Old.Example.com. " {
		t.Errorf("the comparison changed the config: %q", c.Domain[0])
	}
}
