package vipsengine

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
)

var engine Engine

func TestMain(m *testing.M) {
	engine = New()
	if err := engine.Startup(); err != nil {
		panic(err)
	}
	code := m.Run()
	engine.Shutdown()
	os.Exit(code)
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "test", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestProbeRecognizesFixtures(t *testing.T) {
	cases := []struct {
		name   string
		format string
		w, h   int
	}{
		{"jpeg_plain.jpg", "jpeg", 800, 600},
		{"png.png", "png", 500, 400},
		{"webp.webp", "webp", 640, 480},
		{"gif_anim.gif", "gif", 64, 64}, // canvas size
	}
	for _, c := range cases {
		fi, err := engine.Probe(fixture(t, c.name))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if fi.Format != c.format || fi.Width != c.w || fi.Height != c.h {
			t.Fatalf("%s: %+v", c.name, fi)
		}
	}
	// Animated frame count.
	fi, _ := engine.Probe(fixture(t, "gif_anim.gif"))
	if fi.Frames != 3 {
		t.Fatalf("gif frames = %d, want 3", fi.Frames)
	}
}

func TestProbeRejectsHugeHeader(t *testing.T) {
	_, err := engine.Probe(fixture(t, "png_huge_header.png"))
	if err == nil || !strings.Contains(err.Error(), "decode limits") {
		t.Fatalf("expected decode-limit refusal, got %v", err)
	}
}

func TestProbeRejectsDisguisedContent(t *testing.T) {
	for _, name := range []string{"disguised_svg.jpg", "disguised_pdf.png", "polyglot.jpg"} {
		if _, err := engine.Probe(fixture(t, name)); err == nil {
			t.Fatalf("%s: expected vips to refuse the payload", name)
		}
	}
}

func TestProcessJPEGStripsPrivacy(t *testing.T) {
	res, err := engine.Process(fixture(t, "jpeg_gps.jpg"), Options{WebPQuality: 82, KeepOriginal: true})
	if err != nil {
		t.Fatal(err)
	}

	// Camera summary keeps the model but nothing location-ish.
	if res.Camera["model"] != "Scenery X100" || res.Camera["make"] != "TestCam" {
		t.Fatalf("camera: %v", res.Camera)
	}
	for k := range res.Camera {
		if strings.Contains(strings.ToLower(k), "gps") || strings.Contains(strings.ToLower(k), "lat") {
			t.Fatalf("location data in camera summary: %s", k)
		}
	}

	// The sanitized original is a JPEG, has no EXIF APP1, no GPS bytes and
	// stays decodable at full size.
	orig := res.Original
	if orig.MimeType != "image/jpeg" {
		t.Fatalf("original mime %s", orig.MimeType)
	}
	if bytes.Contains(orig.Data, []byte("Exif\x00\x00")) {
		t.Fatal("original still contains an EXIF APP1 segment")
	}
	if bytes.Contains(orig.Data, []byte("GPS")) {
		t.Fatal("original still contains GPS data")
	}
	fi, err := engine.Probe(orig.Data)
	if err != nil || fi.Width != 800 || fi.Height != 600 {
		t.Fatalf("stripped original not decodable at original size: %+v %v", fi, err)
	}

	// Re-encoded variants may carry a *synthesized* EXIF chunk (orientation +
	// resolution only — libvips does this), but never private data: assert
	// no GPS, no camera identifiers from the source.
	for name, data := range map[string][]byte{"primary": res.Primary.Data, "thumb": res.Thumb.Data} {
		if i := hasWebpEXIFChunk(data); i >= 0 {
			chunk := data[i+8 : min(i+8+chunkSize(data, i), len(data))]
			for _, leak := range []string{"GPS", "TestCam", "Scenery X100"} {
				if bytes.Contains(chunk, []byte(leak)) {
					t.Fatalf("%s webp chunk leaks %q", name, leak)
				}
			}
		}
	}
	if res.Primary.Width != 800 || res.Primary.MimeType != "image/webp" {
		t.Fatalf("primary: %d %s", res.Primary.Width, res.Primary.MimeType)
	}
	if res.Thumb.Width != 400 {
		t.Fatalf("thumb width %d", res.Thumb.Width)
	}
	if res.DominantColor == "" || !strings.HasPrefix(res.DominantColor, "#") {
		t.Fatalf("dominant color %q", res.DominantColor)
	}
}

func TestProcessBakesOrientation(t *testing.T) {
	// 400x300 with EXIF orientation 6 (rotate 90° CW) → 300x400 after baking.
	res, err := engine.Process(fixture(t, "jpeg_orient6.jpg"), Options{WebPQuality: 82, KeepOriginal: true})
	if err != nil {
		t.Fatal(err)
	}
	// Distribution variants carry the rotation baked into pixels.
	if res.Width != 300 || res.Height != 400 {
		t.Fatalf("orientation not baked: %dx%d", res.Width, res.Height)
	}
	// The sanitized original keeps original pixels and re-injects only the
	// (non-sensitive) orientation tag, so viewers still show it upright.
	orig, err := vips.LoadImageFromBuffer(res.Original.Data, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer orig.Close()
	if o := orig.GetOrientation(); o != 6 {
		t.Fatalf("orientation tag not preserved on original: %d", o)
	}
	if orig.Width() != 400 || orig.Height() != 300 {
		t.Fatalf("original pixels changed: %dx%d", orig.Width(), orig.Height())
	}
}

func TestProcessAnimatedGif(t *testing.T) {
	res, err := engine.Process(fixture(t, "gif_anim.gif"), Options{WebPQuality: 80, KeepOriginal: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Frames != 3 {
		t.Fatalf("frames %d", res.Frames)
	}
	if res.Primary.MimeType != "image/webp" || len(res.Primary.Data) == 0 {
		t.Fatal("primary webp missing for animation")
	}
	if res.Thumb.MimeType != "image/webp" || len(res.Thumb.Data) == 0 {
		t.Fatal("thumb missing for animation")
	}
	if res.Original.MimeType != "image/gif" {
		t.Fatalf("original mime %s", res.Original.MimeType)
	}
	// The sanitized original must still be a 3-frame animation.
	img, err := vips.LoadImageFromBuffer(res.Original.Data, func() *vips.ImportParams { p := vips.NewImportParams(); p.NumPages.Set(-1); return p }())
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	if img.Pages() != 3 {
		t.Fatalf("sanitized gif frames = %d", img.Pages())
	}
}

func TestProcessAVIFOptionDegradesCleanly(t *testing.T) {
	// On runtimes without a HEIF encoder the AVIF option must surface a
	// clear error, not a crash (default deployments keep it off).
	_, err := engine.Process(fixture(t, "jpeg_plain.jpg"), Options{WebPQuality: 82, MakeAVIF: true})
	if err != nil {
		if !strings.Contains(err.Error(), "avif") && !strings.Contains(err.Error(), "heif") {
			t.Fatalf("unexpected avif failure shape: %v", err)
		}
	}
}

// hasWebpEXIFChunk returns the byte offset of the EXIF chunk (or -1) by
// scanning RIFF chunks.
func hasWebpEXIFChunk(data []byte) int {
	if len(data) < 12 || string(data[0:4]) != "RIFF" {
		return -1
	}
	i := 12
	for i+8 <= len(data) {
		name := string(data[i : i+4])
		if name == "EXIF" {
			return i
		}
		size := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		i += 8 + size
		if size%2 != 0 {
			i++ // chunks are padded to even sizes
		}
	}
	return -1
}

func chunkSize(data []byte, at int) int {
	return int(binary.LittleEndian.Uint32(data[at+4 : at+8]))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestStripJPEGSegmentsKeepsPixelsByteIdentical(t *testing.T) {
	raw := fixture(t, "jpeg_gps.jpg")
	stripped, err := stripJPEGSegments(raw)
	if err != nil {
		t.Fatal(err)
	}
	// Decodable and identical dimensions.
	fi, err := engine.Probe(stripped)
	if err != nil || fi.Width != 800 || fi.Height != 600 {
		t.Fatalf("stripped: %+v %v", fi, err)
	}
	// Entropy data is byte-identical: everything after the SOS header.
	tail := func(b []byte) []byte {
		i := bytes.Index(b, []byte{0xFF, 0xDA})
		if i < 0 {
			t.Fatal("no SOS")
		}
		return b[i:]
	}
	if !bytes.Equal(tail(raw), tail(stripped)) {
		t.Fatal("entropy data changed: strip is not lossless")
	}
}

func TestStripJPEGSegmentsRejectsGarbage(t *testing.T) {
	if _, err := stripJPEGSegments([]byte("not a jpeg")); err == nil {
		t.Fatal("garbage accepted")
	}
	// Truncated file: header claims a segment beyond EOF.
	broken := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10}, []byte("short")...)
	if _, err := stripJPEGSegments(broken); err == nil {
		t.Fatal("truncated accepted")
	}
}
