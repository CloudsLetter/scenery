// Package vipsengine isolates every cgo/libvips detail behind a small
// interface so the business layer never touches the binding directly.
package vipsengine

import (
	"errors"
	"fmt"
)

// Decode limits (decompression-bomb defense; checked against image headers
// before any pixel decode).
const (
	MaxDimension = 16384      // per side
	MaxPixels    = 64_000_000 // total pixels (incl. all frames)
	MaxFrames    = 100        // animated frames
)

// Sentinel errors mapped onto API error codes by the HTTP layer.
var (
	ErrUnsupportedFormat = errors.New("unsupported image format")
	ErrDecodeLimit       = errors.New("image exceeds decode limits")
)

// FormatInfo is what the header probe learns about a file.
type FormatInfo struct {
	Format string // "jpeg" | "png" | "webp" | "avif" | "gif" | "heic"
	Width  int
	Height int
	Frames int // 1 for still images
}

// Options configure the sanitize + variant pipeline.
type Options struct {
	WebPQuality  int  // default 82
	MakeAVIF     bool // off by default (2 vCPU friendliness)
	KeepOriginal bool // keep a sanitized original-resolution copy
}

// VariantOut is one produced rendition.
type VariantOut struct {
	Data     []byte
	MimeType string
	Width    int
	Height   int
}

// ProcessResult carries every rendition plus sanitized metadata.
type ProcessResult struct {
	FormatInfo
	DominantColor string         // "#aabbcc" (best effort)
	Camera        map[string]any // sanitized shooting parameters only
	Primary       VariantOut     // webp (default distribution format)
	Thumb         VariantOut     // 400px webp
	Preview       VariantOut     // 1200px webp (only when source is larger)
	AVIF          VariantOut     // optional
	Original      VariantOut     // sanitized original (optional, per policy)
}

// Capabilities reports runtime libvips codec support detected at startup.
type Capabilities struct {
	AVIFDecode bool
	AVIFEncode bool
	HEIFDecode bool
	HEIFEncode bool
}

// AVIFAvailable is true only when this runtime can both decode incoming AVIF
// files and encode AVIF variants.
func (c Capabilities) AVIFAvailable() bool { return c.AVIFDecode && c.AVIFEncode }

// Engine is the image processing contract.
type Engine interface {
	// Startup initializes the cgo runtime exactly once.
	Startup() error
	// Shutdown releases libvips resources (no processing afterwards).
	Shutdown()
	// Capabilities reports codec support discovered at startup.
	Capabilities() Capabilities
	// Probe validates the format whitelist and decode limits from headers.
	Probe(data []byte) (FormatInfo, error)
	// ProbeFile is the streaming form of Probe (reads only headers/chunk
	// tables from disk, never the full payload into Go memory).
	ProbeFile(path string) (FormatInfo, error)
	// Process sanitizes (autorotate + strip private metadata) and renders
	// every configured variant.
	Process(data []byte, opts Options) (*ProcessResult, error)
	// ProcessFile is Process for an on-disk temp file: libvips streams from
	// the file directly instead of buffering the source in Go memory.
	ProcessFile(path string, opts Options) (*ProcessResult, error)
}

// pixelGuard enforces the decode limits for a header.
func pixelGuard(fi FormatInfo) error {
	if fi.Width <= 0 || fi.Height <= 0 {
		return ErrDecodeLimit
	}
	if fi.Width > MaxDimension || fi.Height > MaxDimension {
		return fmt.Errorf("%w: side exceeds %dpx", ErrDecodeLimit, MaxDimension)
	}
	if fi.Width*fi.Height > MaxPixels {
		return fmt.Errorf("%w: total pixels exceed %d", ErrDecodeLimit, MaxPixels)
	}
	if fi.Frames <= 0 {
		return fmt.Errorf("%w: unknown frame count", ErrDecodeLimit)
	}
	if fi.Frames > MaxFrames {
		return fmt.Errorf("%w: more than %d frames", ErrDecodeLimit, MaxFrames)
	}
	return nil
}
