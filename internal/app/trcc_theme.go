package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/Expos-AI/phosphor/internal/lowpriv"
	"github.com/Expos-AI/phosphor/internal/render"
)

const maxTRCCLayout = 64 << 10

// Sensor positions in the TRCC layout are groups and one-based values.
var trccSensors = [][]string{
	{"cpu.temp", "cpu.usage", "cpu.clock", "cpu.power"},
	{"gpu.temp", "gpu.usage", "gpu.clock", "gpu.power"},
	{"mem.temp", "mem.usage", "mem.clock", "mem.availableMB"},
	{"disk.temp", "disk.activity", "disk.read", "disk.write"},
	{"net.up", "net.down", "net.totalUp", "net.totalDown"},
	{"fan.cpu", "gpu.fan", "fan.pump", "fan.case"},
	{"game.fps"},
}

type trccLayout struct {
	widgets                []render.Widget
	background, mask, cast bool
	rotation, source       int
	maskX, maskY           int
	crop                   render.Rect
	skipped                int
}

type trccReader struct {
	*bytes.Reader
	err error
}

func (r *trccReader) take(n int) []byte {
	if r.err != nil || n < 0 || n > r.Len() {
		r.err = io.ErrUnexpectedEOF
		return nil
	}
	data := make([]byte, n)
	_, r.err = io.ReadFull(r.Reader, data)
	return data
}

func (r *trccReader) octet() byte {
	b, err := r.ReadByte()
	if err != nil {
		r.err = err
	}
	return b
}

func (r *trccReader) number() int {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return int(int32(binary.LittleEndian.Uint32(b)))
}

func (r *trccReader) text() string {
	var n uint32
	for shift := uint(0); shift < 28; shift += 7 {
		b := r.octet()
		n |= uint32(b&0x7f) << shift
		if b&0x80 == 0 {
			return strings.ToValidUTF8(string(r.take(int(n))), "�")
		}
	}
	r.err = errors.New("invalid TRCC string length")
	return ""
}

func (r *trccReader) font() render.Widget {
	name := r.text()
	size := float64(math.Float32frombits(uint32(r.number())))
	style := r.take(7)
	if style == nil {
		return render.Widget{}
	}
	if !(size >= 8 && size <= 512) {
		size = 24
	}
	if name == "Microsoft YaHei" {
		// Use a compact Windows font for the Latin/numeric labels instead of
		// keeping the entire YaHei CJK collection in RAM for this layout.
		name = "Arial"
	}
	if style[0]&1 != 0 {
		if name == "" {
			name = "Go Bold"
		} else {
			name += " Bold"
		}
	}
	if style[1] == 3 { // System.Drawing.GraphicsUnit.Point
		size *= 96.0 / 72.0
	}
	return render.Widget{Font: name, Size: size, Align: "center", Color: fmt.Sprintf("#%02x%02x%02x", style[4], style[5], style[6])}
}

func decodeTRCCLayout(data []byte) (trccLayout, error) {
	l := trccLayout{background: true}
	r := &trccReader{Reader: bytes.NewReader(data)}
	if r.octet() != 0xDD {
		return l, errors.New("this importer expects the 0xDD version of TRCC config1.dc")
	}
	enabled := r.octet() != 0
	count := r.number()
	if count < 0 || count > 100 {
		return l, fmt.Errorf("invalid TRCC widget count: %d", count)
	}
	for range count {
		mode, variant := r.number(), r.number()
		x, y := r.number(), r.number()
		group, slot := r.number(), r.number()
		w := r.font()
		text := r.text()
		w.X, w.Y = float64(x), float64(y)
		w.Hidden = !enabled
		switch mode {
		case 0:
			if group < 0 || group >= len(trccSensors) || slot < 1 || slot > len(trccSensors[group]) {
				l.skipped++
				continue
			}
			w.Kind, w.Sensor, w.ShowUnit = "sensor", trccSensors[group][slot-1], variant == 1
			if w.Sensor == "game.fps" {
				w.ShowUnit = false
			}
		case 1:
			w.Kind, w.Format = "clock", "HH:mm"
			if variant == 1 {
				w.Format = "h:mm tt"
			}
		case 2:
			w.Kind, w.Format = "clock", "dddd"
		case 3:
			w.Kind, w.Format = "clock", "yyyy/MM/dd"
			if variant >= 2 && variant <= 4 {
				w.Format = []string{"dd/MM/yyyy", "MM/dd", "dd/MM"}[variant-2]
			}
			if strings.Contains(text, ".") {
				w.Format = strings.ReplaceAll(w.Format, "/", ".")
			}
		case 4:
			w.Kind, w.Text = "text", text
		default:
			l.skipped++
			continue
		}
		l.widgets = append(l.widgets, w)
	}
	if r.err != nil {
		return l, fmt.Errorf("TRCC widgets: %w", r.err)
	}
	// Older files may end after the widgets or omit part of the display settings.
	if r.Len() >= 10 {
		l.background, l.cast = r.octet() != 0, r.octet() != 0
		l.rotation = r.number()
		r.number() // editor mode
	}
	if r.Len() >= 30 {
		l.source = r.number()
		r.octet() // capture border
		l.crop = render.Rect{X: r.number(), Y: r.number(), W: r.number(), H: r.number()}
		l.mask = r.octet() != 0
		l.maskX, l.maskY = r.number(), r.number()
	}
	return l, nil
}

func readTRCCLayout(dir string) (trccLayout, error) {
	f, err := os.Open(filepath.Join(dir, "config1.dc"))
	if err != nil {
		return trccLayout{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxTRCCLayout+1))
	if err != nil {
		return trccLayout{}, err
	}
	if len(data) > maxTRCCLayout {
		return trccLayout{}, errors.New("TRCC layout is too large")
	}
	return decodeTRCCLayout(data)
}

func trccPNGSize(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(io.LimitReader(f, maxImportFile))
	return cfg.Width, cfg.Height, err
}

func copyTRCCMedia(src, dst string) error {
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxImportFile {
		return fmt.Errorf("not a supported media file: %s", src)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	written, err := io.Copy(out, io.LimitReader(input, maxImportFile+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && written > maxImportFile {
		return fmt.Errorf("media file grew past the limit: %s", src)
	}
	return err
}

// ImportTRCC copies a local theme into Phosphor. The source folder is read-only.
func (a *App) ImportTRCC(source string) (name string, skipped int, err error) {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	var theme *render.Theme
	var layout trccLayout
	err = lowpriv.AsUser(func() error {
		var err error
		layout, err = readTRCCLayout(source)
		if err != nil {
			return err
		}
		w, h, err := trccPNGSize(filepath.Join(source, "00.png"))
		if os.IsNotExist(err) {
			w, h, err = trccPNGSize(filepath.Join(source, "Theme.png"))
		}
		if err != nil {
			return fmt.Errorf("TRCC theme size: %w", err)
		}
		theme = &render.Theme{Width: w, Height: h, Widgets: layout.widgets}
		if layout.background {
			theme.Background = render.Background{Kind: "image", Media: "00.png", Fit: "stretch"}
		}
		if layout.cast || layout.source == 16 {
			theme.Background = render.Background{Kind: "screen", Screen: layout.crop}
		}
		for _, media := range []string{"Theme.mp4", "Theme.mov", "Theme.webm", "Theme.gif"} {
			if layout.source != 48 {
				break
			}
			if info, err := os.Stat(filepath.Join(source, media)); err == nil && info.Mode().IsRegular() {
				theme.Background = render.Background{Kind: "video", Media: media, Fit: "stretch"}
				if strings.HasSuffix(media, ".gif") {
					theme.Background.Kind = "gif"
				}
				break
			}
		}
		if layout.source == 48 && theme.Background.Kind != "video" && theme.Background.Kind != "gif" {
			return errors.New("TRCC video theme has no supported unpacked video or GIF")
		}
		if layout.mask {
			mw, mh, err := trccPNGSize(filepath.Join(source, "01.png"))
			if err != nil {
				return fmt.Errorf("TRCC mask: %w", err)
			}
			mask := render.Widget{Kind: "image", Name: "TRCC mask", Media: "01.png", X: float64(layout.maskX), Y: float64(layout.maskY), W: float64(mw), H: float64(mh)}
			theme.Widgets = append([]render.Widget{mask}, theme.Widgets...)
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	base := "TRCC - " + filepath.Base(filepath.Clean(source))
	base, err = cleanName(base)
	if err != nil {
		return "", 0, err
	}
	name = base
	for i := 2; ; i++ {
		if _, fresh := a.newThemeDir(name); fresh {
			break
		}
		if i > 100 {
			return "", 0, errors.New("no free name for the imported theme")
		}
		name = fmt.Sprintf("%s (%d)", base, i)
	}
	dir := filepath.Join(a.ThemesDir, name)
	created := false
	err = lowpriv.AsUser(func() error {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
		created = true
		if media := theme.Background.Media; media != "" {
			if err := copyTRCCMedia(filepath.Join(source, media), filepath.Join(dir, media)); err != nil {
				return err
			}
		}
		if layout.mask {
			return copyTRCCMedia(filepath.Join(source, "01.png"), filepath.Join(dir, "01.png"))
		}
		return nil
	})
	if err == nil {
		err = a.saveThemeLocked(name, theme)
	}
	if err != nil {
		if created {
			_ = lowpriv.AsUser(func() error { return os.RemoveAll(dir) })
		}
		return "", 0, err
	}
	_, err = a.UpdateConfig(func(c *Config) {
		c.ActiveTheme = name
		c.Orientation = layout.rotation
		c.Carousel = false
		if c.Brand == "" {
			c.Brand = "Thermalright"
			if theme.Width == 1280 && theme.Height == 480 {
				c.Screen = "tr-1280x480"
			}
		}
	})
	return name, layout.skipped, err
}
