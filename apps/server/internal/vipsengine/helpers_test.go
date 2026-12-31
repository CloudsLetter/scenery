package vipsengine

import (
	"errors"
	"testing"
)

func TestCameraParsingHelpers(t *testing.T) {
	n, d, ok := rationalParts("1/250")
	if !ok || n != 1 || d != 250 {
		t.Fatalf("rationalParts frac = %d/%d %v", n, d, ok)
	}
	if n, d, ok := rationalParts("2"); !ok || n != 2 || d != 1 {
		t.Fatalf("rationalParts int = %d/%d %v", n, d, ok)
	}
	if _, _, ok := rationalParts("x/1"); ok {
		t.Fatal("invalid rational accepted")
	}
	if _, _, ok := rationalParts("1/0"); ok {
		t.Fatal("zero denominator accepted")
	}
	if v, ok := rational("28/10"); !ok || v != 2.8 {
		t.Fatalf("rational = %v %v", v, ok)
	}
	if got := trimFloat(2.5); got != "2.5" {
		t.Fatalf("trimFloat = %q", got)
	}
	if formatShutter(2, 1) != "2s" || formatShutter(1, 250) != "1/250s" || formatShutter(1, 2) != "1/2s" {
		t.Fatal("formatShutter variants")
	}
	if formatShutter(3, 2) != "3/2s" {
		t.Fatalf("formatShutter fallback = %q", formatShutter(3, 2))
	}
	if lastPathElement("exif-ifd0-Model") != "Model" || lastPathElement("Model") != "Model" {
		t.Fatal("lastPathElement")
	}
	if truncate("abcdef", 3) != "abc" || truncate("ab", 3) != "ab" {
		t.Fatal("truncate")
	}
	if clamp255(-5) != 0 || clamp255(300) != 255 || clamp255(12.6) != 13 {
		t.Fatal("clamp255")
	}
}

func TestSniffAndHeaderValidation(t *testing.T) {
	// Minimal valid GIF header + trailer.
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	if f, ok := SniffFormat(gif); !ok || f != FormatGIF {
		t.Fatalf("valid gif sniff = %q %v", f, ok)
	}
	if validGIFStream([]byte("GIF89a")) {
		t.Fatal("short gif must be rejected")
	}
	if validGIFStream([]byte("GIF89a<html><script>x</script>")) {
		t.Fatal("gif polyglot must be rejected")
	}
	// AVIF/HEIC brands are recognized from ftyp boxes.
	if f, ok := SniffFormat([]byte("....ftypavif0000")); !ok || f != FormatAVIF {
		t.Fatalf("avif sniff = %q %v", f, ok)
	}
	if f, ok := SniffFormat([]byte("....ftypheic0000")); !ok || f != FormatHEIC {
		t.Fatalf("heic sniff = %q %v", f, ok)
	}
	if _, ok := SniffFormat([]byte("....ftypmp420000")); ok {
		t.Fatal("mp4 should not sniff as image")
	}
	if MimeFor("jpeg") != "image/jpeg" || MimeFor("unknown") != "" {
		t.Fatal("MimeFor")
	}
}

func TestPixelGuardAndWebPDims(t *testing.T) {
	if err := pixelGuard(FormatInfo{Width: 10, Height: 10, Frames: 1}); err != nil {
		t.Fatalf("valid header rejected: %v", err)
	}
	if err := pixelGuard(FormatInfo{Width: 0, Height: 10, Frames: 1}); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("zero dims err = %v", err)
	}
	if err := pixelGuard(FormatInfo{Width: MaxDimension + 1, Height: 10, Frames: 1}); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("wide err = %v", err)
	}
	if err := pixelGuard(FormatInfo{Width: 10000, Height: 10000, Frames: 1}); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("pixels err = %v", err)
	}
	if err := pixelGuard(FormatInfo{Width: 10, Height: 10, Frames: MaxFrames + 1}); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("frames err = %v", err)
	}

	// VP8L header: RIFF....WEBPVP8L + payload.
	webp := make([]byte, 30)
	copy(webp[0:4], "RIFF")
	copy(webp[8:12], "WEBP")
	copy(webp[12:16], "VP8L")
	webp[20] = 0x2f
	webp[21] = 0x00 // width bits
	webp[22] = 0x00
	webp[23] = 0x00
	webp[24] = 0x00
	if f, ok := SniffFormat(webp); !ok || f != FormatWEBP {
		t.Fatalf("webp sniff = %q %v", f, ok)
	}
	if w, h, _, err := headerDims(webp); err != nil || w <= 0 || h <= 0 {
		t.Fatalf("webp vp8l dims = %dx%d %v", w, h, err)
	}
}
