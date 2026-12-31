//go:build windows

package sensors

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const feedSize = 64 << 10
const feedName = `Global\PhosphorTR.SensorReadings.v1`
const feedACL = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x00020004;;;AU)"

var openFeed = windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenFileMappingW")

type sensorSnapshot struct {
	Time           int64              `json:"time"`
	Sensors        []Reading          `json:"sensors"`
	FPS            map[string]float64 `json:"fps,omitempty"`
	HardwareStatus string             `json:"hardwareStatus"`
	FPSStatus      string             `json:"fpsStatus"`
}

// ServeSensorFeed has no command channel. Only the service can write the
// snapshot; logged-in users can map it read-only. The first word is a
// sequence counter so readers never decode a partially written snapshot.
func ServeSensorFeed(ctx context.Context, lhm *LHM, fps *PresentMon) error {
	sd, err := windows.SecurityDescriptorFromString(feedACL)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name := windows.StringToUTF16Ptr(feedName)
	mapping, err := windows.CreateFileMapping(windows.InvalidHandle, &sa, windows.PAGE_READWRITE, 0, feedSize, name)
	if mapping != 0 && mapping != windows.InvalidHandle {
		defer windows.CloseHandle(mapping)
	}
	if err != nil {
		return err
	}
	addr, err := windows.MapViewOfFile(mapping, windows.FILE_MAP_WRITE, 0, 0, feedSize)
	if err != nil {
		return err
	}
	defer windows.UnmapViewOfFile(addr)
	data := mappingBytes(addr)
	// Start the two independent clocks together so slow hardware polling
	// cannot delay gameplay FPS.
	var readings atomic.Pointer[[]Reading]
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			rows := lhm.Poll()
			readings.Store(&rows)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() { <-done }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		s := sensorSnapshot{Time: time.Now().UnixMilli(), FPS: fps.publishFPS(), HardwareStatus: lhm.Status(), FPSStatus: fps.Status()}
		if rows := readings.Load(); rows != nil {
			s.Sensors = *rows
		}
		encoded, err := json.Marshal(s)
		if err != nil || len(encoded) > feedSize-8 {
			// The friendly keys include all values that the default themes use.
			s.Sensors = nil
			if rows := readings.Load(); rows != nil {
				for _, row := range *rows {
					if len(row.Key) < 4 || row.Key[:4] != "lhm:" {
						s.Sensors = append(s.Sensors, row)
					}
				}
			}
			encoded, err = json.Marshal(s)
		}
		if err == nil && len(encoded) <= feedSize-8 {
			seq := (*uint32)(unsafe.Pointer(&data[0]))
			atomic.AddUint32(seq, 1)
			binary.LittleEndian.PutUint32(data[4:8], uint32(len(encoded)))
			copy(data[8:], encoded)
			atomic.AddUint32(seq, 1)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// Windows owns the mapping at this address until UnmapViewOfFile.
func mappingBytes(addr uintptr) []byte {
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&addr)), feedSize)
}

type ServiceFeed struct {
	mu            sync.Mutex
	hardware, fps string
}

func NewServiceFeed() *ServiceFeed               { return &ServiceFeed{} }
func (*ServiceFeed) Name() string                { return "Sensor service" }
func (*ServiceFeed) Start(context.Context) error { return nil }
func (s *ServiceFeed) Status() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hardware
}
func (s *ServiceFeed) FPSStatus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fps
}

func (s *ServiceFeed) Poll() []Reading {
	snapshot, err := readSensorFeed()
	s.mu.Lock()
	if err != nil {
		s.hardware, s.fps = err.Error(), "Waiting for the sensor service"
	} else {
		s.hardware, s.fps = snapshot.HardwareStatus, snapshot.FPSStatus
	}
	s.mu.Unlock()
	if err != nil {
		return nil
	}
	if value := snapshot.FPS[foregroundGraphicsPID()]; value > 0 {
		snapshot.Sensors = append(snapshot.Sensors, Reading{Key: "game.fps", Label: "Foreground application FPS", Group: "Other", Unit: "FPS", Value: value})
	}
	return snapshot.Sensors
}

func readSensorFeed() (sensorSnapshot, error) {
	var snapshot sensorSnapshot
	name := windows.StringToUTF16Ptr(feedName)
	h, _, err := openFeed.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return snapshot, errors.New("Sensor service is not running; use Settings → Set up sensors and FPS")
	}
	defer windows.CloseHandle(windows.Handle(h))
	addr, err := windows.MapViewOfFile(windows.Handle(h), windows.FILE_MAP_READ, 0, 0, feedSize)
	if err != nil {
		return snapshot, err
	}
	defer windows.UnmapViewOfFile(addr)
	data := mappingBytes(addr)
	seq := (*uint32)(unsafe.Pointer(&data[0]))
	for range 3 {
		start := atomic.LoadUint32(seq)
		n := binary.LittleEndian.Uint32(data[4:8])
		if start&1 == 0 && n > 0 && n <= feedSize-8 {
			copyOfData := append([]byte(nil), data[8:8+n]...)
			if atomic.LoadUint32(seq) == start && json.Unmarshal(copyOfData, &snapshot) == nil && freshSensorFeed(snapshot.Time) {
				return snapshot, nil
			}
		}
		time.Sleep(time.Millisecond)
	}
	return snapshot, errors.New("Sensor service has not published fresh data")
}

func freshSensorFeed(ms int64) bool {
	age := time.Since(time.UnixMilli(ms))
	return age >= -time.Second && age < 4*time.Second
}
