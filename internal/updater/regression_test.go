package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestStatusFailureUsesShortTTL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	u := New("HopStat/HopStat", "v1.0.0", true)
	u.SetReleaseAPIURL(srv.URL)
	st, err := u.Status(context.Background(), "")
	if err != nil || st == nil {
		t.Fatalf("Status = %v, %v", st, err)
	}
	entry := u.statusCache[""]
	if entry.err != nil || time.Until(entry.until) > statusErrorCacheTTL {
		t.Fatalf("fallback cached until %v (err %v)", entry.until, entry.err)
	}
}

func TestStatusCachePrunesAndReflectsLiveSwitch(t *testing.T) {
	u := New("HopStat/HopStat", "v1.0.0", true)
	u.storeStatusCacheTTL("old", &Status{}, nil, -time.Second)
	u.storeStatusCache("", &Status{SelfUpdateEnabled: true}, nil)
	if _, ok := u.statusCache["old"]; ok {
		t.Fatal("expired cache entry was kept")
	}
	u.SetEnabledSource(func() (bool, bool) { return false, true })
	st, err := u.Status(context.Background(), "")
	if err != nil || st.SelfUpdateEnabled || st.SelfUpdateReason != selfUpdateDisabledReason {
		t.Fatalf("Status = %+v, %v", st, err)
	}
}

func TestApplyRejectsConcurrentUpdate(t *testing.T) {
	origGOOS, origStat, origRead := runtimeGOOS, osStat, osReadFile
	t.Cleanup(func() { runtimeGOOS, osStat, osReadFile = origGOOS, origStat, origRead })
	runtimeGOOS = "linux"
	osStat = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	osReadFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	t.Setenv("LG_UPDATE_ENABLED", "")

	u := New("HopStat/HopStat", "v1.0.0", true)
	u.applyMu.Lock()
	defer u.applyMu.Unlock()
	if err := u.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("Apply err = %v", err)
	}
}

func TestDownloadDoesNotFollowSymlink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "new")
	}))
	defer srv.Close()
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "bin.new")
	if err := os.Symlink(victim, dest); err != nil {
		t.Fatal(err)
	}
	if err := New("r", "v1", true).download(context.Background(), srv.URL, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep" {
		t.Fatalf("victim overwritten: %q", got)
	}
}

func TestReleaseNoteFetchErrors(t *testing.T) {
	origRaw, origTags := fetchRawNoteHook, fetchGitTagsHook
	t.Cleanup(func() { fetchRawNoteHook, fetchGitTagsHook = origRaw, origTags })
	fetchRawNoteHook, fetchGitTagsHook = nil, nil

	u := New("bad\x7frepo", "v1.0.0", true)
	if _, err := u.fetchRawNote(context.Background(), "v1.0.0"); err == nil {
		t.Fatal("expected request error")
	}
	if _, err := u.fetchGitTags(context.Background()); err == nil {
		t.Fatal("expected request error")
	}

	u = New("HopStat/HopStat", "v1.0.0", true)
	u.apiClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(iotest.ErrReader(errors.New("broken")))}, nil
	})}
	if _, err := u.fetchRawNote(context.Background(), "v1.0.0"); err == nil {
		t.Fatal("expected read error")
	}
}

func TestParseSemverBuildMetadata(t *testing.T) {
	if got := parseSemver("v1.2.3+45"); got != [3]int{1, 2, 3} {
		t.Fatalf("parseSemver = %v", got)
	}
}

func TestStatusErrHook(t *testing.T) {
	boom := errors.New("boom")
	StatusErrHook = boom
	t.Cleanup(func() { StatusErrHook = nil })
	if _, err := New("r", "v1", true).Status(context.Background(), ""); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
