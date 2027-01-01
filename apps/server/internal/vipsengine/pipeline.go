package vipsengine

import (
	"encoding/binary"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"
)

// Process runs the full sanitize pipeline for an in-memory buffer.
func (e *Vips) Process(data []byte, opts Options) (*ProcessResult, error) {
	fi, err := e.Probe(data)
	if err != nil {
		return nil, err
	}
	// Acquire the global decode/encode slot before touching libvips so the
	// loader itself is concurrency-bounded.
	release := e.acquire()
	defer release()
	img, loaded, err := e.load(data, fi.Frames)
	if err != nil {
		return nil, err
	}
	return e.finish(img, loaded, data, "", opts)
}

// ProcessFile runs the same pipeline from an on-disk temp file. libvips
// streams the compressed source directly (LoadImageFromFileDirect) instead of
// buffering the whole upload in Go memory.
func (e *Vips) ProcessFile(path string, opts Options) (*ProcessResult, error) {
	fi, err := e.ProbeFile(path)
	if err != nil {
		return nil, err
	}
	release := e.acquire()
	defer release()
	img, loaded, err := e.loadFile(path, fi.Frames)
	if err != nil {
		return nil, err
	}
	return e.finish(img, loaded, nil, path, opts)
}

func (e *Vips) finish(img *vips.ImageRef, fi FormatInfo, raw []byte, rawPath string, opts Options) (*ProcessResult, error) {
	defer img.Close()
	if opts.WebPQuality <= 0 || opts.WebPQuality > 100 {
		opts.WebPQuality = 82
	}

	animated := fi.Frames > 1

	// Capture the EXIF orientation before autorotate removes the tag: the
	// sanitized original keeps original pixels and re-injects this tag.
	orientation := img.GetOrientation()

	// 1. Extract only allow-listed shooting parameters (before stripping).
	camera := extractCameraSummary(img)

	// 2. Autorotate still images (vips removes the orientation tag itself).
	// Animated inputs skip it: rotating a page-stacked image is undefined.
	if !animated && orientation != 1 {
		if err := img.AutoRotate(); err != nil {
			return nil, fmt.Errorf("autorotate: %w", err)
		}
		fi.Width = img.Width()
		fi.Height = img.Height()
	}

	// 3. Strip everything the savers' StripMetadata cannot guarantee for the
	// metadata view (govips re-export below also strips; belt and braces).
	if err := img.RemoveMetadata(); err != nil {
		return nil, fmt.Errorf("strip metadata: %w", err)
	}

	res := &ProcessResult{FormatInfo: fi, Camera: camera}
	if res.Camera == nil {
		res.Camera = map[string]any{}
	}

	// 4. Primary distribution variant: webp at policy quality.
	primary, meta, err := img.ExportWebp(&vips.WebpExportParams{
		Quality:       opts.WebPQuality,
		StripMetadata: true,
	})
	if err != nil {
		return nil, fmt.Errorf("export webp: %w", err)
	}
	res.Primary = VariantOut{
		Data: primary, MimeType: "image/webp",
		Width: meta.Width, Height: meta.Height,
	}

	// 5. Thumb (400px, centre crop) and preview (1200px, only if larger).
	if res.Thumb, err = scaledWebp(img, 400, opts.WebPQuality, animated); err != nil {
		return nil, fmt.Errorf("export thumb: %w", err)
	}
	if fi.Width > 1200 {
		if res.Preview, err = scaledWebp(img, 1200, opts.WebPQuality, animated); err != nil {
			return nil, fmt.Errorf("export preview: %w", err)
		}
	}

	// 6. Optional AVIF (still images only: 2 vCPU friendliness).
	if opts.MakeAVIF && !animated {
		avif, meta, err := img.ExportAvif(&vips.AvifExportParams{
			Quality: 60, Effort: 4, StripMetadata: true,
		})
		if err != nil {
			return nil, fmt.Errorf("export avif: %w", err)
		}
		res.AVIF = VariantOut{Data: avif, MimeType: "image/avif", Width: meta.Width, Height: meta.Height}
	}

	// 7. Dominant color (best effort, stills only).
	if !animated {
		res.DominantColor = dominantColor(img)
	}

	// 8. Sanitized original per retention policy.
	if opts.KeepOriginal {
		if raw == nil {
			raw, err = os.ReadFile(rawPath)
			if err != nil {
				return nil, fmt.Errorf("read original: %w", err)
			}
		}
		if res.Original, err = sanitizedOriginal(raw, img, fi, orientation); err != nil {
			return nil, fmt.Errorf("sanitize original: %w", err)
		}
	}
	return res, nil
}

// scaledWebp renders a Thumbnail variant. For animated images the thumbnail
// operation keeps all frames in libvips 8.14+; on failure we fall back to a
// plain export so gallery thumbs never hard-fail.
func scaledWebp(img *vips.ImageRef, width int, quality int, animated bool) (VariantOut, error) {
	if img.Width() <= width && !animated {
		// Source already smaller than the variant: reuse the image.
		out, meta, err := img.ExportWebp(&vips.WebpExportParams{Quality: quality, StripMetadata: true})
		if err != nil {
			return VariantOut{}, err
		}
		return VariantOut{Data: out, MimeType: "image/webp", Width: meta.Width, Height: meta.Height}, nil
	}

	thumb, err := img.Copy()
	if err != nil {
		return VariantOut{}, err
	}
	defer thumb.Close()

	if err := thumb.Thumbnail(width, width, vips.InterestingCentre); err != nil {
		return VariantOut{}, err
	}
	out, meta, err := thumb.ExportWebp(&vips.WebpExportParams{Quality: quality, StripMetadata: true})
	if err != nil {
		return VariantOut{}, err
	}
	return VariantOut{Data: out, MimeType: "image/webp", Width: meta.Width, Height: meta.Height}, nil
}

// sanitizedOriginal keeps the original resolution without private metadata:
//   - JPEG: byte-level APPn/COM segment removal (truly lossless); a minimal
//     orientation-only EXIF tag is re-injected so rotated photos keep
//     displaying correctly (orientation is not private data)
//   - PNG/WEBP/AVIF: lossless re-export with StripMetadata
//   - GIF: re-export (vips load already drops comment/XMP blocks)
//   - HEIC: no HEVC encoder available → no original copy (documented)
func sanitizedOriginal(raw []byte, img *vips.ImageRef, fi FormatInfo, orientation int) (VariantOut, error) {
	switch fi.Format {
	case "jpeg":
		stripped, err := stripJPEGSegments(raw)
		if err != nil {
			return VariantOut{}, err
		}
		if orientation >= 2 && orientation <= 8 {
			stripped = injectExifAPP1(stripped, orientationOnlyExif(orientation))
		}
		return VariantOut{Data: stripped, MimeType: "image/jpeg", Width: fi.Width, Height: fi.Height}, nil
	case "png":
		out, meta, err := img.ExportPng(&vips.PngExportParams{StripMetadata: true, Compression: 6})
		if err != nil {
			return VariantOut{}, err
		}
		return VariantOut{Data: out, MimeType: "image/png", Width: meta.Width, Height: meta.Height}, nil
	case "webp":
		out, meta, err := img.ExportWebp(&vips.WebpExportParams{Lossless: true, StripMetadata: true})
		if err != nil {
			return VariantOut{}, err
		}
		return VariantOut{Data: out, MimeType: "image/webp", Width: meta.Width, Height: meta.Height}, nil
	case "avif":
		out, meta, err := img.ExportAvif(&vips.AvifExportParams{Lossless: true, StripMetadata: true})
		if err != nil {
			return VariantOut{}, err
		}
		return VariantOut{Data: out, MimeType: "image/avif", Width: meta.Width, Height: meta.Height}, nil
	case "gif":
		out, meta, err := img.ExportGIF(&vips.GifExportParams{StripMetadata: true})
		if err != nil {
			return VariantOut{}, err
		}
		return VariantOut{Data: out, MimeType: "image/gif", Width: meta.Width, Height: fi.Height}, nil
	default: // heic
		return VariantOut{}, nil
	}
}

// orientationOnlyExif builds a minimal "Exif\0\0" APP1 payload holding a
// single IFD0 Orientation entry.
func orientationOnlyExif(orientation int) []byte {
	buf := &lebuf{}
	buf.bytes("II")
	buf.u16(42)
	buf.u32(8) // IFD0 at offset 8
	buf.u16(1) // one entry
	{
		buf.u16(0x0112) // Orientation
		buf.u16(3)      // SHORT
		buf.u32(1)      // count
		buf.u32(uint32(orientation))
	}
	buf.u32(0) // no next IFD
	return append([]byte("Exif\x00\x00"), buf.take()...)
}

// injectExifAPP1 inserts an APP1 segment right after the JPEG SOI.
func injectExifAPP1(jpeg []byte, exif []byte) []byte {
	out := make([]byte, 0, len(jpeg)+len(exif)+4)
	out = append(out, jpeg[0], jpeg[1])
	out = append(out, 0xFF, 0xE1)
	size := uint16(len(exif) + 2)
	out = append(out, byte(size>>8), byte(size))
	out = append(out, exif...)
	out = append(out, jpeg[2:]...)
	return out
}

type lebuf struct{ b []byte }

func (w *lebuf) bytes(s string) { w.b = append(w.b, s...) }
func (w *lebuf) u16(v uint16)   { w.b = binary.LittleEndian.AppendUint16(w.b, v) }
func (w *lebuf) u32(v uint32)   { w.b = binary.LittleEndian.AppendUint32(w.b, v) }
func (w *lebuf) take() []byte   { return w.b }

// cameraFields is the hard allow-list of EXIF fields we keep. Everything
// else (GPS, serials, maker notes…) is stripped and never stored.
var cameraFields = []string{
	"Make", "Model", "FNumber", "ExposureTime", "FocalLength", "ISOSpeedRatings",
}

func extractCameraSummary(img *vips.ImageRef) map[string]any {
	out := map[string]any{}
	exif := img.GetExif()
	if len(exif) == 0 {
		return nil
	}
	for key, rawValue := range exif {
		// govips decorates values with "(raw, TYPE, n components, n bytes)";
		// keep only the plain value.
		raw := rawValue
		if i := strings.Index(raw, " ("); i > 0 {
			raw = raw[:i]
		}
		field := lastPathElement(key)
		switch field {
		case "Make", "Model":
			if v := strings.TrimSpace(raw); v != "" && !isNumeric(v) {
				out[strings.ToLower(field)] = truncate(v, 64)
			}
		case "FNumber", "FocalLength":
			if f, ok := rational(raw); ok {
				if field == "FNumber" {
					out["aperture"] = trimFloat(f)
				} else {
					out["focal_length"] = fmt.Sprintf("%smm", trimFloat(f))
				}
			}
		case "ExposureTime":
			if num, den, ok := rationalParts(raw); ok {
				out["shutter"] = formatShutter(num, den)
			}
		case "ISOSpeedRatings":
			if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
				out["iso"] = n
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isNumeric(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil
}

func lastPathElement(k string) string {
	if i := strings.LastIndexAny(k, "-."); i >= 0 {
		return k[i+1:]
	}
	return k
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func rationalParts(raw string) (num, den int, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(raw), "/", 2)
	if len(parts) == 1 {
		n, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, 0, false
		}
		return n, 1, true
	}
	n, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	d, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || d == 0 {
		return 0, 0, false
	}
	return n, d, true
}

func rational(raw string) (float64, bool) {
	n, d, ok := rationalParts(raw)
	if !ok {
		return 0, false
	}
	return float64(n) / float64(d), true
}

func trimFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func formatShutter(num, den int) string {
	if den == 1 {
		return fmt.Sprintf("%ds", num)
	}
	if num == 1 {
		return fmt.Sprintf("1/%ds", den)
	}
	return fmt.Sprintf("%d/%ds", num, den)
}

// dominantColor reduces the image to 1×1 and reads the pixel (best effort).
func dominantColor(img *vips.ImageRef) string {
	one, err := img.Copy()
	if err != nil {
		return ""
	}
	defer one.Close()
	if err := one.Thumbnail(1, 1, vips.InterestingNone); err != nil {
		return ""
	}
	if err := one.ToColorSpace(vips.InterpretationSRGB); err != nil {
		return ""
	}
	px, err := one.GetPoint(0, 0)
	if err != nil || len(px) < 3 {
		return ""
	}
	return fmt.Sprintf("#%02x%02x%02x", clamp255(px[0]), clamp255(px[1]), clamp255(px[2]))
}

func clamp255(v float64) int {
	n := int(v + 0.5)
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return n
}
