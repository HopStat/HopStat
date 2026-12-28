package geo

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/target"
)

type Updater struct {
	cfg            config.GeoIPConfig
	geoDB          *GeoIPDB
	asnPath        string
	cityPath       string
	onDownload     func(edition string, downloadedAt time.Time)
	lastDownload   func(edition string) time.Time
	updateInterval func() time.Duration
	credentials    func() (licenseKey, accountID string)
	// retry holds editions whose last download attempt failed; only the Run
	// goroutine touches it.
	retry map[string]editionRetry
}

type editionRetry struct {
	mmdb bool
	csv  bool
}

var (
	// updaterPollInterval bounds how long new credentials or a changed update
	// interval wait before the updater notices them.
	updaterPollInterval = 30 * time.Second
	// updaterRetryDelay is how soon a failed download is attempted again.
	updaterRetryDelay = 15 * time.Minute
)

func NewUpdater(cfg config.GeoIPConfig, geoDB *GeoIPDB) *Updater {
	u := &Updater{cfg: cfg, geoDB: geoDB}
	u.asnPath, u.cityPath = ResolvePaths(cfg)
	return u
}

func (u *Updater) SetOnDownload(fn func(edition string, downloadedAt time.Time)) {
	u.onDownload = fn
}

func (u *Updater) SetLastDownload(fn func(edition string) time.Time) {
	u.lastDownload = fn
}

func (u *Updater) SetUpdateInterval(fn func() time.Duration) {
	u.updateInterval = fn
}

func (u *Updater) SetCredentials(fn func() (licenseKey, accountID string)) {
	u.credentials = fn
}

func (u *Updater) resolveCredentials() (licenseKey, accountID string) {
	if u.credentials != nil {
		if key, account := u.credentials(); key != "" && account != "" {
			return key, account
		}
	}
	return "", ""
}

func (u *Updater) ASNPath() string  { return u.asnPath }
func (u *Updater) CityPath() string { return u.cityPath }

func (u *Updater) Run(ctx context.Context) {
	interval := u.resolveInterval()
	slog.Info("geoip updater starting", "asn_path", u.asnPath, "city_path", u.cityPath, "interval", interval)

	if err := updaterMkdirAll(filepath.Dir(u.asnPath), 0755); err != nil {
		slog.Error("geoip updater: create db dir", "error", err)
		return
	}

	key, account := u.resolveCredentials()
	u.updateAll(ctx)
	lastAttempt := time.Now()

	for {
		timer := time.NewTimer(min(updaterPollInterval, interval))
		select {
		case <-ctx.Done():
			timer.Stop()
			slog.Info("geoip updater stopped")
			return
		case <-timer.C:
		}

		newKey, newAccount := u.resolveCredentials()
		newInterval := u.resolveInterval()
		credentialsChanged := newKey != key || newAccount != account
		intervalChanged := newInterval != interval
		key, account, interval = newKey, newAccount, newInterval
		if key == "" {
			continue
		}
		if credentialsChanged || u.updateDue(interval, time.Since(lastAttempt), intervalChanged) {
			u.updateAll(ctx)
			lastAttempt = time.Now()
		}
	}
}

// updateDue reports whether an edition should be downloaded now. Failed attempts
// wait for the retry delay so a broken download does not hammer MaxMind.
func (u *Updater) updateDue(interval, sinceAttempt time.Duration, intervalChanged bool) bool {
	retryReady := sinceAttempt >= min(updaterRetryDelay, interval)
	for _, e := range []struct{ edition, target string }{
		{"GeoLite2-ASN", u.asnPath},
		{"GeoLite2-City", u.cityPath},
	} {
		if _, failed := u.retry[e.edition]; failed {
			if retryReady {
				return true
			}
			continue
		}
		should, _, next := u.needsDownload(e.edition, e.target)
		if !should {
			continue
		}
		// A schedule that came due after the last attempt runs at once.
		newlyDue := !next.IsZero() && time.Since(next) < sinceAttempt
		if newlyDue || retryReady || intervalChanged {
			return true
		}
	}
	return false
}

func (u *Updater) resolveInterval() time.Duration {
	if u.updateInterval != nil {
		if d := u.updateInterval(); d > 0 {
			return d
		}
	}
	return 72 * time.Hour
}

func (u *Updater) lastDownloadAt(edition, targetPath string) time.Time {
	if _, err := updaterOsStat(targetPath); err != nil {
		return time.Time{}
	}
	if u.lastDownload != nil {
		if t := u.lastDownload(edition); !t.IsZero() {
			return t
		}
	}
	if info, err := updaterOsStat(targetPath); err == nil {
		return info.ModTime().UTC()
	}
	return time.Time{}
}

func editionSidecarsMissing(edition, dbDir string) bool {
	switch edition {
	case "GeoLite2-ASN":
		for _, name := range []string{asnBlocksIPv4Name, asnBlocksIPv6Name} {
			if _, err := os.Stat(filepath.Join(dbDir, name)); err != nil {
				return true
			}
		}
	}
	return false
}

func (u *Updater) needsImmediateDownload(edition, targetPath string) bool {
	if _, err := updaterOsStat(targetPath); err != nil {
		return true
	}
	return editionSidecarsMissing(edition, filepath.Dir(targetPath))
}

func (u *Updater) needsDownload(edition, targetPath string) (bool, time.Time, time.Time) {
	if u.needsImmediateDownload(edition, targetPath) {
		return true, time.Time{}, time.Time{}
	}
	interval := u.resolveInterval()
	last := u.lastDownloadAt(edition, targetPath)
	if last.IsZero() {
		return true, time.Time{}, time.Time{}
	}
	next := last.Add(interval)
	if time.Now().UTC().Before(next) {
		return false, last, next
	}
	return true, last, next
}

func (u *Updater) updateAll(ctx context.Context) {
	// Checked per cycle rather than once at startup: credentials can be entered in the
	// admin panel while the process is running, and that must not need a restart.
	if key, account := u.resolveCredentials(); key == "" || account == "" {
		return
	}

	// Both editions are attempted every time, so these must not be folded into a single
	// short-circuiting expression.
	needsReload := u.tryDownloadEdition(ctx, "GeoLite2-ASN", u.asnPath)
	if u.tryDownloadEdition(ctx, "GeoLite2-City", u.cityPath) {
		needsReload = true
	}

	if needsReload {
		if err := u.geoDB.Reload(); err != nil {
			slog.Error("geoip updater: reload", "error", err)
		} else {
			slog.Info("geoip databases reloaded")
		}
	}
}

func (u *Updater) setRetry(edition string, r editionRetry) {
	if !r.mmdb && !r.csv {
		delete(u.retry, edition)
		return
	}
	if u.retry == nil {
		u.retry = make(map[string]editionRetry)
	}
	u.retry[edition] = r
}

func (u *Updater) tryDownloadEdition(ctx context.Context, edition, targetPath string) bool {
	should, last, next := u.needsDownload(edition, targetPath)
	pending := u.retry[edition]
	if !should && !pending.mmdb && !pending.csv {
		slog.Info("geoip download skipped", "edition", edition, "last_download", last.Format(time.RFC3339), "next_download", next.Format(time.RFC3339))
		return false
	}

	dbDir := filepath.Dir(targetPath)
	_, err := os.Stat(targetPath)
	mmdbMissing := err != nil
	csvMissing := editionSidecarsMissing(edition, dbDir)
	// Whether the MMDB is due does not depend on the CSV sidecars being present.
	scheduled := should && !mmdbMissing && !time.Now().UTC().Before(u.lastDownloadAt(edition, targetPath).Add(u.resolveInterval()))

	switch {
	case mmdbMissing || csvMissing:
		slog.Info("geoip download required", "edition", edition, "reason", "missing database files")
	case scheduled:
		slog.Info("geoip download required", "edition", edition, "reason", "update interval elapsed")
	default:
		slog.Info("geoip download required", "edition", edition, "reason", "retrying failed download")
	}

	var failed editionRetry
	updated := false
	if mmdbMissing || scheduled || pending.mmdb {
		if err := u.downloadMMDBEdition(ctx, edition, targetPath); err != nil {
			slog.Error("geoip updater: download mmdb", "edition", edition, "error", err)
			failed.mmdb = true
		} else {
			updated = true
		}
	}
	csvEdition, _ := csvEditionSidecars(edition)
	// A retry of a failed MMDB download does not refetch sidecars that already arrived.
	refreshCSV := pending.csv || (!pending.mmdb && (scheduled || mmdbMissing))
	if csvEdition != "" && (csvMissing || refreshCSV) {
		if err := u.downloadCSVSidecars(ctx, edition, dbDir); err != nil {
			slog.Error("geoip updater: download csv sidecars", "edition", edition, "error", err)
			failed.csv = true
		} else {
			// Only an MMDB download advances the schedule.
			updated = true
		}
	}
	u.setRetry(edition, failed)
	return updated
}

func (u *Updater) notifyDownload(edition string) {
	if u.onDownload != nil {
		u.onDownload(edition, time.Now().UTC())
	}
}

func csvEditionSidecars(edition string) (csvEdition string, files []string) {
	switch edition {
	case "GeoLite2-ASN":
		return "GeoLite2-ASN-CSV", []string{asnBlocksIPv4Name, asnBlocksIPv6Name}
	default:
		return "", nil
	}
}

func (u *Updater) downloadMMDBEdition(ctx context.Context, edition, targetPath string) error {
	licenseKey, accountID := u.resolveCredentials()
	dlURL := fmt.Sprintf("https://download.maxmind.com/app/geoip_download?edition_id=%s&license_key=%s&account_id=%s&suffix=tar.gz",
		url.QueryEscape(edition),
		url.QueryEscape(licenseKey),
		url.QueryEscape(accountID),
	)

	resp, err := u.fetchMaxMind(ctx, dlURL, edition)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	tmpPath := targetPath + ".tmp"
	if err := extractMMDBFile(resp.Body, tmpPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("extract %s: %w", edition, err)
	}

	if err := osRename(tmpPath, targetPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("rename to target: %w", err)
	}

	u.notifyDownload(edition)

	slog.Info("geoip updated", "edition", edition, "path", targetPath)
	return nil
}

func (u *Updater) downloadCSVSidecars(ctx context.Context, edition, dbDir string) error {
	csvEdition, wantedFiles := csvEditionSidecars(edition)
	if csvEdition == "" {
		return nil
	}

	licenseKey, accountID := u.resolveCredentials()
	dlURL := fmt.Sprintf("https://download.maxmind.com/app/geoip_download?edition_id=%s&license_key=%s&account_id=%s&suffix=zip",
		url.QueryEscape(csvEdition),
		url.QueryEscape(licenseKey),
		url.QueryEscape(accountID),
	)

	resp, err := u.fetchMaxMind(ctx, dlURL, csvEdition)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	wanted := make(map[string]struct{}, len(wantedFiles))
	for _, name := range wantedFiles {
		wanted[name] = struct{}{}
	}
	if err := extractCSVFiles(resp.Body, dbDir, wanted); err != nil {
		return fmt.Errorf("extract %s: %w", csvEdition, err)
	}

	slog.Info("geoip csv sidecars updated", "edition", edition, "csv_edition", csvEdition, "dir", dbDir)
	return nil
}

func (u *Updater) fetchMaxMind(ctx context.Context, dlURL, edition string) (*http.Response, error) {
	req, err := updaterNewRequestWithCtx(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", redactLicenseKey(err, dlURL))
	}

	dlClient := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: target.CheckRedirectToHosts(target.MaxMindDownloadHosts...)}
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download: %w", redactLicenseKey(err, dlURL))
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		msg := strings.TrimSpace(string(body))
		if key := licenseKeyFromURL(dlURL); key != "" {
			msg = redactKey(msg, key)
		}
		return nil, fmt.Errorf("download %s: HTTP %d: %s", edition, resp.StatusCode, msg)
	}
	return resp, nil
}

func licenseKeyFromURL(dlURL string) string {
	_, query, _ := strings.Cut(dlURL, "?")
	values, _ := url.ParseQuery(query)
	return values.Get("license_key")
}

func redactKey(s, key string) string {
	escaped := url.QueryEscape(key)
	s = strings.ReplaceAll(s, "license_key="+escaped, "license_key=REDACTED")
	// Very short values would mangle unrelated text; real MaxMind keys are long.
	if len(key) < 8 {
		return s
	}
	s = strings.ReplaceAll(s, escaped, "REDACTED")
	return strings.ReplaceAll(s, key, "REDACTED")
}

// redactLicenseKey strips the MaxMind license key from an error, which *url.Error
// would otherwise print as part of the request URL.
func redactLicenseKey(err error, dlURL string) error {
	key := licenseKeyFromURL(dlURL)
	if key == "" {
		return err
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return &url.Error{Op: urlErr.Op, URL: redactKey(urlErr.URL, key), Err: redactLicenseKey(urlErr.Err, dlURL)}
	}
	msg := err.Error()
	if clean := redactKey(msg, key); clean != msg {
		return errors.New(clean)
	}
	return err
}

// maxMMDBSize caps how much of a .mmdb entry is read out of an archive, so a hostile or
// corrupt download cannot fill the disk. It is a var rather than a const so tests can
// exercise the cap without allocating its full size.
var maxMMDBSize int64 = 200 << 20 // 200 MiB

func extractMMDBFile(r io.Reader, mmdbTmpPath string) error {
	gzr, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("gunzip: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}

		base := filepath.Base(hdr.Name)
		if !strings.HasSuffix(base, ".mmdb") {
			continue
		}
		// The cap below keeps a hostile or corrupt archive from filling the disk. An
		// entry that exceeds it has to be refused, not quietly cut short: io.Copy stops
		// at the cap with a nil error, so copying alone would install a truncated file as
		// a valid database.
		if hdr.Size > maxMMDBSize {
			return fmt.Errorf("mmdb entry %q is %d bytes, over the %d byte limit", base, hdr.Size, maxMMDBSize)
		}
		f, err := os.Create(mmdbTmpPath)
		if err != nil {
			return fmt.Errorf("create temp file: %w", err)
		}
		// No short-write check follows: archive/tar reports an entry whose body ends
		// before hdr.Size as io.ErrUnexpectedEOF, so the error branch above already
		// rejects it and io.Copy can only return n == hdr.Size with a nil error here.
		if _, err := io.Copy(f, io.LimitReader(tr, maxMMDBSize)); err != nil {
			f.Close()
			return fmt.Errorf("write mmdb: %w", err)
		}
		if err := closeArchiveTempFile(f); err != nil {
			return fmt.Errorf("close mmdb: %w", err)
		}
		return nil
	}
	return fmt.Errorf("no .mmdb file found in archive")
}

func extractCSVFiles(r io.Reader, dbDir string, wanted map[string]struct{}) error {
	body, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read csv archive: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return fmt.Errorf("open csv zip: %w", err)
	}

	found := make(map[string]struct{}, len(wanted))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		if _, ok := wanted[base]; !ok {
			continue
		}
		rc, err := zipFileOpen(f)
		if err != nil {
			return fmt.Errorf("open csv %s: %w", base, err)
		}
		if err := writeArchiveFile(rc, filepath.Join(dbDir, base)); err != nil {
			rc.Close()
			return err
		}
		rc.Close()
		found[base] = struct{}{}
	}
	for name := range wanted {
		if _, ok := found[name]; !ok {
			return fmt.Errorf("csv file %s not found in archive", name)
		}
	}
	return nil
}

var (
	osCreate                 = os.Create
	osRename                 = os.Rename
	updaterNewRequestWithCtx = http.NewRequestWithContext
	updaterMkdirAll          = os.MkdirAll
	updaterOsStat            = os.Stat
	zipFileOpen              = func(f *zip.File) (io.ReadCloser, error) { return f.Open() }
)

// maxCSVSize caps a CSV sidecar extracted from an archive.
var maxCSVSize int64 = 100 << 20 // 100 MiB

func writeArchiveFile(r io.Reader, targetPath string) error {
	tmp := targetPath + ".tmp"
	f, err := osCreate(tmp)
	if err != nil {
		return fmt.Errorf("create csv temp: %w", err)
	}
	n, err := io.Copy(f, io.LimitReader(r, maxCSVSize+1))
	if err == nil && n > maxCSVSize {
		err = fmt.Errorf("csv exceeds the %d byte limit", maxCSVSize)
	}
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("write csv: %w", err)
	}
	if err := closeArchiveTempFile(f); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := osRename(tmp, targetPath); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

var closeArchiveTempFile = func(f *os.File) error { return f.Close() }
