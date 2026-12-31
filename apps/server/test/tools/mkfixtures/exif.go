package main

// Minimal TIFF/EXIF writer: builds an EXIF APP1 payload with IFD0
// (Make/Model/Orientation/GPS pointer) and a GPS IFD with coordinates.
// IFD entries must be sorted by tag ascending (TIFF rule).

import (
	"encoding/binary"
	"sort"
)

type ifdEntry struct {
	tag    uint16
	typ    uint16 // 2=ASCII 3=SHORT 4=LONG 5=RATIONAL
	count  uint32
	raw    []byte // variable-size payload (nil for inline SHORT/LONG values)
	inline uint32
}

func asciiEntry(tag uint16, s string) ifdEntry {
	return ifdEntry{tag: tag, typ: 2, count: uint32(len(s) + 1), raw: append([]byte(s), 0)}
}

func rationals(tag uint16, vals [][2]uint32) ifdEntry {
	raw := make([]byte, 0, len(vals)*8)
	for _, v := range vals {
		var e [8]byte
		binary.LittleEndian.PutUint32(e[0:4], v[0])
		binary.LittleEndian.PutUint32(e[4:8], v[1])
		raw = append(raw, e[:]...)
	}
	return ifdEntry{tag: tag, typ: 5, count: uint32(len(vals)), raw: raw}
}

// writeIFD emits one IFD followed by its variable-size payloads.
func writeIFD(buf *byteWriter, entries []ifdEntry, dataStart uint32) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].tag < entries[j].tag })
	buf.u16(uint16(len(entries)))
	offsets := make([]uint32, len(entries))
	var cursor uint32
	for i, e := range entries {
		if len(e.raw) > 4 {
			offsets[i] = dataStart + cursor
			cursor += align4(uint32(len(e.raw)))
		}
	}
	for i, e := range entries {
		buf.u16(e.tag)
		buf.u16(e.typ)
		buf.u32(e.count)
		switch {
		case len(e.raw) > 4:
			buf.u32(offsets[i])
		case len(e.raw) > 0: // 2..4 bytes inline, left-justified
			var v [4]byte
			copy(v[:], e.raw)
			buf.u32(binary.LittleEndian.Uint32(v[:]))
		default:
			buf.u32(e.inline)
		}
	}
	buf.u32(0) // no next IFD
	for _, e := range entries {
		if len(e.raw) > 4 {
			buf.raw(e.raw)
			for pad := align4(uint32(len(e.raw))) - uint32(len(e.raw)); pad > 0; pad-- {
				buf.raw([]byte{0})
			}
		}
	}
}

func ifdLen(entries []ifdEntry) uint32 {
	var data uint32
	for _, e := range entries {
		if len(e.raw) > 4 {
			data += align4(uint32(len(e.raw)))
		}
	}
	return 2 + uint32(len(entries))*12 + 4 + data
}

// exifWithGPS builds the "Exif\0\0" APP1 payload.
func exifWithGPS(make_, model string, orientation uint16) []byte {
	ifd0 := []ifdEntry{}
	if make_ != "" {
		ifd0 = append(ifd0, asciiEntry(0x010F, make_))
	}
	if model != "" {
		ifd0 = append(ifd0, asciiEntry(0x0110, model))
	}
	ifd0 = append(ifd0, ifdEntry{tag: 0x0112, typ: 3, count: 1, inline: uint32(orientation)})
	ifd0 = append(ifd0, ifdEntry{tag: 0x8825, typ: 4, count: 1}) // GPS pointer, patched below

	gps := []ifdEntry{
		asciiEntry(0x0001, "N"),
		rationals(0x0002, [][2]uint32{{31, 1}, {14, 1}, {5234, 100}}), // latitude
		asciiEntry(0x0003, "E"),
		rationals(0x0004, [][2]uint32{{121, 1}, {29, 1}, {4002, 100}}), // longitude
	}

	const headerLen = 8
	ifd0Block := ifdLen(ifd0)
	gpsOffset := headerLen + ifd0Block

	// Patch the GPS pointer entry.
	for i := range ifd0 {
		if ifd0[i].tag == 0x8825 {
			ifd0[i].inline = gpsOffset
		}
	}

	buf := newByteWriter()
	buf.bytes("II")
	buf.u16(42)
	buf.u32(headerLen)
	writeIFD(buf, ifd0, headerLen+2+uint32(len(ifd0))*12+4)
	writeIFD(buf, gps, gpsOffset+2+uint32(len(gps))*12+4)

	return append([]byte("Exif\x00\x00"), buf.take()...)
}

type byteWriter struct{ b []byte }

func newByteWriter() *byteWriter { return &byteWriter{} }

func (w *byteWriter) bytes(s string) { w.b = append(w.b, s...) }
func (w *byteWriter) u16(v uint16) {
	var e [2]byte
	binary.LittleEndian.PutUint16(e[:], v)
	w.b = append(w.b, e[:]...)
}
func (w *byteWriter) u32(v uint32) {
	var e [4]byte
	binary.LittleEndian.PutUint32(e[:], v)
	w.b = append(w.b, e[:]...)
}
func (w *byteWriter) raw(p []byte) { w.b = append(w.b, p...) }
func (w *byteWriter) take() []byte { return w.b }

func align4(n uint32) uint32 { return (n + 3) &^ 3 }
