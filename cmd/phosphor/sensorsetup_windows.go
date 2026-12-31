//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/Expos-AI/phosphor/internal/lhmget"
	"github.com/Expos-AI/phosphor/internal/logx"
	"github.com/Expos-AI/phosphor/internal/secdir"
	"github.com/Expos-AI/phosphor/internal/sensors"
)

// sensorSetup downloads LibreHardwareMonitor and the PawnIO driver from their
// official GitHub releases when the user clicks the button. This is the only
// network access Phosphor ever makes, and only on request.
type sensorSetup struct {
	dir     string // <protected folder>\lhm: the sidecar loads these DLLs with admin rights
	elevate func() error
	feed    *sensors.ServiceFeed

	mu sync.Mutex
	st setupStatus
}

type setupStatus struct {
	Running    bool    `json:"running"`
	Step       string  `json:"step"`
	Progress   float64 `json:"progress"` // 0..1 for the current download, -1 unknown
	Error      string  `json:"error"`
	PawnIO     bool    `json:"pawnio"`
	PresentMon bool    `json:"presentMon"`
	Service    bool    `json:"service"`
	Hardware   string  `json:"hardware"`
	FPS        string  `json:"fps"`
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// httpClient refuses a redirect to a host off the allow-list before
// following it, rather than after the request was made.
var httpClient = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if !trustedHost(req.URL.String()) {
		return fmt.Errorf("refusing a redirect to %s", req.URL.Host)
	}
	return nil
}}

// pawnIOSigner is what the name on the PawnIO installer's signing
// certificate must contain (it is published by namazso).
const pawnIOSigner = "namazso"

// maxInstaller caps the PawnIO download (the installer is a few MB).
const maxInstaller = 64 << 20

// Setup as a whole gets this long, the PawnIO installer window this long.
const (
	setupTimeout     = 15 * time.Minute
	installerTimeout = 10 * time.Minute
)

func pawnIOInstalled() bool {
	if !serviceInstalled("PawnIO") {
		return false
	}
	// LibreHardwareMonitor also checks this key; a driver left in the
	// Driver Store without its installation metadata yields zero readings.
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\PawnIO`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer k.Close()
	version, _, err := k.GetStringValue("DisplayVersion")
	return err == nil && version != ""
}

func (s *sensorSetup) SensorSetupStatus() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.PawnIO = pawnIOInstalled()
	st.Service = serviceInstalled(sensorServiceName)
	if s.feed != nil {
		st.Hardware, st.FPS = s.feed.Status(), s.feed.FPSStatus()
		st.PresentMon = st.Service && (st.FPS == "Waiting for a foreground game" || st.FPS == "Measuring the foreground application's FPS")
	}
	return st
}

func (s *sensorSetup) set(f func(*setupStatus)) {
	s.mu.Lock()
	f(&s.st)
	s.mu.Unlock()
}

func (s *sensorSetup) StartSensorSetup() error {
	if s.elevate == nil {
		return errors.New("sensor setup is not available")
	}
	return s.elevate()
}

// run reports whether the sidecar still has to be restarted (a driver was
// installed after it last started).
func (s *sensorSetup) run(ctx context.Context) (restart bool, err error) {
	s.set(func(st *setupStatus) { st.Step = "Setting up game FPS with Intel PresentMon…" })
	fpsErr := s.installPresentMon(ctx)
	if fpsErr != nil {
		logx.Warn("sensor setup: PresentMon: %v", fpsErr)
	}
	// The library comes from NuGet: its package still carries the .NET
	// Framework build that Windows PowerShell loads (GitHub releases ship
	// only .NET 10 since v0.9.6).
	s.set(func(st *setupStatus) { st.Step = "Finding the latest LibreHardwareMonitor library…" })
	progress := func(step string) {
		s.set(func(st *setupStatus) { st.Step = step; st.Progress = -1 })
	}
	// Everything is downloaded first, into a folder nothing uses, so the
	// sensors only stop for the local copy below and not for a slow network.
	tmpRoot, err := secdir.Sub("tmp")
	if err != nil {
		return false, err
	}
	scratch := filepath.Join(tmpRoot, "lhm-download")
	defer os.RemoveAll(scratch)
	var gotMu sync.Mutex
	got := map[string][]byte{}
	fetch := func(u string) ([]byte, error) {
		gotMu.Lock()
		b, ok := got[u]
		gotMu.Unlock()
		if ok {
			return b, nil
		}
		b, err := s.fetch(ctx, u)
		if err == nil {
			gotMu.Lock()
			got[u] = b
			gotMu.Unlock()
		}
		return b, err
	}
	res, err := lhmget.Install(fetch, "LibreHardwareMonitorLib", "", scratch, progress)
	if err != nil {
		return false, fmt.Errorf("couldn't download LibreHardwareMonitor from NuGet: %w", err)
	}
	// Same version, now served from memory. The running sidecar holds the
	// old DLLs open, so it is stopped for this part only.
	s.set(func(st *setupStatus) { st.Step = "Installing the LibreHardwareMonitor library…"; st.Progress = -1 })
	res, err = lhmget.Install(fetch, "LibreHardwareMonitorLib", res.Version, s.dir, nil)
	if err != nil {
		return false, fmt.Errorf("couldn't install LibreHardwareMonitor: %w", err)
	}
	if err := sensors.InstallHardwareReader(ctx, res.Dir); err != nil {
		return false, err
	}
	logx.Info("sensor setup: LibreHardwareMonitorLib %s installed in %s (%s)", res.Version, res.Dir, strings.Join(res.Packages, ", "))

	if pawnIOInstalled() {
		return false, fpsErr
	}
	s.set(func(st *setupStatus) { st.Step = "Finding PawnIO for CPU power, temperatures, and fan speeds…" })
	prel, err := latestRelease(ctx, "namazso/PawnIO.Setup")
	if err != nil {
		return false, fmt.Errorf("LibreHardwareMonitor installed, but the PawnIO driver lookup failed: %w", err)
	}
	var exe string
	for _, a := range prel.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
			exe = a.URL
			break
		}
	}
	if exe == "" {
		return false, fmt.Errorf("LibreHardwareMonitor installed, but no PawnIO installer was found")
	}
	// The installer runs with admin rights, so it is kept where only
	// administrators can write, under a name nobody can guess beforehand,
	// and it only runs if Windows trusts its signature and the signature is
	// PawnIO's author's.
	f, err := os.CreateTemp(tmpRoot, "PawnIO_setup-*.exe")
	if err != nil {
		return false, err
	}
	ptmp := f.Name()
	defer os.Remove(ptmp)
	err = s.download(ctx, exe, f, "Downloading PawnIO "+prel.TagName)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, fmt.Errorf("LibreHardwareMonitor installed, but the PawnIO download failed: %w", err)
	}
	signer, err := verifySigned(ptmp, pawnIOSigner)
	if err != nil {
		return false, fmt.Errorf("LibreHardwareMonitor installed, but the downloaded PawnIO installer was not run: %v. Install PawnIO yourself from https://pawnio.eu, then run setup again", err)
	}
	logx.Info("sensor setup: PawnIO installer %s is signed by %q", prel.TagName, signer)
	s.set(func(st *setupStatus) {
		st.Step = "Installing PawnIO: follow the installer window that just opened"
		st.Progress = -1
	})
	ictx, cancel := context.WithTimeout(ctx, installerTimeout)
	defer cancel()
	cmd := exec.CommandContext(ictx, ptmp) // killed at the deadline
	cmd.Env = secdir.CleanEnv()
	err = cmd.Run()
	if ictx.Err() != nil {
		return pawnIOInstalled(), fmt.Errorf("the PawnIO installer was still open after %s and was closed; run setup again to finish (CPU temperatures need it)", installerTimeout)
	}
	if !pawnIOInstalled() {
		if err != nil {
			return false, fmt.Errorf("the PawnIO installer didn't finish (%v); CPU power and fan sensors need it", err)
		}
		return false, errors.New("PawnIO was not installed; CPU power and fan sensors need it")
	}
	return true, fpsErr
}

const presentMonChecksum = "809c339627136cb618b1c702a330045614d90bed42a9a4c74f0d817d8142845a"

func (s *sensorSetup) installPresentMon(ctx context.Context) error {
	path, err := sensors.PresentMonPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil && secdir.Trusted(path) {
		return nil
	}
	const release = "https://github.com/GameTechDev/PresentMon/releases/download/v2.6.1/"
	data, err := s.fetch(ctx, release+sensors.PresentMonExe)
	if err != nil {
		return fmt.Errorf("couldn't download PresentMon: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != presentMonChecksum {
		return errors.New("the downloaded PresentMon does not match the official release")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "PresentMon-*.exe")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !secdir.Trusted(f.Name()) {
		return errors.New("the PresentMon installation folder is not protected")
	}
	if _, err := verifySigned(f.Name(), "Intel Corporation"); err != nil {
		return fmt.Errorf("couldn't verify PresentMon's signature: %w", err)
	}
	return os.Rename(f.Name(), path)
}

// fetch GETs a URL from a trusted host into memory.
func (s *sensorSetup) fetch(ctx context.Context, u string) ([]byte, error) {
	if !trustedHost(u) {
		return nil, fmt.Errorf("refusing to download from %s", u)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Phosphor")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	if !trustedHost(resp.Request.URL.String()) {
		return nil, fmt.Errorf("redirected to an unexpected host")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPackage+1))
	if err == nil && len(b) > maxPackage {
		return nil, fmt.Errorf("%s is larger than %d MB", u, maxPackage>>20)
	}
	return b, err
}

// maxPackage caps one sensor library package; a cut-off package would only
// fail later with a confusing zip error.
const maxPackage = 128 << 20

func latestRelease(ctx context.Context, repo string) (*ghRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Phosphor")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("can't reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub answered %s for %s", resp.Status, repo)
	}
	var r ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return nil, err
	}
	return &r, nil
}

func trustedHost(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" {
		return false
	}
	h := strings.ToLower(p.Hostname())
	return h == "github.com" || strings.HasSuffix(h, ".github.com") || strings.HasSuffix(h, ".githubusercontent.com") ||
		h == "api.nuget.org" || strings.HasSuffix(h, ".nuget.org")
}

// download GETs a URL from a trusted host into f, reporting progress.
func (s *sensorSetup) download(ctx context.Context, link string, f *os.File, label string) error {
	if !trustedHost(link) {
		return fmt.Errorf("refusing to download from %s", link)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Phosphor")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	if !trustedHost(resp.Request.URL.String()) {
		return fmt.Errorf("download was redirected to an unexpected host")
	}
	total := resp.ContentLength
	if total > maxInstaller {
		return fmt.Errorf("the download is %d MB, more than an installer should be", total>>20)
	}
	var done int64
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			if done > maxInstaller {
				return fmt.Errorf("the download is more than %d MB, more than an installer should be", maxInstaller>>20)
			}
			s.set(func(st *setupStatus) {
				st.Step = label
				if total > 0 {
					st.Progress = float64(done) / float64(total)
				} else {
					st.Progress = -1
				}
			})
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return nil
}
