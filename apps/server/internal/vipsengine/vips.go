package vipsengine

import (
	"fmt"
	"os"
	"runtime"

	"github.com/davidbyttow/govips/v2/vips"
)

// Vips is the libvips-backed Engine. One instance per process.
type Vips struct {
	sem  chan struct{} // global decode+encode concurrency guard
	caps Capabilities
}

// New prepares the engine (safe before Startup; env must be set here so the
// libvips init sees it).
func New() *Vips {
	// Harden loaders before any vips init: disable untrusted/dangerous
	// loaders regardless of what a request contains. Our own magic-byte
	// whitelist is the first gate; this is the second.
	_ = os.Setenv("VIPS_BLOCK_UNTRUSTED", "1")

	workers := runtime.NumCPU()
	if workers > 2 {
		workers = 2
	}
	if workers < 1 {
		workers = 1
	}
	return &Vips{sem: make(chan struct{}, workers)}
}

// Startup initializes libvips and probes codec capabilities.
func (e *Vips) Startup() error {
	if err := vips.Startup(&vips.Config{
		ConcurrencyLevel: 2,         // min(CPU, 2) encode budget
		MaxCacheMem:      128 << 20, // 128 MiB operation cache
		MaxCacheFiles:    500,
		MaxCacheSize:     256,
	}); err != nil {
		return err
	}
	e.caps = probeCapabilities()
	return nil
}

// probeCapabilities detects decode loaders and save encoders once at startup.
func probeCapabilities() Capabilities {
	caps := Capabilities{
		AVIFDecode: vips.IsTypeSupported(vips.ImageTypeAVIF),
		HEIFDecode: vips.IsTypeSupported(vips.ImageTypeHEIF),
	}
	img, err := vips.Black(8, 8)
	if err != nil {
		return caps
	}
	defer img.Close()
	if _, _, err := img.ExportAvif(&vips.AvifExportParams{Quality: 50, Effort: 1}); err == nil {
		caps.AVIFEncode = true
	}
	if _, _, err := img.ExportHeif(&vips.HeifExportParams{Quality: 50, Effort: 1}); err == nil {
		caps.HEIFEncode = true
	}
	return caps
}

// Shutdown releases libvips resources.
func (e *Vips) Shutdown() { vips.Shutdown() }

// Capabilities returns the codec probe result.
func (e *Vips) Capabilities() Capabilities { return e.caps }

// acquire guards decode+encode concurrency for the whole pipeline.
func (e *Vips) acquire() func() {
	e.sem <- struct{}{}
	return func() { <-e.sem }
}

// formatWhitelist maps govips types to our canonical format names.
var formatWhitelist = map[vips.ImageType]string{
	vips.ImageTypeJPEG: "jpeg",
	vips.ImageTypePNG:  "png",
	vips.ImageTypeWEBP: "webp",
	vips.ImageTypeAVIF: "avif",
	vips.ImageTypeGIF:  "gif",
	vips.ImageTypeHEIF: "heic",
}

var formatMime = map[string]string{
	"jpeg": "image/jpeg",
	"png":  "image/png",
	"webp": "image/webp",
	"avif": "image/avif",
	"gif":  "image/gif",
	"heic": "image/heic",
}

// MimeFor exposes the canonical mime of a whitelisted format.
func MimeFor(format string) string { return formatMime[format] }

func importParams(maxFrames int) *vips.ImportParams {
	params := vips.NewImportParams()
	if maxFrames <= 0 || maxFrames > MaxFrames {
		maxFrames = MaxFrames
	}
	// Load only the frame count validated by the pure-Go header probe.
	params.NumPages.Set(maxFrames)
	params.FailOnError.Set(true)
	return params
}

// load brings the buffer into vips. The pure-Go Probe must have run first
// (format whitelist + decode limits); the vips-side whitelist here is the
// second gate.
func (e *Vips) load(data []byte, maxFrames int) (*vips.ImageRef, FormatInfo, error) {
	img, err := vips.LoadImageFromBuffer(data, importParams(maxFrames))
	if err != nil {
		return nil, FormatInfo{}, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}
	return e.loadedInfo(img)
}

func (e *Vips) loadFile(path string, maxFrames int) (*vips.ImageRef, FormatInfo, error) {
	img, err := vips.LoadImageFromFileDirect(path, importParams(maxFrames))
	if err != nil {
		return nil, FormatInfo{}, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}
	return e.loadedInfo(img)
}

func (e *Vips) loadedInfo(img *vips.ImageRef) (*vips.ImageRef, FormatInfo, error) {
	name, ok := formatWhitelist[img.Format()]
	if !ok {
		img.Close()
		return nil, FormatInfo{}, fmt.Errorf("%w: %s", ErrUnsupportedFormat, img.Format().FileExt())
	}
	fi := FormatInfo{
		Format: name,
		Width:  img.Width(),
		Height: img.Height(),
		Frames: img.Pages(),
	}
	if fi.Frames <= 0 {
		fi.Frames = 1
	}
	if fi.Frames > MaxFrames {
		img.Close()
		return nil, FormatInfo{}, fmt.Errorf("%w: more than %d frames", ErrDecodeLimit, MaxFrames)
	}
	return img, fi, nil
}

func probeFromData(data []byte) (FormatInfo, error) {
	format, ok := SniffFormat(data)
	if !ok {
		return FormatInfo{}, fmt.Errorf("%w: unrecognized content", ErrUnsupportedFormat)
	}
	w, h, frames, err := headerDims(data)
	if err != nil {
		return FormatInfo{}, fmt.Errorf("%w: %v", ErrDecodeLimit, err)
	}
	fi := FormatInfo{Format: format, Width: w, Height: h, Frames: frames}
	if err := pixelGuard(fi); err != nil {
		return FormatInfo{}, err
	}
	return fi, nil
}

func probeFromFile(path string) (FormatInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return FormatInfo{}, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return FormatInfo{}, err
	}
	fr := &fileReaderAt{r: file, size: st.Size()}
	format, _, err := probeFileHeader(fr)
	if err != nil {
		return FormatInfo{}, fmt.Errorf("%w: unrecognized content", ErrUnsupportedFormat)
	}
	w, h, frames, err := headerDimsAt(file, st.Size())
	if err != nil {
		return FormatInfo{}, fmt.Errorf("%w: %v", ErrDecodeLimit, err)
	}
	fi := FormatInfo{Format: format, Width: w, Height: h, Frames: frames}
	if err := pixelGuard(fi); err != nil {
		return FormatInfo{}, err
	}
	return fi, nil
}

// Probe validates format whitelist and decode limits from the header in
// pure Go — no decoder ever runs before these checks pass.
func (e *Vips) Probe(data []byte) (FormatInfo, error) { return probeFromData(data) }

// ProbeFile is the streaming file form of Probe.
func (e *Vips) ProbeFile(path string) (FormatInfo, error) { return probeFromFile(path) }
