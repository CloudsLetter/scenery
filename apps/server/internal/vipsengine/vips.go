package vipsengine

import (
	"fmt"
	"os"
	"runtime"

	"github.com/davidbyttow/govips/v2/vips"
)

// Vips is the libvips-backed Engine. One instance per process.
type Vips struct {
	sem chan struct{} // global encode concurrency guard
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
	return &Vips{sem: make(chan struct{}, workers)}
}

// Startup initializes libvips.
func (e *Vips) Startup() error {
	return vips.Startup(&vips.Config{
		ConcurrencyLevel: 2,         // min(CPU, 2) encode budget
		MaxCacheMem:      128 << 20, // 128 MiB operation cache
		MaxCacheFiles:    500,
		MaxCacheSize:     256,
	})
}

// Shutdown releases libvips resources.
func (e *Vips) Shutdown() { vips.Shutdown() }

// acquire guards the encode concurrency for the whole pipeline.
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

// load brings the buffer into vips (all frames for animations). The pure-Go
// Probe must have run first (format whitelist + decode limits); the vips-side
// format whitelist here is the second gate.
func (e *Vips) load(data []byte) (*vips.ImageRef, FormatInfo, error) {
	params := vips.NewImportParams()
	params.NumPages.Set(-1) // load every frame of animated inputs
	params.FailOnError.Set(true)

	img, err := vips.LoadImageFromBuffer(data, params)
	if err != nil {
		return nil, FormatInfo{}, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}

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
	return img, fi, nil
}

// Probe validates format whitelist and decode limits from the header in
// pure Go — no decoder ever runs before these checks pass.
func (e *Vips) Probe(data []byte) (FormatInfo, error) {
	format, ok := SniffFormat(data)
	if !ok {
		return FormatInfo{}, fmt.Errorf("%w: unrecognized content", ErrUnsupportedFormat)
	}
	w, h, frames, err := headerDims(data)
	if err != nil {
		return FormatInfo{}, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}
	if frames <= 0 {
		frames = 1
	}
	fi := FormatInfo{Format: format, Width: w, Height: h, Frames: frames}
	// Formats whose header we cannot parse (avif/heif) are refused: we never
	// hand unbounded input to a decoder without a limits check.
	if err := pixelGuard(fi); err != nil {
		return FormatInfo{}, err
	}
	return fi, nil
}
