package web

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v1.0.8", "v1.0.7", true},
		{"v1.1.0", "v1.0.10", true},
		{"v1.0.10", "v1.0.9", true},
		{"v1.0.7", "v1.0.7", false},
		{"v1.0.6", "v1.0.7", false},
		{"v2.0.0", "", true},
		{"nightly", "v1.0.0", false},
		{"v1.0.0-rc1", "v0.9.0", false},
	}
	for _, c := range cases {
		if got := newerVersion(c.latest, c.current); got != c.want {
			t.Errorf("newerVersion(%q,%q)=%v want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestExpectedChecksum(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	sums := []byte(sum + "  xm-linux-amd64.tar.gz\n" + strings.Repeat("cd", 32) + " *xm-windows-amd64.zip\n")
	if got, err := expectedChecksum(sums, "xm-linux-amd64.tar.gz"); err != nil || got != sum {
		t.Fatalf("got %q %v", got, err)
	}
	if got, err := expectedChecksum(sums, "xm-windows-amd64.zip"); err != nil || got != strings.Repeat("cd", 32) {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := expectedChecksum(sums, "xm-darwin-arm64.tar.gz"); err == nil {
		t.Fatal("missing entry accepted")
	}
}

type fakeRelease struct {
	server  *httptest.Server
	pkg     []byte
	sums    string
	tag     string
	updater *updater
	exe     string
}

func releaseArchive(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
	}{{"./README.md", []byte("readme")}, {"./" + name, content}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(f.body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func newFakeRelease(t *testing.T, a *App, tag string) *fakeRelease {
	t.Helper()
	f := &fakeRelease{tag: tag}
	f.pkg = releaseArchive(t, "xm", []byte("#!/bin/sh\necho "+tag+"\n"))
	sum := sha256.Sum256(f.pkg)
	f.sums = hex.EncodeToString(sum[:]) + "  xm-linux-amd64.tar.gz\n"
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/imvmi/xm/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		json.NewEncoder(w).Encode(map[string]any{"tag_name": f.tag, "html_url": base + "/release", "body": "notes", "assets": []map[string]any{
			{"name": "xm-linux-amd64.tar.gz", "browser_download_url": base + "/dl/pkg"},
			{"name": "SHA256SUMS", "browser_download_url": base + "/dl/sums"},
		}})
	})
	mux.HandleFunc("/dl/pkg", func(w http.ResponseWriter, r *http.Request) { w.Write(f.pkg) })
	mux.HandleFunc("/dl/sums", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, f.sums) })
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	dir := t.TempDir()
	f.exe = filepath.Join(dir, "xm")
	if err := os.WriteFile(f.exe, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	u := a.updater
	u.apiBase = f.server.URL
	u.goos, u.goarch = "linux", "amd64"
	u.executable = func() (string, error) { return f.exe, nil }
	u.verify = func(ctx context.Context, binary, version string) error {
		b, err := os.ReadFile(binary)
		if err != nil {
			return err
		}
		if !strings.Contains(string(b), version) {
			return fmt.Errorf("wrong binary")
		}
		return nil
	}
	f.updater = u
	oldPoll := updateIdlePoll
	updateIdlePoll = 50 * time.Millisecond
	t.Cleanup(func() { updateIdlePoll = oldPoll })
	return f
}

func waitPhase(t *testing.T, u *updater, phases ...string) UpdateStatus {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s := u.Status()
		for _, p := range phases {
			if s.Phase == p {
				return s
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("phase never reached %v; status %+v", phases, u.Status())
	return UpdateStatus{}
}

func withVersion(t *testing.T, v string) {
	old := Version
	Version = v
	t.Cleanup(func() { Version = old })
}

func TestUpdateWaitsForRunningJobThenReplacesBinary(t *testing.T) {
	withVersion(t, "v1.0.0")
	a := testApp(t)
	f := newFakeRelease(t, a, "v1.2.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.updater.baseCtx = ctx

	// Simulate a collection job in progress.
	a.scheduler.mu.Lock()
	a.scheduler.active = true
	a.scheduler.current = "alice"
	a.scheduler.mu.Unlock()

	if !f.updater.start(true) {
		t.Fatal("install did not start")
	}
	s := waitPhase(t, f.updater, "waiting", "error")
	if s.Phase != "waiting" || len(s.WaitingFor) != 1 || !strings.Contains(s.WaitingFor[0], "alice") {
		t.Fatalf("status %+v", s)
	}
	if !a.updateHold.Load() {
		t.Fatal("scheduler not held while waiting")
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "old binary" {
		t.Fatal("binary replaced while a job was running")
	}

	// The job finishes; the updater claims the collector and restarts.
	a.scheduler.mu.Lock()
	a.scheduler.active = false
	a.scheduler.current = ""
	a.scheduler.mu.Unlock()
	select {
	case <-f.updater.restart:
	case <-time.After(15 * time.Second):
		t.Fatalf("no restart; status %+v", f.updater.Status())
	}
	if b, _ := os.ReadFile(f.exe); !strings.Contains(string(b), "v1.2.0") {
		t.Fatalf("binary not replaced: %q", b)
	}
	if b, _ := os.ReadFile(f.exe + ".old"); string(b) != "old binary" {
		t.Fatalf("backup missing: %q", b)
	}
	a.scheduler.mu.Lock()
	active := a.scheduler.active
	a.scheduler.mu.Unlock()
	if !active {
		t.Fatal("collector must stay reserved until the process restarts")
	}
	restartMu.Lock()
	got := restartPath
	restartMu.Unlock()
	if got != f.exe {
		t.Fatalf("restart path %q", got)
	}
	if prev := state(a.store.DB, updatePreviousKey); prev != "v1.0.0" {
		t.Fatalf("previous version %q", prev)
	}
}

func TestUpdateRejectsChecksumMismatch(t *testing.T) {
	withVersion(t, "v1.0.0")
	a := testApp(t)
	f := newFakeRelease(t, a, "v1.2.0")
	f.sums = strings.Repeat("00", 32) + "  xm-linux-amd64.tar.gz\n"
	err := f.updater.install(context.Background(), true)
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "old binary" {
		t.Fatal("binary changed")
	}
	if _, err := os.Stat(f.exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("staged file left behind")
	}
	if a.updateHold.Load() {
		t.Fatal("hold not released")
	}
	if s := f.updater.Status(); s.Phase != "error" {
		t.Fatalf("status %+v", s)
	}
}

func TestUpdateSkipsWhenCurrent(t *testing.T) {
	withVersion(t, "v1.2.0")
	a := testApp(t)
	f := newFakeRelease(t, a, "v1.2.0")
	if err := f.updater.install(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if s := f.updater.Status(); s.Available || s.Phase != "idle" {
		t.Fatalf("status %+v", s)
	}
}

func TestUpdateCancelWhileWaiting(t *testing.T) {
	withVersion(t, "v1.0.0")
	a := testApp(t)
	f := newFakeRelease(t, a, "v1.2.0")
	f.updater.baseCtx = context.Background()
	a.scheduler.mu.Lock()
	a.scheduler.active = true
	a.scheduler.mu.Unlock()
	f.updater.start(true)
	waitPhase(t, f.updater, "waiting")
	if !f.updater.stop() {
		t.Fatal("cancel refused")
	}
	waitPhase(t, f.updater, "idle")
	if a.updateHold.Load() {
		t.Fatal("hold not released after cancel")
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "old binary" {
		t.Fatal("binary changed")
	}
	a.scheduler.mu.Lock()
	active := a.scheduler.active
	a.scheduler.mu.Unlock()
	if !active {
		t.Fatal("cancel must not release a job it never reserved")
	}
}

func TestAutoUpdateRequiresReleaseBuild(t *testing.T) {
	withVersion(t, "")
	a := testApp(t)
	if err := setState(a.store.DB, updateAutoKey, ""); err != nil {
		t.Fatal(err)
	}
	if s := a.updater.Status(); s.AutoAllowed || s.AutoUpdate {
		t.Fatalf("status %+v", s)
	}
}
