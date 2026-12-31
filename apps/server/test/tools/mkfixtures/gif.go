package main

// Minimal animated GIF writer: N solid-color frames, global color table,
// LZW-coded image data. Deliberately hand-rolled so the fixture exercises a
// real-world GIF decode path (not bytes produced by image/gif itself).

import (
	"encoding/binary"
)

func animatedGIF(w, h int, frames [][3]byte) []byte {
	// Global color table: frame colors + padding to the declared entry count.
	gct := make([]byte, 0, 12)
	palette := map[[3]byte]int{}
	for _, c := range frames {
		if _, ok := palette[c]; !ok {
			palette[c] = len(palette)
			gct = append(gct, c[0], c[1], c[2])
		}
	}
	gctSizeField := 1 // 2^(1+1) = 4 entries
	gctBytes := (1 << (gctSizeField + 1)) * 3
	for len(gct) < gctBytes {
		gct = append(gct, 0, 0, 0)
	}

	out := newByteWriter()
	out.bytes("GIF89a")
	var le [2]byte
	binary.LittleEndian.PutUint16(le[:], uint16(w))
	out.raw(le[:])
	binary.LittleEndian.PutUint16(le[:], uint16(h))
	out.raw(le[:])
	out.raw([]byte{0xF0 | byte(gctSizeField), 0, 0}) // GCT flag, size, bg, aspect
	out.raw(gct)

	// Netscape looping extension (makes the animation explicit).
	out.raw([]byte{0x21, 0xFF, 0x0B})
	out.bytes("NETSCAPE2.0")
	out.raw([]byte{0x03, 0x01, 0x00, 0x00, 0x00})

	for _, c := range frames {
		idx := byte(palette[c])
		// Graphic control extension: 8 bytes — intro(2) size(1) packed(1)
		// delay(2) transparentIdx(1) terminator(1).
		out.raw([]byte{0x21, 0xF9, 0x04, 0x00, 0x0A, 0x00, 0x00, 0x00})
		// Image descriptor.
		out.raw([]byte{0x2C})
		binary.LittleEndian.PutUint16(le[:], 0)
		out.raw(le[:])
		out.raw(le[:])
		binary.LittleEndian.PutUint16(le[:], uint16(w))
		out.raw(le[:])
		binary.LittleEndian.PutUint16(le[:], uint16(h))
		out.raw(le[:])
		out.raw([]byte{0x00}) // no local color table

		out.raw(lzwSolid(w*h, idx))
	}
	out.raw([]byte{0x3B}) // trailer
	return out.take()
}

// lzwSolid LZW-encodes a solid image of n pixels of color index ci with the
// standard variable-width GIF LZW algorithm (min code size 8). Only literal
// root codes are emitted (valid LZW: each code after the first grows the
// decoder dictionary by one entry, exactly as the encoder mirrors here).
func lzwSolid(n int, ci byte) []byte {
	const minCodeSize = 8
	const clearCode = 256
	const eoiCode = 257

	bw := &bitWriter{}
	codeSize := minCodeSize + 1
	next := 258 // next free dictionary index on the decoder side

	write := func(c int) { bw.write(uint32(c), codeSize) }

	write(clearCode)
	if n > 0 {
		write(int(ci)) // first literal after clear: no dictionary entry
	}
	for i := 1; i < n; i++ {
		write(int(ci))
		// The decoder adds one entry while processing this code.
		next++
		if next == 1<<codeSize && codeSize < 12 {
			codeSize++
		}
		if next >= 4094 {
			write(clearCode)
			codeSize = minCodeSize + 1
			next = 258
			// The literal after a clear does not grow the dictionary.
			i++
			if i < n {
				write(int(ci))
			}
		}
	}
	write(eoiCode)
	bw.flush()

	// Wrap into 255-byte sub-blocks.
	data := bw.take()
	var out []byte
	out = append(out, minCodeSize)
	for len(data) > 0 {
		chunk := data
		if len(chunk) > 255 {
			chunk = chunk[:255]
		}
		out = append(out, byte(len(chunk)))
		out = append(out, chunk...)
		data = data[len(chunk):]
	}
	out = append(out, 0) // block terminator
	return out
}

type bitWriter struct {
	buf  []byte
	acc  uint32
	bits uint
}

func (b *bitWriter) write(code uint32, size int) {
	b.acc |= code << b.bits
	b.bits += uint(size)
	for b.bits >= 8 {
		b.buf = append(b.buf, byte(b.acc&0xff))
		b.acc >>= 8
		b.bits -= 8
	}
}

func (b *bitWriter) flush() {
	if b.bits > 0 {
		b.buf = append(b.buf, byte(b.acc&0xff))
		b.acc, b.bits = 0, 0
	}
}

func (b *bitWriter) take() []byte { return b.buf }
