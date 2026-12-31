//go:build windows

package sensors

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Expos-AI/phosphor/internal/logx"
	"github.com/Expos-AI/phosphor/internal/secdir"
)

const lhmReaderExe = "Phosphor-TR-HardwareReader.exe"

//go:embed hardware_reader.cs
var hardwareReaderSource []byte

// InstallHardwareReader uses the .NET Framework compiler supplied by Windows.
// Both the source and output stay in the administrator-owned install directory.
func InstallHardwareReader(ctx context.Context, dir string) error {
	win, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return err
	}
	source := filepath.Join(dir, "hardware_reader.cs")
	if err := os.WriteFile(source, hardwareReaderSource, 0o600); err != nil {
		return err
	}
	defer os.Remove(source)
	compiler := filepath.Join(win, "Microsoft.NET", "Framework64", "v4.0.30319", "csc.exe")
	cmd := exec.CommandContext(ctx, compiler, "/nologo", "/target:exe", "/platform:x64", "/optimize+", "/r:System.Web.Extensions.dll", "/out:"+filepath.Join(dir, lhmReaderExe), source)
	cmd.Dir, cmd.Env = dir, secdir.CleanEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building the hardware reader: %w: %s", err, output)
	}
	return nil
}

// LHM provides temperatures, clocks, power and fan speeds.
type LHM struct {
	dllHint func() string
	// Controllers reports whether LHM may open fan/pump controllers (NZXT,
	// Corsair, Aquacomputer...). nil means yes. Read when the sidecar starts.
	Controllers func() bool

	mu     sync.Mutex
	status string
	dll    string
	last   []Reading
	lastAt time.Time     // when last was read
	took   time.Duration // how long the sidecar needed for it
	fresh  chan struct{} // closed and replaced whenever last is updated
	wake   chan struct{} // closed and replaced by Restart and SetPaused
	exited chan struct{} // closed once the running sidecar is gone; nil when none runs
	ready  bool          // the sidecar is up and takes requests
	paused bool
	reqs   chan struct{}
}

const (
	// staleAfter is how long the last readings are shown without a new
	// answer. After that a stopped or paused sidecar shows nothing rather
	// than a frozen temperature that looks live.
	staleAfter = 15 * time.Second
	// pollWait is how long Poll holds the hub up for a fresh answer.
	pollWait = 1500 * time.Millisecond
	// badLines is how many unreadable answers in a row restart the sidecar.
	badLines = 3
)

// SetPaused stops the sidecar (releasing its DLLs so they can be replaced)
// or lets it start again. Pausing returns once the sidecar process is gone,
// so the caller can replace the library straight away.
func (l *LHM) SetPaused(p bool) {
	l.mu.Lock()
	l.paused = p
	l.wakeLocked()
	exited := l.exited
	l.mu.Unlock()
	if !p || exited == nil {
		return
	}
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		logx.Warn("sensors: the sensor helper was still running 10 s after it was paused; its files may still be in use")
	}
}

func NewLHM(dllHint func() string) *LHM {
	return &LHM{dllHint: dllHint, status: "not started", reqs: make(chan struct{}, 1),
		fresh: make(chan struct{}), wake: make(chan struct{})}
}

// Restart stops the sidecar and starts a fresh one right away (after the
// library was replaced or the driver was installed).
func (l *LHM) Restart() {
	l.mu.Lock()
	l.wakeLocked()
	l.mu.Unlock()
}

// wakeLocked interrupts whatever the supervisor is waiting for. The channel
// is replaced each time, so a request made before a sidecar was started
// can't restart that one again.
func (l *LHM) wakeLocked() {
	close(l.wake)
	l.wake = make(chan struct{})
}

func (l *LHM) state() (wake chan struct{}, paused bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.wake, l.paused
}

var errKicked = errors.New("restart requested")

func (l *LHM) Name() string { return "LibreHardwareMonitor" }

func (l *LHM) Status() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.status == "ok" && !l.lastAt.IsZero() && time.Since(l.lastAt) > staleAfter {
		return "starting: waiting for the sensor helper to answer (the old readings are stale and hidden)"
	}
	return l.status
}

func (l *LHM) setStatus(s string) {
	l.mu.Lock()
	if l.status != s {
		logx.Info("sensors: LibreHardwareMonitor: %s", s)
	}
	l.status = s
	l.mu.Unlock()
}

// FindLHM looks for LibreHardwareMonitorLib.dll: the folder set in
// Settings, then the copy the one-click setup installed in the protected
// folder, then a LibreHardwareMonitor install in Program Files. Phosphor
// runs as administrator, so a copy anywhere a program can write without
// elevation (%APPDATA%, next to the exe) is never loaded. Copies older than
// 0.9.5 are skipped: those load the WinRing0 driver (CVE-2020-14979).
func FindLHM(hint string) string {
	p, _, _ := findLHM(hint)
	return p
}

// minLHM is the first LibreHardwareMonitorLib that uses PawnIO instead of
// WinRing0.
var minLHM = [3]uint16{0, 9, 5}

const lhmDLL = "LibreHardwareMonitorLib.dll"

// findLHM also returns, for the status line, the newest too-old copy it
// skipped and a copy it ignored because of where it sits.
func findLHM(hint string) (dll, tooOld, untrusted string) {
	var cands []string
	if hint != "" {
		if st, err := os.Stat(hint); (err == nil && st.IsDir()) || filepath.Ext(hint) == "" {
			hint = filepath.Join(hint, lhmDLL)
		}
		cands = append(cands, hint)
	}
	// Where the one-click setup puts it. Not created here: setup swaps the
	// whole folder in, and one made in between would be in its way.
	if dir, err := secdir.Dir(); err == nil {
		base := filepath.Join(dir, "lhm")
		cands = append(cands, filepath.Join(base, lhmDLL))
		if subs, err := os.ReadDir(base); err == nil {
			for _, d := range subs {
				if d.IsDir() {
					cands = append(cands, filepath.Join(base, d.Name(), lhmDLL))
				}
			}
		}
	}
	// The known-folder API, not %ProgramFiles%: the user can set that variable.
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		if v, err := windows.KnownFolderPath(id, 0); err == nil {
			cands = append(cands, filepath.Join(v, "LibreHardwareMonitor", lhmDLL))
		}
	}
	for _, c := range cands {
		st, err := os.Stat(c)
		if err != nil || st.IsDir() {
			continue
		}
		if !secdir.Trusted(c) {
			if untrusted == "" {
				untrusted = c
			}
			continue
		}
		if v, ok := fileVersion(c); ok && versionLess(v, minLHM) {
			logx.Debug("sensors: skipping %s (version %d.%d.%d uses WinRing0)", c, v[0], v[1], v[2])
			if tooOld == "" {
				tooOld = c
			}
			continue
		}
		dll = c
		break
	}
	// Installs made before the protected folder existed are left where they
	// are, unused.
	if dll == "" && untrusted == "" {
		if v := os.Getenv("APPDATA"); v != "" {
			if old := filepath.Join(v, "Phosphor", "lhm", lhmDLL); isFile(old) {
				untrusted = old
			}
		}
	}
	if untrusted != "" {
		if _, dup := untrustedWarned.LoadOrStore(strings.ToLower(untrusted), true); !dup {
			logx.Warn("sensors: not using %s. Phosphor runs as administrator and now loads the sensor library only from a protected folder, which other programs can't write to. Set sensors up again: Settings, \"Download & set up sensors\"", untrusted)
		}
	}
	return dll, tooOld, untrusted
}

// untrustedWarned keeps the warning above to once per copy: findLHM runs
// every few seconds while nothing is found.
var untrustedWarned sync.Map

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func versionLess(a, b [3]uint16) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// fileVersion reads a DLL's file version (major, minor, build).
func fileVersion(path string) ([3]uint16, bool) {
	var zero [3]uint16
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return zero, false
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return zero, false
	}
	var fi *windows.VS_FIXEDFILEINFO
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&fi), &n); err != nil || fi == nil ||
		uintptr(n) < unsafe.Sizeof(*fi) { // a short block would be read past its end
		return zero, false
	}
	return [3]uint16{uint16(fi.FileVersionMS >> 16), uint16(fi.FileVersionMS), uint16(fi.FileVersionLS >> 16)}, true
}

// LHMVersion reports the file version of the DLL at path ("" if unknown).
func LHMVersion(path string) string {
	if v, ok := fileVersion(path); ok {
		return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
	}
	return ""
}

// Start runs the supervisor. It is outside the app's crash wrapper, so a
// panic in it is logged and it is started again, waiting longer each time.
func (l *LHM) Start(ctx context.Context) error {
	go func() {
		delay := 5 * time.Second
		for !l.supervise(ctx) {
			if !sleep(ctx, delay) {
				return
			}
			if delay < 5*time.Minute {
				delay *= 2
			}
		}
	}()
	return nil
}

// psEnv is the environment for a PowerShell child: CleanEnv's (no profiler
// hooks, system PATH, and a protected temp folder, which matters because
// Add-Type compiles through it and loads the result), and modules only from
// PowerShell's own folder, so one planted in the user's Documents can't
// stand in for a cmdlet.
func psEnv(shell string, extra ...string) []string {
	env := append(secdir.CleanEnv(), "PSModulePath="+filepath.Join(filepath.Dir(shell), "Modules"))
	return append(env, extra...)
}

// supervise keeps a sidecar running until ctx ends. It reports false if it
// stopped because of a panic.
func (l *LHM) supervise(ctx context.Context) (finished bool) {
	defer func() {
		if r := recover(); r != nil {
			logx.Error("sensors: the LibreHardwareMonitor supervisor crashed: %v\n%s", r, debug.Stack())
			l.setStatus(fmt.Sprintf("stopped: internal error: %v (restarting)", r))
		}
	}()
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		wake, paused := l.state()
		if paused {
			l.setStatus("paused while the sensor library is updated")
			select {
			case <-ctx.Done():
			case <-wake:
			}
			continue
		}
		dll, tooOld, untrusted := findLHM(l.dllHint())
		if dll == "" {
			switch {
			case tooOld != "":
				l.setStatus("the LibreHardwareMonitor copy found (" + tooOld + ") is older than 0.9.5 and uses the insecure WinRing0 driver, so Phosphor won't load it. Click \"Download & set up sensors\" in Settings")
			case untrusted != "":
				l.setStatus("sensors need to be set up again: the sensor library now lives in a protected folder, and the copy at " + untrusted + " is no longer used. Click \"Download & set up sensors\" in Settings")
			default:
				l.setStatus("LibreHardwareMonitorLib.dll not found, so temperatures, clocks and fan speeds are unavailable (see Settings)")
			}
			select {
			case <-ctx.Done():
			case <-wake:
			case <-time.After(5 * time.Second):
			}
			continue
		}
		l.mu.Lock()
		l.dll = dll
		l.mu.Unlock()
		started := time.Now()
		err := l.runOnce(ctx, wake, dll)
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, errKicked) {
			l.setStatus("restarting")
			backoff = 2 * time.Second
			continue
		}
		l.setStatus(fmt.Sprintf("stopped: %v (restarting)", err))
		if time.Since(started) > time.Minute {
			backoff = 2 * time.Second
		}
		select {
		case <-ctx.Done():
		case <-wake: // Restart or SetPaused: don't sit out the rest of the wait
			backoff = 2 * time.Second
			continue
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
	return true
}

// runOnce runs one sidecar until it fails, ctx ends, or wake is closed
// (errKicked).
func (l *LHM) runOnce(ctx context.Context, wake chan struct{}, dll string) error {
	// Register the run, unless a restart or pause arrived since the
	// supervisor last looked: SetPaused either sees this sidecar and waits
	// for it, or stops it here before it starts.
	exited := make(chan struct{})
	l.mu.Lock()
	if l.paused || l.wake != wake {
		l.mu.Unlock()
		return errKicked
	}
	l.exited = exited
	l.mu.Unlock()
	defer func() { // runs last, after the process is gone
		l.mu.Lock()
		l.ready, l.exited = false, nil
		l.mu.Unlock()
		close(exited)
	}()

	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dir := filepath.Dir(dll)
	reader := filepath.Join(dir, lhmReaderExe)
	if !isFile(reader) || !secdir.Trusted(reader) {
		return errors.New("the hardware reader is missing or untrusted; repair the sensor service")
	}
	controllers := "1"
	if l.Controllers != nil && !l.Controllers() {
		controllers = "0"
	}
	cmd := exec.CommandContext(cctx, reader, controllers)
	cmd.Dir, cmd.Env = dir, secdir.CleanEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	// Once the process is gone, don't wait on a pipe a descendant still holds.
	cmd.WaitDelay = 3 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return err
	}
	var stderr limitedBuf
	cmd.Stderr = &stderr
	l.setStatus("starting (" + dll + ")")
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return err
	}
	// Closing stdin lets the script close the library cleanly. If it is
	// stuck inside a hardware call, kill it after 3 seconds rather than
	// waiting forever (which would stop sensors until Phosphor restarts).
	defer func() {
		stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
			return
		case <-time.After(3 * time.Second):
		}
		cancel()
		select {
		case <-done:
		case <-time.After(cmd.WaitDelay + 2*time.Second):
			logx.Warn("sensors: the sensor helper did not exit after being killed")
		}
	}()

	lines := make(chan string, 1)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-cctx.Done(): // nobody is reading any more
				return
			}
		}
	}()
	select {
	case ln, ok := <-lines:
		if !ok || ln != "READY" {
			return fmt.Errorf("hardware reader failed to start: %s", strings.TrimSpace(stderr.String()))
		}
	case <-time.After(45 * time.Second):
		return fmt.Errorf("sidecar start timed out")
	case <-wake:
		return errKicked
	case <-ctx.Done():
		return ctx.Err()
	}
	l.mu.Lock()
	l.ready = true
	l.mu.Unlock()
	l.setStatus("ok")
	bad := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
			return errKicked
		case _, ok := <-lines: // nothing was asked
			if !ok {
				return fmt.Errorf("hardware reader exited: %s", strings.TrimSpace(stderr.String()))
			}
			continue
		case <-l.reqs:
		}
		asked := time.Now()
		if _, err := io.WriteString(stdin, "\n"); err != nil {
			return err
		}
		// The answer is stored here, not by Poll: on a slow PC it arrives
		// after Poll has given up waiting, and would otherwise be lost.
		select {
		case ln, ok := <-lines:
			if !ok {
				return fmt.Errorf("hardware reader exited: %s", strings.TrimSpace(stderr.String()))
			}
			rows, err := parseRows(ln)
			if err != nil {
				// One odd line isn't worth a restart (which takes seconds).
				if bad++; bad >= badLines {
					return fmt.Errorf("bad sidecar output: %v", err)
				}
				logx.Debug("sensors: skipping an unreadable line from the sensor helper: %v", err)
				continue
			}
			bad = 0
			l.store(mapLHM(rows), time.Since(asked))
		case <-time.After(10 * time.Second):
			return fmt.Errorf("sidecar stopped answering")
		case <-wake:
			return errKicked
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (l *LHM) store(r []Reading, took time.Duration) {
	l.mu.Lock()
	l.last, l.lastAt, l.took = r, time.Now(), took
	close(l.fresh)
	l.fresh = make(chan struct{})
	l.mu.Unlock()
}

// Poll asks the sidecar for fresh values without ever blocking the hub for
// long; if it's busy or down, the previous values are reused briefly.
func (l *LHM) Poll() []Reading {
	l.mu.Lock()
	ready, fresh, slow := l.ready, l.fresh, l.took > pollWait/2
	l.mu.Unlock()
	if !ready {
		return l.cached()
	}
	select {
	case l.reqs <- struct{}{}:
	default: // one is already waiting
	}
	// A sidecar that takes long to answer isn't waited for: every tick would
	// stall. Its answers still land in l.last, one tick late.
	if !slow {
		select {
		case <-fresh:
		case <-time.After(pollWait):
		}
	}
	return l.cached()
}

func (l *LHM) cached() []Reading {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last != nil && time.Since(l.lastAt) > staleAfter {
		l.last = nil
	}
	return l.last
}

type limitedBuf struct {
	mu sync.Mutex
	b  []byte
}

func (w *limitedBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.b = append(w.b, p...)
	if len(w.b) > 4096 {
		w.b = w.b[len(w.b)-4096:]
	}
	return len(p), nil
}

func (w *limitedBuf) String() string { w.mu.Lock(); defer w.mu.Unlock(); return string(w.b) }

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
