package vipsengine

import (
	"encoding/binary"
	"errors"
)

// Format identifiers (canonical names across the whole backend).
const (
	FormatJPEG = "jpeg"
	FormatPNG  = "png"
	FormatWEBP = "webp"
	FormatGIF  = "gif"
	FormatAVIF = "avif"
	FormatHEIC = "heic"
)

// SniffFormat identifies the payload from magic bytes only — the client
// Content-Type and file extension are never trusted. SVG, HTML, XML, PDF and
// every other active content shape are refused here.
func SniffFormat(data []byte) (string, bool) {
	if len(data) < 12 {
		return "", false
	}
	switch {
	case data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return FormatJPEG, true
	case string(data[0:8]) == "\x89PNG\r\n\x1a\n":
		return FormatPNG, true
	case string(data[0:6]) == "GIF87a" || string(data[0:6]) == "GIF89a":
		if !validGIFStream(data) {
			return "", false
		}
		return FormatGIF, true
	case string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return FormatWEBP, true
	case string(data[4:8]) == "ftyp":
		brand := string(data[8:12])
		switch brand {
		case "avif", "avis":
			return FormatAVIF, true
		case "heic", "heix", "heim", "heis", "mif1", "msf1":
			return FormatHEIC, true
		}
		return "", false
	}
	return "", false
}

// headerDims extracts width/height (and frame count where cheap) from the
// image header without any decode. Frames = 0 means unknown.
func headerDims(data []byte) (w, h, frames int, err error) {
	format, ok := SniffFormat(data)
	if !ok {
		return 0, 0, 0, errors.New("unknown format")
	}
	switch format {
	case FormatPNG:
		if len(data) < 24 {
			return 0, 0, 0, errors.New("short png")
		}
		return int(binary.BigEndian.Uint32(data[16:20])), int(binary.BigEndian.Uint32(data[20:24])), 1, nil
	case FormatGIF:
		if len(data) < 14 {
			return 0, 0, 0, errors.New("short gif")
		}
		w = int(binary.LittleEndian.Uint16(data[6:8]))
		h = int(binary.LittleEndian.Uint16(data[8:10]))
		// Validate the logical screen descriptor structurally: a header
		// stuffed in front of HTML/script (polyglot) fails here, before the
		// bogus dimensions can be mistaken for a decode-limit case.
		next := 13
		if data[10]&0x80 != 0 {
			next += 3 << ((data[10] & 0x07) + 1)
		}
		if next >= len(data) || (data[next] != 0x21 && data[next] != 0x2C && data[next] != 0x3B) {
			return 0, 0, 0, errors.New("invalid gif block stream")
		}
		return w, h, gifFrameCount(data), nil
	case FormatJPEG:
		return jpegDims(data)
	case FormatWEBP:
		return webpDims(data)
	default: // avif/heif headers are ispe-box based; let the decoder decide
		return 0, 0, 0, nil
	}
}

// jpegDims walks the marker segments to the first SOF frame header.
func jpegDims(data []byte) (int, int, int, error) {
	i := 2
	for i+4 < len(data) {
		if data[i] != 0xFF {
			return 0, 0, 0, errors.New("jpeg marker desync")
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		m := data[i]
		i++
		switch {
		case m == 0xD8 || (m >= 0xD0 && m <= 0xD7) || m == 0x01:
			continue
		case m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC: // SOF0..15
			if i+7 > len(data) {
				return 0, 0, 0, errors.New("short SOF")
			}
			h := int(binary.BigEndian.Uint16(data[i+3 : i+5]))
			w := int(binary.BigEndian.Uint16(data[i+5 : i+7]))
			return w, h, 1, nil
		default:
			if i+2 > len(data) {
				return 0, 0, 0, errors.New("short segment")
			}
			segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
			if segLen < 2 || i+segLen > len(data) {
				return 0, 0, 0, errors.New("bad segment length")
			}
			i += segLen
		}
	}
	return 0, 0, 0, errors.New("no SOF found")
}

// webpDims reads the canvas size from VP8X, or the frame size from VP8/VP8L.
func webpDims(data []byte) (int, int, int, error) {
	if len(data) < 30 {
		return 0, 0, 0, errors.New("short webp")
	}
	kind := string(data[12:16])
	switch kind {
	case "VP8X":
		// VP8X payload: flags(1) + reserved(3) + canvas-w-minus-one (24-bit
		// LE) + canvas-h-minus-one. So dims live at offsets 24..29.
		if len(data) < 30 {
			return 0, 0, 0, errors.New("short webp")
		}
		w := 1 + int(data[24]) | int(data[25])<<8 | int(data[26])<<16
		h := 1 + int(data[27]) | int(data[28])<<8 | int(data[29])<<16
		// Frame counts are not stored in the header; animated webp inputs
		// rely on the byte-size limit plus the per-frame dimension guard.
		return w, h, 1, nil
	case "VP8 ":
		if len(data) < 26 {
			return 0, 0, 0, errors.New("short vp8")
		}
		p := 20 // frame tag(3) at 20..22
		w := int(binary.LittleEndian.Uint16(data[p+3:p+5])) & 0x3fff
		h := int(binary.LittleEndian.Uint16(data[p+5:p+7])) & 0x3fff
		return w, h, 1, nil
	case "VP8L":
		if len(data) < 25 {
			return 0, 0, 0, errors.New("short vp8l")
		}
		b := data[21:25]
		w := 1 + (int(b[0]) | int(b[1]&0x3f)<<8)
		h := 1 + (int(b[1])>>6 | int(b[2])<<2 | int(b[3]&0x0f)<<10)
		return w, h, 1, nil
	}
	return 0, 0, 0, errors.New("unknown webp chunk")
}

// gifFrameCount counts image descriptors (0x2C intros) in the byte stream.
// Cheap approximation of frame count, immune to comment-extension tricks.
func gifFrameCount(data []byte) int {
	count := 0
	// Skip header + (optional) global color table: entries = 2^(field+1).
	i := 13 + 3<<((data[10]&0x07)+1)
	for i < len(data) {
		switch data[i] {
		case 0x21: // extension: 0x21 label, sub-blocks until 0x00
			if i+2 > len(data) {
				return count
			}
			i += 2
			for i < len(data) {
				n := int(data[i])
				if n == 0 {
					i++
					break
				}
				i += 1 + n
			}
		case 0x2C: // image descriptor
			count++
			if i+10 > len(data) {
				return count
			}
			flags := data[i+9]
			i += 10
			if flags&0x80 != 0 { // local color table
				i += 3 << ((flags & 0x07) + 1)
			}
			if i >= len(data) {
				return count
			}
			minCodeSize := int(data[i])
			i++
			_ = minCodeSize
			// skip LZW sub-blocks
			for i < len(data) {
				n := int(data[i])
				if n == 0 {
					i++
					break
				}
				i += 1 + n
			}
		case 0x3B: // trailer
			return count
		default:
			return count
		}
	}
	return count
}

// validGIFStream checks the screen descriptor and the first block marker so
// a GIF signature glued onto HTML/script (polyglot) is rejected at the
// magic-byte gate instead of reaching the header dimension parser.
func validGIFStream(data []byte) bool {
	if len(data) < 14 {
		return false
	}
	next := 13
	if data[10]&0x80 != 0 {
		next += 3 << ((data[10] & 0x07) + 1)
	}
	if next >= len(data) {
		return false
	}
	return data[next] == 0x21 || data[next] == 0x2C || data[next] == 0x3B
}
