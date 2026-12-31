//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/Expos-AI/phosphor/internal/logx"
	"github.com/Expos-AI/phosphor/internal/secdir"
	"github.com/Expos-AI/phosphor/internal/sensors"
)

const sensorServiceName = "PhosphorTRSensors"

type sensorService struct{}

func (sensorService) Execute(_ []string, requests <-chan svc.ChangeRequest, states chan<- svc.Status) (bool, uint32) {
	states <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lhm := sensors.NewLHM(func() string { return "" })
	lhm.Controllers = func() bool { return false }
	fps := sensors.NewServicePresentMon()
	_ = lhm.Start(ctx)
	_ = fps.Start(ctx)
	done := make(chan error, 1)
	go func() { done <- sensors.ServeSensorFeed(ctx, lhm, fps) }()
	state := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	states <- state
	for {
		select {
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				states <- state
			case svc.Stop, svc.Shutdown:
				states <- svc.Status{State: svc.StopPending, WaitHint: 10000}
				cancel()
				<-done
				fps.Wait(2 * time.Second)
				lhm.SetPaused(true)
				return false, 0
			}
		case err := <-done:
			logx.Error("sensor service: %v", err)
			cancel()
			fps.Wait(2 * time.Second)
			lhm.SetPaused(true)
			return true, 1
		}
	}
}

func sensorServicePath() (string, error) {
	dir, err := secdir.Sub("sensor-service")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Phosphor-TR-Sensors.exe"), nil
}

func installSensorService(ctx context.Context, setup *sensorSetup) error {
	dst, err := sensorServicePath()
	if err != nil {
		return err
	}
	if self == nil {
		return errors.New("could not read the running Phosphor TR executable")
	}
	scm, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer scm.Disconnect()
	s, err := scm.OpenService(sensorServiceName)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	if s != nil {
		current, err := s.Config()
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			// The SCM can retain a stopped service after its registration was
			// removed. Only clear our exact entry, when its registry key is absent.
			key, keyErr := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+sensorServiceName, registry.QUERY_VALUE)
			if keyErr == nil {
				key.Close()
			}
			status, queryErr := s.Query()
			if !errors.Is(keyErr, windows.ERROR_FILE_NOT_FOUND) || queryErr != nil || status.State != svc.Stopped {
				_ = s.Close()
				return fmt.Errorf("checking the existing sensor service: %w", err)
			}
			deleteErr := s.Delete()
			_ = s.Close()
			if deleteErr != nil && !errors.Is(deleteErr, windows.ERROR_SERVICE_MARKED_FOR_DELETE) && !errors.Is(deleteErr, windows.ERROR_FILE_NOT_FOUND) {
				return fmt.Errorf("clearing the incomplete sensor service: %w", deleteErr)
			}
			s = nil
		} else {
			defer s.Close()
			if err != nil {
				return err
			}
			if current.BinaryPathName != windows.EscapeArg(dst)+" --sensor-service" || !strings.EqualFold(current.ServiceStartName, "LocalSystem") {
				return errors.New("a different Windows service already uses the PhosphorTRSensors name")
			}
			if err := stopSensorService(ctx, s); err != nil {
				return err
			}
		}
	}
	if !sameAsSelf(dst) {
		if err := copySensorServiceExe(dst); err != nil {
			if s != nil {
				_ = s.Start()
			}
			return err
		}
	}
	_, setupErr := setup.run(ctx)
	if setupErr != nil {
		if s != nil {
			_ = s.Start()
		}
		return setupErr
	}
	for _, name := range []string{"sensor-service", "lhm", "presentmon"} {
		root, err := secdir.Dir()
		if err != nil {
			return err
		}
		if err := secdir.SetServiceFileOwners(filepath.Join(root, name)); err != nil {
			return fmt.Errorf("securing sensor files: %w", err)
		}
	}
	if s == nil {
		s, err = scm.CreateService(sensorServiceName, dst, mgr.Config{
			DisplayName: "Phosphor TR Sensors", Description: "Publishes CPU power, motherboard fan speeds and graphics frame rates for Phosphor TR.",
			StartType: mgr.StartAutomatic, ServiceStartName: "LocalSystem", Dependencies: []string{"PawnIO"},
		}, "--sensor-service")
		if err != nil {
			if errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) || errors.Is(err, windows.ERROR_SERVICE_EXISTS) {
				return errors.New("Windows still lists the removed sensor service. Restart Windows, then run setup again")
			}
			return errors.Join(setupErr, err)
		}
		defer s.Close()
		// A failed helper is restarted by Windows without involving the desktop app.
		_ = s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 10 * time.Second}}, 86400)
		_ = s.SetRecoveryActionsOnNonCrashFailures(true)
	} else {
		config, err := s.Config()
		if err != nil {
			return err
		}
		if len(config.Dependencies) != 1 || !strings.EqualFold(config.Dependencies[0], "PawnIO") {
			config.Dependencies = []string{"PawnIO"}
			if err := s.UpdateConfig(config); err != nil {
				return err
			}
		}
	}
	startErr := s.Start()
	if errors.Is(startErr, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		startErr = nil
	}
	if startErr == nil {
		startErr = waitSensorService(ctx, s)
	}
	return errors.Join(setupErr, startErr)
}

func waitSensorService(ctx context.Context, s *mgr.Service) error {
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		status, err := s.Query()
		if err != nil {
			return err
		}
		if status.State == svc.Running {
			return nil
		}
		if status.State == svc.Stopped {
			return fmt.Errorf("the sensor service stopped at startup (Windows error %d, service error %d)", status.Win32ExitCode, status.ServiceSpecificExitCode)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("the sensor service did not reach running state")
		case <-tick.C:
		}
	}
}

func stopSensorService(ctx context.Context, s *mgr.Service) error {
	status, err := s.Query()
	if err != nil || status.State == svc.Stopped {
		return err
	}
	if status.State != svc.StopPending {
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return err
		}
	}
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("the sensor service did not stop")
		case <-tick.C:
			status, err := s.Query()
			if err != nil || status.State == svc.Stopped {
				return err
			}
		}
	}
}

func copySensorServiceExe(dst string) error {
	size, err := self.Stat()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), "service-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, io.NewSectionReader(self, 0, size.Size()))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !secdir.Trusted(f.Name()) {
		return fmt.Errorf("the sensor service's installation folder is not protected")
	}
	return os.Rename(f.Name(), dst)
}

func runSensorServiceSetup() {
	if !windows.GetCurrentProcessToken().IsElevated() {
		messageBox("Phosphor TR", "Windows requires administrator approval to install the sensor service.")
		return
	}
	// This separate process never opens the app or reads the administrator's themes.
	guard, err := windows.CreateMutex(nil, false, u16(`Global\PhosphorTR.SensorInstall`))
	if guard != 0 {
		defer windows.CloseHandle(guard)
	}
	if err != nil {
		messageBox("Phosphor TR", "Sensor setup is already running or could not start: "+err.Error())
		os.Exit(1)
	}
	dir, err := secdir.Dir()
	if err != nil {
		messageBox("Phosphor TR", err.Error())
		os.Exit(1)
	}
	if f, err := os.OpenFile(filepath.Join(dir, "sensor-setup.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		defer f.Close()
		os.Stderr = f
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	setup := &sensorSetup{dir: filepath.Join(dir, "lhm")}
	if err := installSensorService(ctx, setup); err != nil {
		logx.Error("sensor service setup: %v", err)
		messageBox("Phosphor TR", "Sensor setup: "+err.Error())
		os.Exit(1)
	}
	messageBox("Phosphor TR", "Sensor service installed. Phosphor TR will now read the sensors without asking for an administrator password at sign-in.")
}

func runSensorService() {
	if !secdir.IsSystem() {
		return
	}
	if dir, err := secdir.Dir(); err == nil {
		if f, err := os.OpenFile(filepath.Join(dir, "sensor-service.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
			defer f.Close()
			os.Stderr = f
		}
	}
	if err := svc.Run(sensorServiceName, sensorService{}); err != nil {
		logx.Error("sensor service: %v", err)
	}
}
