package vipsengine

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// stripJPEGSegments removes every APPn and COM segment before the start of
// scan (SOS) — EXIF, XMP, IPTC, ICC hints and comments — without touching a
// single entropy byte. This is the lossless "jpegtran -strip" equivalent,
// implemented at the byte level. The pipeline already fully decoded the file
// through libvips before calling this, so the structure is known-sane.
func stripJPEGSegments(data []byte) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, errors.New("not a JPEG")
	}
	out := make([]byte, 0, len(data))
	out = append(out, data[0], data[1])

	i := 2
	for i+4 <= len(data) {
		// Tolerate fill bytes before a marker.
		if data[i] != 0xFF {
			return nil, fmt.Errorf("jpeg structure broken at %d", i)
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++

		switch {
		case marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01:
			// Standalone markers (SOI, RSTn, TEM): copy without payload.
			out = append(out, 0xFF, marker)
		case marker == 0xDA: // SOS: copy this segment + all entropy data verbatim
			if i+2 > len(data) {
				return nil, errors.New("truncated SOS")
			}
			segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
			if segLen < 2 || i+segLen > len(data) {
				return nil, errors.New("bad SOS length")
			}
			out = append(out, 0xFF, marker)
			out = append(out, data[i:i+segLen]...)
			out = append(out, data[i+segLen:]...) // entropy + EOI, byte-exact
			return out, nil
		case marker >= 0xE0 && marker <= 0xEF || marker == 0xFE:
			// APPn / COM: drop the whole segment (metadata).
			if i+2 > len(data) {
				return nil, errors.New("truncated segment")
			}
			segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
			if segLen < 2 || i+segLen > len(data) {
				return nil, errors.New("bad segment length")
			}
			i += segLen
		case marker == 0xD9: // EOI
			out = append(out, 0xFF, marker)
		default: // SOF, DHT, DQT, DRI …: keep verbatim
			if i+2 > len(data) {
				return nil, errors.New("truncated segment")
			}
			segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
			if segLen < 2 || i+segLen > len(data) {
				return nil, errors.New("bad segment length")
			}
			out = append(out, 0xFF, marker)
			out = append(out, data[i:i+segLen]...)
			i += segLen
		}
	}
	return nil, errors.New("no SOS found")
}
