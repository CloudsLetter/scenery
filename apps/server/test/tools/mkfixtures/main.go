// Command mkfixtures generates the real image test fixtures used by the
// vipsengine and API tests (run: go run ./test/tools/mkfixtures from
// apps/server). Fixtures are committed under test/fixtures.
package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"

	"github.com/davidbyttow/govips/v2/vips"

	"scenery/server/internal/vipsengine"
)

const outDir = "test/fixtures"

func main() {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fatal(err)
	}

	engine := vipsengine.New()
	if err := engine.Startup(); err != nil {
		fatal(err)
	}
	defer engine.Shutdown()

	base := gradientJPEG(t, 800, 600, 82)
	write(t, outDir, "jpeg_plain.jpg", base)

	// JPEG with EXIF: Make/Model + Orientation 1 + GPS coordinates.
	write(t, outDir, "jpeg_gps.jpg", injectExif(base, exifWithGPS("TestCam", "Scenery X100", 1)))

	// Portrait-tagged landscape JPEG: orientation 6 must be baked in.
	portrait := gradientJPEG(t, 400, 300, 82)
	write(t, outDir, "jpeg_orient6.jpg", injectExif(portrait, exifWithGPS("", "", 6)))

	write(t, outDir, "png.png", render(t, 500, 400, func(img *vips.ImageRef) ([]byte, error) {
		out, _, err := img.ExportPng(nil)
		return out, err
	}))

	write(t, outDir, "webp.webp", render(t, 640, 480, func(img *vips.ImageRef) ([]byte, error) {
		out, _, err := img.ExportWebp(&vips.WebpExportParams{Quality: 80})
		return out, err
	}))

	// AVIF may be unavailable if the runtime lacks libaom — tolerate.
	avif, err := renderErr(t, 256, 192, func(img *vips.ImageRef) ([]byte, error) {
		out, _, err := img.ExportAvif(&vips.AvifExportParams{Quality: 50, Effort: 3})
		return out, err
	})
	if err != nil {
		fmt.Println("! avif fixture skipped (no AV1 encoder):", err)
	} else {
		write(t, outDir, "avif.avif", avif)
	}

	write(t, outDir, "gif_anim.gif", animatedGIF(64, 64, [][3]byte{{255, 0, 0}, {0, 200, 40}, {40, 80, 255}}))

	// A PNG whose header claims 20000x20000: must be refused before decoding.
	write(t, outDir, "png_huge_header.png", patchIHDR(readFixturePng(t), 20000, 20000))

	// Disguised active content (rejected by the magic-byte gate, not vips).
	write(t, outDir, "disguised_svg.jpg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><script>alert(1)</script></svg>`))
	write(t, outDir, "disguised_pdf.png", []byte("%PDF-1.4 fake pdf named png\n"))
	write(t, outDir, "polyglot.jpg", []byte("GIF89a<html><script>alert(1)</script>"))

	// Sanity: every image fixture must survive the engine header probe.
	for _, name := range []string{"jpeg_plain.jpg", "jpeg_gps.jpg", "jpeg_orient6.jpg", "png.png", "webp.webp", "gif_anim.gif", "png_huge_header.png"} {
		data := mustRead(t, filepath.Join(outDir, name))
		fi, err := engine.Probe(data)
		switch name {
		case "png_huge_header.png":
			if err == nil {
				t.Fatalf("%s: expected decode-limit refusal, got %+v", name, fi)
			}
		default:
			if err != nil {
				t.Fatalf("%s: probe: %v", name, err)
			}
			fmt.Printf("✓ %-22s %s %dx%d frames=%d\n", name, fi.Format, fi.Width, fi.Height, fi.Frames)
		}
	}
	fmt.Println("✓ fixtures written to", outDir)
}

// ---- image construction helpers -------------------------------------------

func gradientJPEG(t T, w, h, quality int) []byte {
	return render(t, w, h, func(img *vips.ImageRef) ([]byte, error) {
		out, _, err := img.ExportJpeg(&vips.JpegExportParams{Quality: quality})
		return out, err
	})
}

func render(t T, w, h int, export func(*vips.ImageRef) ([]byte, error)) []byte {
	out, err := renderErr(t, w, h, export)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func renderErr(t T, w, h int, export func(*vips.ImageRef) ([]byte, error)) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(255 * x / w),
				G: uint8(255 * y / h),
				B: uint8((x ^ y) & 0xff),
				A: 255,
			})
		}
	}
	ref, err := vips.NewImageFromGoImage(img)
	if err != nil {
		return nil, err
	}
	defer ref.Close()
	return export(ref)
}

// patchIHDR rewrites the IHDR dimensions of a PNG.
func patchIHDR(png []byte, w, h int) []byte {
	out := append([]byte(nil), png...)
	binary.BigEndian.PutUint32(out[16:20], uint32(w))
	binary.BigEndian.PutUint32(out[20:24], uint32(h))
	return out
}

func readFixturePng(t T) []byte {
	return mustRead(t, filepath.Join(outDir, "png.png"))
}

// ---- tiny helpers ----------------------------------------------------------

type T interface {
	Fatalf(format string, args ...any)
	Fatal(args ...any)
}

var t testingT

type testingT struct{}

func (testingT) Fatalf(format string, args ...any) { fatal(fmt.Errorf(format, args...)) }
func (testingT) Fatal(args ...any)                 { fatal(fmt.Errorf("%v", args...)) }

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "mkfixtures:", err)
	os.Exit(1)
}

func mustRead(t T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func write(t T, dir, name string, data []byte) {
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("✓ wrote %-24s %6d bytes\n", name, len(data))
}

// injectExif inserts an EXIF APP1 segment right after the JPEG SOI.
func injectExif(jpeg []byte, exif []byte) []byte {
	segLen := len(exif) + 2
	out := make([]byte, 0, len(jpeg)+segLen+2)
	out = append(out, jpeg[0], jpeg[1]) // SOI
	out = append(out, 0xFF, 0xE1)
	var lenBE [2]byte
	binary.BigEndian.PutUint16(lenBE[:], uint16(segLen))
	out = append(out, lenBE[:]...)
	out = append(out, exif...)
	out = append(out, jpeg[2:]...)
	return out
}
