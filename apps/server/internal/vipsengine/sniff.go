package vipsengine

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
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
		case "heic", "heix", "heim", "heis", "mif1", "msf1", "hevc", "hevx", "hevs":
			return FormatHEIC, true
		}
		return "", false
	}
	return "", false
}

// headerDims extracts width/height/frame count from the image header without
// decoding pixels. Frames is always >= 1 or an error is returned (fail
// closed: unknown animation frame counts are never guessed).
func headerDims(data []byte) (w, h, frames int, err error) {
	return headerDimsAt(bytes.NewReader(data), int64(len(data)))
}

func probeFileHeader(f *fileReaderAt) (string, []byte, error) {
	n := int64(1024)
	if f.size < n {
		n = f.size
	}
	if n < 12 {
		return "", nil, errors.New("file too short")
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, 0); err != nil && err != io.EOF {
		return "", nil, err
	}
	format, ok := SniffFormat(buf)
	if !ok {
		return "", buf, errors.New("unrecognized content")
	}
	return format, buf, nil
}

type fileReaderAt struct {
	r    io.ReaderAt
	size int64
}

func (f *fileReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= f.size {
		return 0, io.EOF
	}
	if int64(len(p)) > f.size-off {
		p = p[:f.size-off]
	}
	n, err := f.r.ReadAt(p, off)
	if err == nil && int64(n) < int64(len(p)) {
		err = io.EOF
	}
	return n, err
}

func headerDimsAt(r io.ReaderAt, size int64) (w, h, frames int, err error) {
	if size < 12 {
		return 0, 0, 0, errors.New("short file")
	}
	hdr := make([]byte, 1024)
	hn := int64(len(hdr))
	if size < hn {
		hn = size
	}
	if _, err := r.ReadAt(hdr[:hn], 0); err != nil && err != io.EOF {
		return 0, 0, 0, err
	}
	hdr = hdr[:hn]
	format, ok := SniffFormat(hdr)
	if !ok {
		return 0, 0, 0, errors.New("unknown format")
	}
	fr := &fileReaderAt{r: r, size: size}
	switch format {
	case FormatPNG:
		return pngDimsAt(fr)
	case FormatGIF:
		return gifDimsAt(fr)
	case FormatJPEG:
		return jpegDimsAt(fr)
	case FormatWEBP:
		return webpDimsAt(fr)
	case FormatAVIF, FormatHEIC:
		brand := ""
		if len(hdr) >= 12 {
			brand = string(hdr[8:12])
		}
		return heifDimsAt(fr, brand)
	default:
		return 0, 0, 0, errors.New("unsupported format")
	}
}

func readAtFull(r io.ReaderAt, buf []byte, off int64) error {
	n, err := r.ReadAt(buf, off)
	if n != len(buf) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}

// pngDimsAt reads IHDR and walks chunks for apng acTL num_frames.
func pngDimsAt(f *fileReaderAt) (int, int, int, error) {
	if f.size < 33 {
		return 0, 0, 0, errors.New("short png")
	}
	ihdr := make([]byte, 24)
	if err := readAtFull(f, ihdr, 8); err != nil {
		return 0, 0, 0, errors.New("short png ihdr")
	}
	if string(ihdr[4:8]) != "IHDR" {
		return 0, 0, 0, errors.New("png missing IHDR")
	}
	w := int(binary.BigEndian.Uint32(ihdr[8:12]))
	h := int(binary.BigEndian.Uint32(ihdr[12:16]))
	frames := 1
	off := int64(8)
	chunkHdr := make([]byte, 8)
	for off+12 <= f.size {
		if err := readAtFull(f, chunkHdr, off); err != nil {
			return 0, 0, 0, errors.New("truncated png chunk")
		}
		length := int64(binary.BigEndian.Uint32(chunkHdr[0:4]))
		typ := string(chunkHdr[4:8])
		dataOff := off + 8
		end := dataOff + length + 4 // data + CRC
		if length < 0 || end > f.size || end < dataOff {
			return 0, 0, 0, errors.New("bad png chunk length")
		}
		switch typ {
		case "acTL":
			if length < 8 {
				return 0, 0, 0, errors.New("short png acTL")
			}
			var actl [8]byte
			if err := readAtFull(f, actl[:], dataOff); err != nil {
				return 0, 0, 0, errors.New("short png acTL")
			}
			nf := int(binary.BigEndian.Uint32(actl[0:4]))
			if nf <= 0 {
				return 0, 0, 0, errors.New("invalid png frame count")
			}
			frames = nf
		case "IDAT", "IEND":
			// APNG acTL must appear before IDAT; if we reached image data
			// without one this is a still PNG.
			return w, h, frames, nil
		}
		off = end
	}
	return w, h, frames, nil
}

// jpegDimsAt walks marker segments to the first SOF frame header.
func jpegDimsAt(f *fileReaderAt) (int, int, int, error) {
	rd := bufio.NewReaderSize(io.NewSectionReader(f.r, 0, f.size), 4096)
	if _, err := rd.Discard(2); err != nil {
		return 0, 0, 0, errors.New("short jpeg")
	}
	for {
		b, err := rd.ReadByte()
		if err != nil {
			break
		}
		if b != 0xFF {
			return 0, 0, 0, errors.New("jpeg marker desync")
		}
		for {
			b, err = rd.ReadByte()
			if err != nil {
				return 0, 0, 0, errors.New("short jpeg marker")
			}
			if b != 0xFF {
				break
			}
		}
		m := b
		switch {
		case m == 0xD8 || (m >= 0xD0 && m <= 0xD7) || m == 0x01:
			continue
		case m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC:
			var seg [7]byte
			if _, err := io.ReadFull(rd, seg[:]); err != nil {
				return 0, 0, 0, errors.New("short SOF")
			}
			h := int(binary.BigEndian.Uint16(seg[3:5]))
			w := int(binary.BigEndian.Uint16(seg[5:7]))
			return w, h, 1, nil
		case m == 0xD9 || m == 0xDA:
			return 0, 0, 0, errors.New("no SOF found")
		default:
			var lb [2]byte
			if _, err := io.ReadFull(rd, lb[:]); err != nil {
				return 0, 0, 0, errors.New("short segment")
			}
			segLen := int(binary.BigEndian.Uint16(lb[:]))
			if segLen < 2 {
				return 0, 0, 0, errors.New("bad segment length")
			}
			if _, err := io.CopyN(io.Discard, rd, int64(segLen-2)); err != nil {
				return 0, 0, 0, errors.New("bad segment length")
			}
		}
	}
	return 0, 0, 0, errors.New("no SOF found")
}

// webpDimsAt reads canvas/frame dimensions and counts ANMF chunks for
// animated WebP. An animated flag without ANMF chunks fails closed.
func webpDimsAt(f *fileReaderAt) (int, int, int, error) {
	if f.size < 30 {
		return 0, 0, 0, errors.New("short webp")
	}
	head := make([]byte, 30)
	if err := readAtFull(f, head, 0); err != nil {
		return 0, 0, 0, errors.New("short webp")
	}
	kind := string(head[12:16])
	switch kind {
	case "VP8X":
		flags := head[20]
		w := 1 + (int(head[24]) | int(head[25])<<8 | int(head[26])<<16)
		h := 1 + (int(head[27]) | int(head[28])<<8 | int(head[29])<<16)
		animated := flags&0x02 != 0
		if !animated {
			return w, h, 1, nil
		}
		// Walk RIFF chunks and count ANMF frames.
		limit := f.size
		riffSize := int64(binary.LittleEndian.Uint32(head[4:8])) + 8
		if riffSize >= 12 && riffSize < limit {
			limit = riffSize
		}
		off := int64(12)
		frames := 0
		var ch [8]byte
		for off+8 <= limit {
			if err := readAtFull(f, ch[:], off); err != nil {
				return 0, 0, 0, errors.New("truncated webp chunk")
			}
			size := int64(binary.LittleEndian.Uint32(ch[4:8]))
			if size < 0 || off+8+size > limit || off+8+size < off {
				return 0, 0, 0, errors.New("bad webp chunk length")
			}
			if string(ch[0:4]) == "ANMF" {
				frames++
			}
			next := off + 8 + size
			if size%2 != 0 {
				next++
			}
			if next <= off {
				return 0, 0, 0, errors.New("bad webp chunk advance")
			}
			off = next
		}
		if frames <= 0 {
			return 0, 0, 0, errors.New("animated webp has no ANMF frames")
		}
		return w, h, frames, nil
	case "VP8 ":
		if f.size < 26 {
			return 0, 0, 0, errors.New("short vp8")
		}
		w := int(binary.LittleEndian.Uint16(head[23:25])) & 0x3fff
		h := int(binary.LittleEndian.Uint16(head[25:27])) & 0x3fff
		return w, h, 1, nil
	case "VP8L":
		if f.size < 25 {
			return 0, 0, 0, errors.New("short vp8l")
		}
		b := head[21:25]
		w := 1 + (int(b[0]) | int(b[1]&0x3f)<<8)
		h := 1 + (int(b[1])>>6 | int(b[2])<<2 | int(b[3]&0x0f)<<10)
		return w, h, 1, nil
	}
	return 0, 0, 0, errors.New("unknown webp chunk")
}

// gifDimsAt counts image descriptors (0x2C) while streaming sub-blocks.
func gifDimsAt(f *fileReaderAt) (int, int, int, error) {
	if f.size < 14 {
		return 0, 0, 0, errors.New("short gif")
	}
	head := make([]byte, 13)
	if err := readAtFull(f, head, 0); err != nil {
		return 0, 0, 0, errors.New("short gif")
	}
	w := int(binary.LittleEndian.Uint16(head[6:8]))
	h := int(binary.LittleEndian.Uint16(head[8:10]))
	start := int64(13)
	if head[10]&0x80 != 0 {
		start += 3 << ((head[10] & 0x07) + 1)
	}
	if start >= f.size {
		return 0, 0, 0, errors.New("invalid gif block stream")
	}
	rd := bufio.NewReaderSize(io.NewSectionReader(f.r, start, f.size-start), 4096)
	first, err := rd.ReadByte()
	if err != nil || (first != 0x21 && first != 0x2C && first != 0x3B) {
		return 0, 0, 0, errors.New("invalid gif block stream")
	}
	_ = rd.UnreadByte()
	count := 0
	skipSubBlocks := func() error {
		for {
			n, err := rd.ReadByte()
			if err != nil {
				return err
			}
			if n == 0 {
				return nil
			}
			if _, err := io.CopyN(io.Discard, rd, int64(n)); err != nil {
				return err
			}
		}
	}
	for {
		b, err := rd.ReadByte()
		if err != nil {
			return w, h, max(1, count), nil
		}
		switch b {
		case 0x21:
			if _, err := rd.ReadByte(); err != nil {
				return w, h, max(1, count), nil
			}
			if err := skipSubBlocks(); err != nil {
				return w, h, max(1, count), nil
			}
		case 0x2C:
			count++
			if count > MaxFrames {
				return w, h, count, nil
			}
			var desc [9]byte
			if _, err := io.ReadFull(rd, desc[:]); err != nil {
				return w, h, max(1, count), nil
			}
			flags := desc[8]
			if flags&0x80 != 0 {
				if _, err := io.CopyN(io.Discard, rd, int64(3<<((flags&0x07)+1))); err != nil {
					return w, h, max(1, count), nil
				}
			}
			if _, err := rd.ReadByte(); err != nil { // LZW min code size
				return w, h, max(1, count), nil
			}
			if err := skipSubBlocks(); err != nil {
				return w, h, max(1, count), nil
			}
		case 0x3B:
			return w, h, max(1, count), nil
		default:
			return w, h, max(1, count), nil
		}
	}
}

type isobox struct {
	typ        string
	start, end int64
	dataStart  int64
}

func readBox(f *fileReaderAt, off, limit int64) (isobox, error) {
	var hdr [8]byte
	if err := readAtFull(f, hdr[:], off); err != nil {
		return isobox{}, errors.New("truncated iso box")
	}
	size := int64(binary.BigEndian.Uint32(hdr[0:4]))
	typ := string(hdr[4:8])
	headerLen := int64(8)
	switch size {
	case 0:
		size = limit - off
	case 1:
		var ext [8]byte
		if err := readAtFull(f, ext[:], off+8); err != nil {
			return isobox{}, errors.New("truncated iso largesize")
		}
		size = int64(binary.BigEndian.Uint64(ext[:]))
		headerLen = 16
	}
	if size < headerLen || off+size > limit || off+size < off {
		return isobox{}, errors.New("bad iso box size")
	}
	return isobox{typ: typ, start: off, end: off + size, dataStart: off + headerLen}, nil
}

var isoContainers = map[string]bool{
	"iprp": true, "ipco": true, "moov": true, "trak": true,
	"mdia": true, "minf": true, "stbl": true,
}

// heifDimsAt parses ISOBMFF ispe boxes for dimensions and stsz sample tables
// for animated sequence frame counts. Unparseable required headers fail
// closed via the returned error.
func heifDimsAt(f *fileReaderAt, brand string) (int, int, int, error) {
	var w, h int
	var maxSamples int
	var visit func(start, limit int64, depth int) error
	visit = func(start, limit int64, depth int) error {
		if depth > 12 {
			return errors.New("iso box nesting too deep")
		}
		off := start
		for off+8 <= limit {
			box, err := readBox(f, off, limit)
			if err != nil {
				return err
			}
			dataStart := box.dataStart
			if box.typ == "meta" {
				// meta is a FullBox: skip version+flags.
				dataStart += 4
				if dataStart > box.end {
					return errors.New("bad meta box")
				}
			}
			switch box.typ {
			case "meta", "iprp", "ipco", "moov", "trak", "mdia", "minf", "stbl":
				if err := visit(dataStart, box.end, depth+1); err != nil {
					return err
				}
			}
			switch box.typ {
			case "ispe":
				if box.dataStart+12 <= box.end && w == 0 && h == 0 {
					var p [12]byte
					if err := readAtFull(f, p[:], box.dataStart); err != nil {
						return errors.New("short ispe")
					}
					iw := int(binary.BigEndian.Uint32(p[4:8]))
					ih := int(binary.BigEndian.Uint32(p[8:12]))
					if iw <= 0 || ih <= 0 {
						return errors.New("invalid ispe dimensions")
					}
					w, h = iw, ih
				}
			case "stsz":
				if box.dataStart+12 <= box.end {
					var p [12]byte
					if err := readAtFull(f, p[:], box.dataStart); err != nil {
						return errors.New("short stsz")
					}
					n := int(binary.BigEndian.Uint32(p[8:12]))
					if n > maxSamples {
						maxSamples = n
					}
				}
			}
			off = box.end
		}
		return nil
	}
	if err := visit(0, f.size, 0); err != nil {
		return 0, 0, 0, err
	}
	if w <= 0 || h <= 0 {
		return 0, 0, 0, errors.New("heif missing ispe dimensions")
	}
	animatedBrand := brand == "avis" || brand == "hevs" || brand == "msf1"
	if animatedBrand && maxSamples <= 0 {
		return 0, 0, 0, errors.New("animated heif missing frame table")
	}
	frames := 1
	if maxSamples > 1 || animatedBrand {
		if maxSamples <= 0 {
			return 0, 0, 0, errors.New("invalid heif frame count")
		}
		frames = maxSamples
	}
	if frames <= 0 {
		return 0, 0, 0, errors.New("invalid heif frame count")
	}
	return w, h, frames, nil
}

// gifFrameCount is kept for tests/helpers that operate on byte slices.
func gifFrameCount(data []byte) int {
	fr := &fileReaderAt{r: bytes.NewReader(data), size: int64(len(data))}
	_, _, frames, err := gifDimsAt(fr)
	if err != nil {
		return 0
	}
	return frames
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

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

var _ = fmt.Sprintf
var _ = isoContainers
