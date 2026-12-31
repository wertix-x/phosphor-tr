//go:build windows

package sensors

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Expos-AI/phosphor/internal/logx"
	"github.com/Expos-AI/phosphor/internal/secdir"
)

const PresentMonExe = "PresentMon-2.6.1-x64.exe"

func PresentMonPath() (string, error) {
	dir, err := secdir.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "presentmon", PresentMonExe), nil
}

type PresentMon struct {
	mu        sync.Mutex
	status    string
	pid       string
	streams   map[string]frameIntervals
	processes map[string]map[string]frameIntervals
	last      time.Time
	fps       float64
	done      chan struct{}
	retry     chan struct{}
	machine   bool
}

func NewPresentMon() *PresentMon {
	return &PresentMon{status: "Starting…", streams: make(map[string]frameIntervals), done: make(chan struct{}), retry: make(chan struct{}, 1)}
}

func NewServicePresentMon() *PresentMon {
	p := NewPresentMon()
	p.machine = true
	p.processes = make(map[string]map[string]frameIntervals)
	return p
}

func (*PresentMon) Name() string { return "PresentMon" }

func (p *PresentMon) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status == "" {
		if p.fps > 0 {
			return "Measuring the foreground application's FPS"
		}
		return "Waiting for a foreground game"
	}
	return p.status
}

func (p *PresentMon) setStatus(status string) {
	p.mu.Lock()
	changed := p.status != status
	p.status = status
	if status != "" {
		p.fps = 0
		clear(p.streams)
		clear(p.processes)
	}
	p.mu.Unlock()
	if changed && status != "" {
		logx.Info("sensors: PresentMon: %s", status)
	}
}

func (p *PresentMon) Start(ctx context.Context) error {
	go func() {
		defer close(p.done)
		for ctx.Err() == nil {
			err := p.capture(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				p.setStatus(err.Error())
			}
			select {
			case <-ctx.Done():
				return
			case <-p.retry:
			case <-time.After(5 * time.Second):
			}
		}
	}()
	return nil
}

func (p *PresentMon) Retry() {
	select {
	case p.retry <- struct{}{}:
	default:
	}
}

func (p *PresentMon) Wait(timeout time.Duration) {
	select {
	case <-p.done:
	case <-time.After(timeout):
	}
}

func (p *PresentMon) Poll() []Reading {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return nil
	}
	pid := foregroundGraphicsPID()
	p.mu.Lock()
	defer p.mu.Unlock()
	if pid != p.pid {
		p.pid, p.fps, p.last = pid, 0, time.Time{}
		clear(p.streams)
	}
	if sample := mainSwapChainFPS(p.streams); sample > 0 {
		p.fps, p.last = sample, time.Now()
	}
	clear(p.streams)
	if p.fps == 0 || time.Since(p.last) > 2*time.Second {
		p.fps = 0
	}
	if p.fps == 0 {
		return nil
	}
	return []Reading{{Key: "game.fps", Label: "Foreground application FPS", Group: "Other", Unit: "FPS", Value: p.fps}}
}

func (p *PresentMon) publishFPS() map[string]float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	values := make(map[string]float64)
	for pid, chains := range p.processes {
		if fps := mainSwapChainFPS(chains); fps > 0 {
			values[pid] = fps
		}
	}
	clear(p.processes)
	return values
}

func presentMonCommand(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = secdir.CleanEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Stderr = io.Discard
	return cmd
}

func (p *PresentMon) capture(ctx context.Context) error {
	exe, err := PresentMonPath()
	if err != nil {
		return err
	}
	if !isFile(exe) {
		return errors.New("FPS is off: use Settings → Download & set up sensors")
	}
	if !secdir.Trusted(exe) {
		return errors.New("PresentMon must be installed in the protected Phosphor TR folder")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("FPS capture needs an administrator session")
	}
	var sessionID uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &sessionID); err != nil {
		return err
	}
	session := fmt.Sprintf("PhosphorTR-FPS-%d", sessionID)
	cmd := presentMonCommand(ctx, exe, "--session_name", session, "--stop_existing_session", "--output_stdout",
		"--exclude", "dwm.exe", "--exclude", "explorer.exe", "--exclude", "msedgewebview2.exe",
		"--no_console_stats", "--v1_metrics", "--no_track_gpu", "--no_track_input", "--no_track_display")
	var stderr limitedBuf
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	p.setStatus("")
	parseErr := p.readCSV(stdout)
	if parseErr != nil && !errors.Is(parseErr, io.EOF) {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil || parseErr != nil && !errors.Is(parseErr, io.EOF) {
		cleanup, done := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		_ = presentMonCommand(cleanup, exe, "--session_name", session, "--terminate_existing_session").Run()
		done()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if msg := stderr.String(); strings.Contains(strings.ToLower(msg), "access denied") {
		return errors.New("Windows denied FPS capture: run Phosphor TR as administrator")
	}
	if waitErr != nil {
		return fmt.Errorf("PresentMon stopped: %w", waitErr)
	}
	if parseErr != nil && !errors.Is(parseErr, io.EOF) {
		return parseErr
	}
	return errors.New("PresentMon capture ended")
}

func (p *PresentMon) readCSV(stdout io.Reader) error {
	r := csv.NewReader(stdout)
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return err
	}
	cols, err := presentColumns(header)
	if err != nil {
		return err
	}
	p.setStatus("")
	for {
		row, err := r.Read()
		if err != nil {
			return err
		}
		p.mu.Lock()
		if p.machine {
			pid := row[cols.pid]
			chains := p.processes[pid]
			if chains == nil && len(p.processes) < 128 {
				chains = make(map[string]frameIntervals)
				p.processes[pid] = chains
			}
			if chains != nil {
				addPresentInterval(chains, row[cols.chain], row[cols.interval])
			}
		} else if p.pid != "" && row[cols.pid] == p.pid {
			addPresentInterval(p.streams, row[cols.chain], row[cols.interval])
		}
		p.mu.Unlock()
	}
}

var getShellWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetShellWindow")

func foregroundGraphicsPID() string {
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return ""
	}
	var pid, shellPID uint32
	_, _ = windows.GetWindowThreadProcessId(hwnd, &pid)
	shell, _, _ := getShellWindow.Call()
	_, _ = windows.GetWindowThreadProcessId(windows.HWND(shell), &shellPID)
	if pid == 0 || pid == shellPID || pid == uint32(os.Getpid()) {
		return ""
	}
	return fmt.Sprint(pid)
}
