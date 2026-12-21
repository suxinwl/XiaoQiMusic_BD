package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

const maxRemuxFLACBytes = 128 << 20 // 128 MiB safety cap for single-track lossless remux

var (
	flacCRC8Table  [256]byte
	flacCRC16Table [256]uint16

	flacSampleRateTable = [16]uint32{
		0, 88200, 176400, 192000,
		8000, 16000, 22050, 24000,
		32000, 44100, 48000, 96000,
		0, 0, 0, 0,
	}
	flacSampleSizeTable = [8]uint16{0, 8, 12, 0, 16, 20, 24, 32}
)

func init() {
	for i := 0; i < 256; i++ {
		c8 := byte(i)
		for b := 0; b < 8; b++ {
			if c8&0x80 != 0 {
				c8 = (c8 << 1) ^ 0x07
			} else {
				c8 <<= 1
			}
		}
		flacCRC8Table[i] = c8

		c16 := uint16(i) << 8
		for b := 0; b < 8; b++ {
			if c16&0x8000 != 0 {
				c16 = (c16 << 1) ^ 0x8005
			} else {
				c16 <<= 1
			}
		}
		flacCRC16Table[i] = c16
	}
}

func flacCRC8(data []byte) byte {
	var crc byte
	for _, b := range data {
		crc = flacCRC8Table[crc^b]
	}
	return crc
}

func flacCRC16(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc = (crc << 8) ^ flacCRC16Table[byte(crc>>8)^b]
	}
	return crc
}

func flacCRC16Step(crc uint16, b byte) uint16 {
	return (crc << 8) ^ flacCRC16Table[byte(crc>>8)^b]
}

type flacStreamInfo struct {
	raw           [34]byte
	minBlockSize  uint16
	maxBlockSize  uint16
	sampleRate    uint32
	channels      uint16
	bitsPerSample uint16
	totalSamples  uint64
}

type flacFrameHeader struct {
	variableBlock bool
	blockSize     uint32
	sampleRate    uint32
	channels      uint16
	codedNumber   uint64
	headerLen     int
}

type flacFrameSpan struct {
	start     int
	end       int
	blockSize uint32
}

// IsFLACPayload reports whether raw begins with the standard 4-byte "fLaC" signature.
func IsFLACPayload(raw []byte) bool {
	return len(raw) >= 42 && raw[0] == 'f' && raw[1] == 'L' && raw[2] == 'a' && raw[3] == 'C'
}

// RemuxFLACToMP4 losslessly wraps a raw FLAC bitstream into an ISOBMFF faststart .m4a
// container (ftyp + moov(fLaC/dfLa/stts/stsc/stsz/stco) + mdat) without re-encoding.
// Apple CoreAudio / iOS AVPlayer reads the ~12-16 KB front moov table directly for
// instant startup and sample-accurate seeking, eliminating Apple's ~10-12s VBR FLAC seek drift.
func RemuxFLACToMP4(raw []byte) ([]byte, error) {
	if len(raw) > maxRemuxFLACBytes {
		return nil, fmt.Errorf("flac payload too large for remux: %d bytes", len(raw))
	}
	if !IsFLACPayload(raw) {
		return nil, errors.New("not a raw FLAC stream")
	}

	info, framesStart, err := parseFLACMetadata(raw)
	if err != nil {
		return nil, err
	}
	frames, totalDecodedSamples, err := scanFLACFrames(raw, framesStart, info)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 || totalDecodedSamples == 0 {
		return nil, errors.New("no valid FLAC frames found")
	}
	// If STREAMINFO declared totalSamples, require decoded frame sum to match closely
	// so corrupt/truncated payloads safely fall back to raw stream proxy.
	if info.totalSamples > 0 && totalDecodedSamples != info.totalSamples {
		return nil, fmt.Errorf("flac sample sum mismatch: decoded=%d declared=%d", totalDecodedSamples, info.totalSamples)
	}

	return buildFLACMP4(raw, info, frames, totalDecodedSamples)
}

func parseFLACMetadata(raw []byte) (flacStreamInfo, int, error) {
	var info flacStreamInfo
	hasStreamInfo := false
	pos := 4
	for pos+4 <= len(raw) {
		hdr := raw[pos]
		isLast := (hdr & 0x80) != 0
		blockType := hdr & 0x7F
		blockLen := int(raw[pos+1])<<16 | int(raw[pos+2])<<8 | int(raw[pos+3])
		pos += 4
		if blockType == 127 || pos+blockLen > len(raw) {
			return info, 0, errors.New("invalid FLAC metadata block")
		}
		if blockType == 0 {
			if blockLen != 34 {
				return info, 0, fmt.Errorf("unexpected STREAMINFO length %d", blockLen)
			}
			sb := raw[pos : pos+34]
			copy(info.raw[:], sb)
			info.minBlockSize = binary.BigEndian.Uint16(sb[0:2])
			info.maxBlockSize = binary.BigEndian.Uint16(sb[2:4])
			info.sampleRate = uint32(sb[10])<<12 | uint32(sb[11])<<4 | uint32(sb[12]>>4)
			info.channels = uint16((sb[12]>>1)&0x07) + 1
			info.bitsPerSample = uint16(((sb[12]&0x01)<<4)|(sb[13]>>4)) + 1
			info.totalSamples = uint64(sb[13]&0x0F)<<32 | uint64(binary.BigEndian.Uint32(sb[14:18]))
			hasStreamInfo = true
		}
		pos += blockLen
		if isLast {
			break
		}
	}
	if !hasStreamInfo || info.sampleRate == 0 || info.channels == 0 || info.channels > 8 {
		return info, 0, errors.New("missing or invalid FLAC STREAMINFO")
	}
	if pos >= len(raw) {
		return info, 0, errors.New("FLAC stream contains no audio frames")
	}
	return info, pos, nil
}

func decodeFLACUTF8Number(data []byte, pos int) (uint64, int, bool) {
	if pos >= len(data) {
		return 0, 0, false
	}
	first := data[pos]
	if first&0x80 == 0 {
		return uint64(first), 1, true
	}
	var count int
	var val uint64
	switch {
	case first&0xE0 == 0xC0:
		count = 2
		val = uint64(first & 0x1F)
	case first&0xF0 == 0xE0:
		count = 3
		val = uint64(first & 0x0F)
	case first&0xF8 == 0xF0:
		count = 4
		val = uint64(first & 0x07)
	case first&0xFC == 0xF8:
		count = 5
		val = uint64(first & 0x03)
	case first&0xFE == 0xFC:
		count = 6
		val = uint64(first & 0x01)
	case first == 0xFE:
		count = 7
		val = 0
	default:
		return 0, 0, false
	}
	if pos+count > len(data) {
		return 0, 0, false
	}
	for i := 1; i < count; i++ {
		c := data[pos+i]
		if c&0xC0 != 0x80 {
			return 0, 0, false
		}
		val = (val << 6) | uint64(c&0x3F)
	}
	return val, count, true
}

func parseFLACFrameHeader(raw []byte, pos int, info flacStreamInfo) (flacFrameHeader, bool) {
	var h flacFrameHeader
	if pos+6 > len(raw) {
		return h, false
	}
	// 14-bit sync code 0x3FFE + 1 reserved 0 bit => 0xFF, 0xF8 or 0xF9.
	if raw[pos] != 0xFF || (raw[pos+1]&0xFE) != 0xF8 {
		return h, false
	}
	h.variableBlock = (raw[pos+1] & 0x01) != 0
	bsCode := (raw[pos+2] >> 4) & 0x0F
	srCode := raw[pos+2] & 0x0F
	chCode := (raw[pos+3] >> 4) & 0x0F
	ssCode := (raw[pos+3] >> 1) & 0x07
	if bsCode == 0 || srCode == 0x0F || chCode >= 11 || ssCode == 3 || (raw[pos+3]&0x01) != 0 {
		return h, false
	}
	if chCode < 8 {
		h.channels = uint16(chCode) + 1
	} else {
		h.channels = 2
	}
	if h.channels != info.channels {
		return h, false
	}
	if ssCode != 0 {
		bps := flacSampleSizeTable[ssCode]
		if bps == 0 || bps != info.bitsPerSample {
			return h, false
		}
	}

	p := pos + 4
	num, numLen, ok := decodeFLACUTF8Number(raw, p)
	if !ok {
		return h, false
	}
	h.codedNumber = num
	p += numLen

	switch {
	case bsCode == 1:
		h.blockSize = 192
	case bsCode >= 2 && bsCode <= 5:
		h.blockSize = 576 << (bsCode - 2)
	case bsCode == 6:
		if p >= len(raw) {
			return h, false
		}
		h.blockSize = uint32(raw[p]) + 1
		p++
	case bsCode == 7:
		if p+2 > len(raw) {
			return h, false
		}
		h.blockSize = uint32(binary.BigEndian.Uint16(raw[p:p+2])) + 1
		p += 2
	default: // 8..15
		h.blockSize = 256 << (bsCode - 8)
	}

	switch {
	case srCode == 0:
		h.sampleRate = info.sampleRate
	case srCode >= 1 && srCode <= 11:
		h.sampleRate = flacSampleRateTable[srCode]
	case srCode == 12:
		if p >= len(raw) {
			return h, false
		}
		h.sampleRate = uint32(raw[p]) * 1000
		p++
	case srCode == 13:
		if p+2 > len(raw) {
			return h, false
		}
		h.sampleRate = uint32(binary.BigEndian.Uint16(raw[p : p+2]))
		p += 2
	case srCode == 14:
		if p+2 > len(raw) {
			return h, false
		}
		h.sampleRate = uint32(binary.BigEndian.Uint16(raw[p:p+2])) * 10
		p += 2
	}
	if h.sampleRate != info.sampleRate {
		return h, false
	}
	if p >= len(raw) {
		return h, false
	}
	if flacCRC8(raw[pos:p]) != raw[p] {
		return h, false
	}
	h.headerLen = (p + 1) - pos
	return h, true
}

func scanFLACFrames(raw []byte, framesStart int, info flacStreamInfo) ([]flacFrameSpan, uint64, error) {
	curHdr, ok := parseFLACFrameHeader(raw, framesStart, info)
	if !ok {
		return nil, 0, errors.New("invalid initial FLAC frame header")
	}

	estFrames := 256
	if info.totalSamples > 0 && curHdr.blockSize > 0 {
		estFrames = int(info.totalSamples/uint64(curHdr.blockSize)) + 4
	}
	frames := make([]flacFrameSpan, 0, estFrames)

	pos := framesStart
	var frameIdx uint64
	var samplePos uint64

	for {
		minEnd := pos + curHdr.headerLen + 2
		if minEnd > len(raw) {
			return nil, 0, errors.New("truncated FLAC frame")
		}

		// Check if this frame is already the declared final frame.
		isDeclaredLast := info.totalSamples > 0 && samplePos+uint64(curHdr.blockSize) == info.totalSamples
		if !isDeclaredLast {
			// Scan forward in a single incremental CRC-16 pass to locate the exact next frame boundary.
			crc := flacCRC16(raw[pos : minEnd-2])
			foundNext := false
			var nextHdr flacFrameHeader
			nextPos := 0

			for k := minEnd; k+6 <= len(raw); k++ {
				if raw[k] == 0xFF && (raw[k+1]&0xFE) == 0xF8 {
					gotCRC := binary.BigEndian.Uint16(raw[k-2 : k])
					if gotCRC == crc {
						if cand, valid := parseFLACFrameHeader(raw, k, info); valid {
							seqOK := (!cand.variableBlock && cand.codedNumber == frameIdx+1) ||
								(cand.variableBlock && cand.codedNumber == samplePos+uint64(curHdr.blockSize))
							if seqOK {
								foundNext = true
								nextHdr = cand
								nextPos = k
								break
							}
						}
					}
				}
				crc = flacCRC16Step(crc, raw[k-2])
			}

			if foundNext {
				frames = append(frames, flacFrameSpan{
					start:     pos,
					end:       nextPos,
					blockSize: curHdr.blockSize,
				})
				samplePos += uint64(curHdr.blockSize)
				frameIdx++
				pos = nextPos
				curHdr = nextHdr
				continue
			}
		}

		// Final frame: exact CRC-16 match at EOF, or strip non-FLAC trailing watermark/ID3v1 bytes.
		lastEnd, ok := findLastFLACFrameEnd(raw, pos, minEnd)
		if !ok {
			return nil, 0, errors.New("failed to verify final FLAC frame CRC-16")
		}
		frames = append(frames, flacFrameSpan{
			start:     pos,
			end:       lastEnd,
			blockSize: curHdr.blockSize,
		})
		samplePos += uint64(curHdr.blockSize)
		break
	}

	return frames, samplePos, nil
}

func findLastFLACFrameEnd(raw []byte, pos, minEnd int) (int, bool) {
	if len(raw) < minEnd {
		return 0, false
	}
	// Fast path: standard FLAC ending cleanly at EOF.
	if flacCRC16(raw[pos:len(raw)-2]) == binary.BigEndian.Uint16(raw[len(raw)-2:]) {
		return len(raw), true
	}
	// Single incremental pass over the last frame to locate the rightmost valid CRC-16 boundary
	// (handles trailing watermarks such as Kugou's 30-byte footer or ID3v1 tags).
	crc := flacCRC16(raw[pos : minEnd-2])
	bestNear := 0
	bestAny := 0
	nearThreshold := len(raw) - 4096
	if nearThreshold < minEnd {
		nearThreshold = minEnd
	}
	for k := minEnd; k <= len(raw); k++ {
		if binary.BigEndian.Uint16(raw[k-2:k]) == crc {
			bestAny = k
			if k >= nearThreshold {
				bestNear = k
			}
		}
		if k < len(raw) {
			crc = flacCRC16Step(crc, raw[k-2])
		}
	}
	if bestNear > 0 {
		return bestNear, true
	}
	if bestAny > 0 && len(raw)-bestAny <= 65536 {
		return bestAny, true
	}
	return 0, false
}

func buildFLACMP4(raw []byte, info flacStreamInfo, frames []flacFrameSpan, totalSamples uint64) ([]byte, error) {
	const framesPerChunk = 16

	var mdatPayloadLen int64
	for _, f := range frames {
		mdatPayloadLen += int64(f.end - f.start)
	}
	if mdatPayloadLen <= 0 || mdatPayloadLen > 0x7FFFFFF0 {
		return nil, fmt.Errorf("unsupported mdat size: %d", mdatPayloadLen)
	}

	ftyp := makeMP4Box("ftyp", func(b *bytes.Buffer) {
		b.WriteString("M4A ")
		_ = binary.Write(b, binary.BigEndian, uint32(0))
		b.WriteString("M4A ")
		b.WriteString("mp42")
		b.WriteString("isom")
		b.WriteString("iso2")
	})

	numChunks := (len(frames) + framesPerChunk - 1) / framesPerChunk
	chunkRelOffsets := make([]uint64, numChunks)
	var rel uint64
	for i, f := range frames {
		if i%framesPerChunk == 0 {
			chunkRelOffsets[i/framesPerChunk] = rel
		}
		rel += uint64(f.end - f.start)
	}

	// Pass 1: measure exact moov size with placeholder chunk offsets.
	placeholderOffsets := make([]uint32, numChunks)
	moovMeasure := buildFLACMoov(info, frames, totalSamples, framesPerChunk, placeholderOffsets)
	mdatDataOffset := uint64(len(ftyp)) + uint64(len(moovMeasure)) + 8
	if mdatDataOffset+uint64(mdatPayloadLen) >= 0xFFFFFFFF {
		return nil, errors.New("remuxed mp4 exceeds 32-bit stco limit")
	}

	realOffsets := make([]uint32, numChunks)
	for c, rOff := range chunkRelOffsets {
		realOffsets[c] = uint32(mdatDataOffset + rOff)
	}
	moov := buildFLACMoov(info, frames, totalSamples, framesPerChunk, realOffsets)
	if len(moov) != len(moovMeasure) {
		return nil, errors.New("internal moov size mismatch")
	}

	totalOut := len(ftyp) + len(moov) + 8 + int(mdatPayloadLen)
	out := make([]byte, 0, totalOut)
	out = append(out, ftyp...)
	out = append(out, moov...)

	var mdatHdr [8]byte
	binary.BigEndian.PutUint32(mdatHdr[0:4], uint32(8+mdatPayloadLen))
	copy(mdatHdr[4:8], "mdat")
	out = append(out, mdatHdr[:]...)
	for _, f := range frames {
		out = append(out, raw[f.start:f.end]...)
	}
	return out, nil
}

func buildFLACMoov(info flacStreamInfo, frames []flacFrameSpan, totalSamples uint64, framesPerChunk int, chunkOffsets []uint32) []byte {
	unityMatrix := [9]uint32{0x00010000, 0, 0, 0, 0x00010000, 0, 0, 0, 0x40000000}

	mvhd := makeMP4FullBox("mvhd", 1, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint64(0)) // creation_time
		_ = binary.Write(b, binary.BigEndian, uint64(0)) // modification_time
		_ = binary.Write(b, binary.BigEndian, info.sampleRate)
		_ = binary.Write(b, binary.BigEndian, totalSamples)
		_ = binary.Write(b, binary.BigEndian, uint32(0x00010000)) // rate 1.0
		_ = binary.Write(b, binary.BigEndian, uint16(0x0100))     // volume 1.0
		b.Write(make([]byte, 10))                                 // reserved
		for _, m := range unityMatrix {
			_ = binary.Write(b, binary.BigEndian, m)
		}
		b.Write(make([]byte, 24))                        // pre_defined
		_ = binary.Write(b, binary.BigEndian, uint32(2)) // next_track_ID
	})

	tkhd := makeMP4FullBox("tkhd", 1, 3, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint64(0)) // creation_time
		_ = binary.Write(b, binary.BigEndian, uint64(0)) // modification_time
		_ = binary.Write(b, binary.BigEndian, uint32(1)) // track_ID
		_ = binary.Write(b, binary.BigEndian, uint32(0)) // reserved
		_ = binary.Write(b, binary.BigEndian, totalSamples)
		b.Write(make([]byte, 8))                              // reserved
		_ = binary.Write(b, binary.BigEndian, uint16(0))      // layer
		_ = binary.Write(b, binary.BigEndian, uint16(1))      // alternate_group
		_ = binary.Write(b, binary.BigEndian, uint16(0x0100)) // volume 1.0
		_ = binary.Write(b, binary.BigEndian, uint16(0))      // reserved
		for _, m := range unityMatrix {
			_ = binary.Write(b, binary.BigEndian, m)
		}
		_ = binary.Write(b, binary.BigEndian, uint32(0)) // width
		_ = binary.Write(b, binary.BigEndian, uint32(0)) // height
	})

	mdhd := makeMP4FullBox("mdhd", 1, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint64(0)) // creation_time
		_ = binary.Write(b, binary.BigEndian, uint64(0)) // modification_time
		_ = binary.Write(b, binary.BigEndian, info.sampleRate)
		_ = binary.Write(b, binary.BigEndian, totalSamples)
		_ = binary.Write(b, binary.BigEndian, uint16(0x55C4)) // "und"
		_ = binary.Write(b, binary.BigEndian, uint16(0))
	})

	hdlr := makeMP4FullBox("hdlr", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(0)) // pre_defined
		b.WriteString("soun")
		b.Write(make([]byte, 12)) // reserved
		b.WriteString("SoundHandler\x00")
	})

	smhd := makeMP4FullBox("smhd", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint16(0)) // balance
		_ = binary.Write(b, binary.BigEndian, uint16(0)) // reserved
	})

	urlBox := makeMP4FullBox("url ", 0, 1, func(b *bytes.Buffer) {})
	dref := makeMP4FullBox("dref", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(1))
		b.Write(urlBox)
	})
	dinf := makeMP4Box("dinf", func(b *bytes.Buffer) {
		b.Write(dref)
	})

	dfla := makeMP4FullBox("dfLa", 0, 0, func(b *bytes.Buffer) {
		// Single STREAMINFO metadata block with last-metadata-block flag (0x80) and 24-bit length 34.
		b.Write([]byte{0x80, 0x00, 0x00, 34})
		b.Write(info.raw[:])
	})

	flacEntry := makeMP4Box("fLaC", func(b *bytes.Buffer) {
		b.Write(make([]byte, 6))                         // reserved
		_ = binary.Write(b, binary.BigEndian, uint16(1)) // data_reference_index
		b.Write(make([]byte, 8))                         // reserved
		_ = binary.Write(b, binary.BigEndian, info.channels)
		_ = binary.Write(b, binary.BigEndian, info.bitsPerSample)
		_ = binary.Write(b, binary.BigEndian, uint16(0)) // pre_defined
		_ = binary.Write(b, binary.BigEndian, uint16(0)) // reserved
		var srFixed uint32
		if info.sampleRate <= 65535 {
			srFixed = info.sampleRate << 16
		}
		_ = binary.Write(b, binary.BigEndian, srFixed)
		b.Write(dfla)
	})

	stsd := makeMP4FullBox("stsd", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(1))
		b.Write(flacEntry)
	})

	// Run-length encode frame durations into stts.
	type sttsRun struct {
		count uint32
		delta uint32
	}
	runs := make([]sttsRun, 0, 4)
	for _, f := range frames {
		if len(runs) > 0 && runs[len(runs)-1].delta == f.blockSize {
			runs[len(runs)-1].count++
		} else {
			runs = append(runs, sttsRun{count: 1, delta: f.blockSize})
		}
	}
	stts := makeMP4FullBox("stts", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(len(runs)))
		for _, r := range runs {
			_ = binary.Write(b, binary.BigEndian, r.count)
			_ = binary.Write(b, binary.BigEndian, r.delta)
		}
	})

	type stscEntry struct {
		firstChunk      uint32
		samplesPerChunk uint32
		descIdx         uint32
	}
	numChunks := len(chunkOffsets)
	rem := len(frames) % framesPerChunk
	var stscEntries []stscEntry
	if numChunks == 1 {
		stscEntries = []stscEntry{{firstChunk: 1, samplesPerChunk: uint32(len(frames)), descIdx: 1}}
	} else if rem == 0 {
		stscEntries = []stscEntry{{firstChunk: 1, samplesPerChunk: uint32(framesPerChunk), descIdx: 1}}
	} else {
		stscEntries = []stscEntry{
			{firstChunk: 1, samplesPerChunk: uint32(framesPerChunk), descIdx: 1},
			{firstChunk: uint32(numChunks), samplesPerChunk: uint32(rem), descIdx: 1},
		}
	}
	stsc := makeMP4FullBox("stsc", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(len(stscEntries)))
		for _, e := range stscEntries {
			_ = binary.Write(b, binary.BigEndian, e.firstChunk)
			_ = binary.Write(b, binary.BigEndian, e.samplesPerChunk)
			_ = binary.Write(b, binary.BigEndian, e.descIdx)
		}
	})

	stsz := makeMP4FullBox("stsz", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(0)) // variable sample size
		_ = binary.Write(b, binary.BigEndian, uint32(len(frames)))
		for _, f := range frames {
			_ = binary.Write(b, binary.BigEndian, uint32(f.end-f.start))
		}
	})

	stco := makeMP4FullBox("stco", 0, 0, func(b *bytes.Buffer) {
		_ = binary.Write(b, binary.BigEndian, uint32(len(chunkOffsets)))
		for _, off := range chunkOffsets {
			_ = binary.Write(b, binary.BigEndian, off)
		}
	})

	stbl := makeMP4Box("stbl", func(b *bytes.Buffer) {
		b.Write(stsd)
		b.Write(stts)
		b.Write(stsc)
		b.Write(stsz)
		b.Write(stco)
	})

	minf := makeMP4Box("minf", func(b *bytes.Buffer) {
		b.Write(smhd)
		b.Write(dinf)
		b.Write(stbl)
	})

	mdia := makeMP4Box("mdia", func(b *bytes.Buffer) {
		b.Write(mdhd)
		b.Write(hdlr)
		b.Write(minf)
	})

	trak := makeMP4Box("trak", func(b *bytes.Buffer) {
		b.Write(tkhd)
		b.Write(mdia)
	})

	return makeMP4Box("moov", func(b *bytes.Buffer) {
		b.Write(mvhd)
		b.Write(trak)
	})
}

func makeMP4Box(boxType string, writeBody func(*bytes.Buffer)) []byte {
	var body bytes.Buffer
	writeBody(&body)
	var out bytes.Buffer
	out.Grow(8 + body.Len())
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.WriteString(boxType)
	out.Write(body.Bytes())
	return out.Bytes()
}

func makeMP4FullBox(boxType string, version byte, flags uint32, writeBody func(*bytes.Buffer)) []byte {
	return makeMP4Box(boxType, func(b *bytes.Buffer) {
		b.WriteByte(version)
		b.WriteByte(byte(flags >> 16))
		b.WriteByte(byte(flags >> 8))
		b.WriteByte(byte(flags))
		writeBody(b)
	})
}
