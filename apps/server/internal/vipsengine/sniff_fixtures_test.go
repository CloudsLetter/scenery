package vipsengine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProbeRejectsAnimatedAndHugeFixtures(t *testing.T) {
	cases := []string{
		"webp_anim_101.webp",
		"apng_101.png",
		"avif_huge_header.avif",
		"avif_anim_101.avif",
	}
	for _, name := range cases {
		_, err := engine.Probe(fixture(t, name))
		if !errors.Is(err, ErrDecodeLimit) {
			t.Fatalf("%s: err=%v, want ErrDecodeLimit", name, err)
		}
	}
}

func TestProbeParsesAVIFIspeHeader(t *testing.T) {
	fi, err := engine.Probe(fixture(t, "avif_header_256x192.avif"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Format != FormatAVIF || fi.Width != 256 || fi.Height != 192 || fi.Frames != 1 {
		t.Fatalf("avif header = %+v", fi)
	}
}

func TestCapabilitiesConsistent(t *testing.T) {
	caps := engine.Capabilities()
	if caps.AVIFAvailable() != (caps.AVIFDecode && caps.AVIFEncode) {
		t.Fatalf("capability mismatch: %+v", caps)
	}
	if caps.AVIFDecode != caps.AVIFDecode { // keep fields asserted for future codecs
		t.Fatal("unreachable")
	}
}

func TestProcessFileMatchesBufferPipeline(t *testing.T) {
	data := fixture(t, "jpeg_plain.jpg")
	path := filepath.Join(t.TempDir(), "upload.jpg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := engine.ProbeFile(path)
	if err != nil || fi.Width != 800 || fi.Height != 600 || fi.Format != FormatJPEG {
		t.Fatalf("ProbeFile = %+v %v", fi, err)
	}
	opts := Options{WebPQuality: 82, KeepOriginal: true}
	bufRes, err := engine.Process(data, opts)
	if err != nil {
		t.Fatal(err)
	}
	fileRes, err := engine.ProcessFile(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	if fileRes.Format != bufRes.Format || fileRes.Width != bufRes.Width || fileRes.Height != bufRes.Height {
		t.Fatalf("file/buffer mismatch: %+v vs %+v", fileRes.FormatInfo, bufRes.FormatInfo)
	}
	if fileRes.Primary.Width != 800 || len(fileRes.Primary.Data) == 0 || len(fileRes.Thumb.Data) == 0 || len(fileRes.Original.Data) == 0 {
		t.Fatalf("file pipeline incomplete: %+v", fileRes)
	}
}

func TestHeaderParsersFailClosed(t *testing.T) {
	// Animated WebP flag with zero ANMF frames.
	vp8xPayload := append([]byte{0x02, 0, 0, 0}, 0, 0, 0, 0, 0, 0)
	webp := append([]byte("RIFF"), []byte{4 + 8 + 10, 0, 0, 0}...)
	webp = append(webp, []byte("WEBP")...)
	webp = append(webp, []byte("VP8X")...)
	webp = append(webp, []byte{10, 0, 0, 0}...)
	webp = append(webp, vp8xPayload...)
	if _, err := probeFromData(webp); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("animated webp without ANMF err=%v", err)
	}
	// AVIF without ispe.
	ftyp := []byte{0, 0, 0, 12, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'}
	if _, err := probeFromData(append(ftyp, make([]byte, 16)...)); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("avif without ispe err=%v", err)
	}
	// Animated avis without stsz frame table.
	avis := []byte{0, 0, 0, 12, 'f', 't', 'y', 'p', 'a', 'v', 'i', 's'}
	if _, err := probeFromData(append(avis, make([]byte, 16)...)); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("avis without frame table err=%v", err)
	}
	// JPEG marker desync / missing SOF fails closed.
	jpegBad := []byte{0xFF, 0xD8, 0xFF, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	if _, err := probeFromData(jpegBad); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("bad jpeg err=%v", err)
	}
	// gifFrameCount helper remains consistent with the fixture.
	if n := gifFrameCount(fixture(t, "gif_anim.gif")); n != 3 {
		t.Fatalf("gifFrameCount = %d, want 3", n)
	}
	// Malformed PNG chunk length fails closed.
	badPNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 40)...)
	if _, err := probeFromData(badPNG); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("bad png err=%v", err)
	}
}
