package sitecache

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnrichLogoPathStaysInUploadsDir(t *testing.T) {
	root := t.TempDir()
	uploads := filepath.Join(root, "uploads")
	if err := os.MkdirAll(filepath.Join(uploads, "logo.x"), 0o755); err != nil {
		t.Fatal(err)
	}
	settingsMu.RLock()
	old := logoUploadsDir
	settingsMu.RUnlock()
	t.Cleanup(func() { SetLogoUploadsDir(old) })
	SetLogoUploadsDir(uploads)

	settings := map[string]string{"logo_path": "/logo.x/../..?v=1"}
	enrichLogoPath(settings)
	if settings["logo_path"] != "/logo.x/../.." {
		t.Fatalf("logo_path = %q", settings["logo_path"])
	}
}
