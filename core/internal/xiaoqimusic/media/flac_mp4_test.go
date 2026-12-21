package media

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func buildSyntheticFLAC(frameCount int, lastBlockSize uint32, trailingWatermark []byte) ([]byte, [][]byte) {
	const (
		sampleRate    = 44100
		channels      = 2
		bitsPerSample = 16
		stdBlock      = 4096
	)
	totalSamples := uint64(frameCount-1)*stdBlock + uint64(lastBlockSize)

	var out bytes.Buffer
	out.WriteString("fLaC")
	// STREAMINFO block (isLast=1, type=0, len=34)
	out.Write([]byte{0x80, 0x00, 0x00, 34})
	var si [34]byte
	binary.BigEndian.PutUint16(si[0:2], stdBlock)
	binary.BigEndian.PutUint16(si[2:4], stdBlock)
	// sampleRate(20b) | (channels-1)(3b) | (bps-1)(5b) | totalSamples(36b)
	si[10] = byte((sampleRate >> 12) & 0xFF)
	si[11] = byte((sampleRate >> 4) & 0xFF)
	si[12] = byte((sampleRate&0x0F)<<4) | byte((channels-1)<<1) | byte(((bitsPerSample-1)>>4)&0x01)
	si[13] = byte(((bitsPerSample - 1) & 0x0F) << 4) | byte((totalSamples>>32)&0x0F)
	binary.BigEndian.PutUint32(si[14:18], uint32(totalSamples&0xFFFFFFFF))
	out.Write(si[:])

	frames := make([][]byte, 0, frameCount)
	for i := 0; i < frameCount; i++ {
		bs := uint32(stdBlock)
		bsCode := byte(0x0C) // 256 << (12-8) = 4096
		var extraBS []byte
		if i == frameCount-1 && lastBlockSize != stdBlock {
			bs = lastBlockSize
			bsCode = 0x07 // 16-bit (blockSize - 1)
			extraBS = make([]byte, 2)
			binary.BigEndian.PutUint16(extraBS, uint16(bs-1))
		}
		var fb bytes.Buffer
		fb.WriteByte(0xFF)
		fb.WriteByte(0xF8) // fixed blocksize
		fb.WriteByte((bsCode << 4) | 0x09) // 44.1kHz
		fb.WriteByte((0x01 << 4) | (0x04 << 1)) // 2ch, 16bit
		// UTF-8 coded frame index
		fb.Write(encodeFLACUTF8(uint64(i)))
		if len(extraBS) > 0 {
			fb.Write(extraBS)
		}
		hdrBytes := fb.Bytes()
		fb.WriteByte(flacCRC8(hdrBytes))
		// Deterministic subframe payload (intentionally include 0xFF 0xF8 bytes to verify false-sync immunity)
		payload := []byte{0x02, byte(i), 0xFF, 0xF8, 0x11, 0x22, 0x33, byte(i ^ 0x5A)}
		fb.Write(payload)
		crc16 := flacCRC16(fb.Bytes())
		_ = binary.Write(&fb, binary.BigEndian, crc16)

		frameBytes := append([]byte(nil), fb.Bytes()...)
		frames = append(frames, frameBytes)
		out.Write(frameBytes)
	}
	if len(trailingWatermark) > 0 {
		out.Write(trailingWatermark)
	}
	return out.Bytes(), frames
}

func encodeFLACUTF8(v uint64) []byte {
	if v < 0x80 {
		return []byte{byte(v)}
	}
	if v < 0x800 {
		return []byte{byte(0xC0 | (v >> 6)), byte(0x80 | (v & 0x3F))}
	}
	return []byte{byte(0xE0 | (v >> 12)), byte(0x80 | ((v >> 6) & 0x3F)), byte(0x80 | (v & 0x3F))}
}

func TestRemuxFLACToMP4FaststartAndWatermarkTrim(t *testing.T) {
	watermark := bytes.Repeat([]byte("KUGOU_WM_30B"), 3)[:30]
	rawFLAC, origFrames := buildSyntheticFLAC(20, 1596, watermark)

	m4a, err := RemuxFLACToMP4(rawFLAC)
	if err != nil {
		t.Fatalf("RemuxFLACToMP4 failed: %v", err)
	}

	// Verify top-level faststart atom order: ftyp -> moov -> mdat.
	var atoms []string
	var moovOffset, mdatOffset, mdatSize int
	pos := 0
	for pos+8 <= len(m4a) {
		sz := int(binary.BigEndian.Uint32(m4a[pos : pos+4]))
		typ := string(m4a[pos+4 : pos+8])
		if sz < 8 || pos+sz > len(m4a) {
			t.Fatalf("invalid mp4 atom %q size=%d at %d (total=%d)", typ, sz, pos, len(m4a))
		}
		atoms = append(atoms, typ)
		if typ == "moov" {
			moovOffset = pos
		}
		if typ == "mdat" {
			mdatOffset = pos
			mdatSize = sz
		}
		pos += sz
	}
	if pos != len(m4a) {
		t.Fatalf("trailing bytes after top-level atoms: pos=%d len=%d", pos, len(m4a))
	}
	if len(atoms) != 3 || atoms[0] != "ftyp" || atoms[1] != "moov" || atoms[2] != "mdat" {
		t.Fatalf("expected faststart [ftyp moov mdat], got %v", atoms)
	}
	if moovOffset >= mdatOffset {
		t.Fatalf("moov (%d) must precede mdat (%d)", moovOffset, mdatOffset)
	}

	// Verify fLaC and dfLa exist inside moov.
	moovBytes := m4a[moovOffset:mdatOffset]
	if !bytes.Contains(moovBytes, []byte("fLaC")) || !bytes.Contains(moovBytes, []byte("dfLa")) {
		t.Fatalf("moov missing fLaC/dfLa boxes")
	}

	// Verify mdat payload is bit-exact concatenation of all 20 original FLAC frames (watermark stripped).
	var expectedMdat bytes.Buffer
	for _, f := range origFrames {
		expectedMdat.Write(f)
	}
	gotMdat := m4a[mdatOffset+8 : mdatOffset+mdatSize]
	if !bytes.Equal(gotMdat, expectedMdat.Bytes()) {
		t.Fatalf("mdat payload mismatch: got %d bytes, want %d bytes", len(gotMdat), expectedMdat.Len())
	}

	// Verify stco chunk offsets point strictly into mdat frames (2 chunks: 16 frames + 4 frames).
	stcoIdx := bytes.Index(moovBytes, []byte("stco"))
	if stcoIdx < 4 {
		t.Fatal("stco box not found in moov")
	}
	chunkCount := binary.BigEndian.Uint32(moovBytes[stcoIdx+8 : stcoIdx+12])
	if chunkCount != 2 {
		t.Fatalf("expected 2 chunks for 20 frames (16+4), got %d", chunkCount)
	}
	chunk0Off := int(binary.BigEndian.Uint32(moovBytes[stcoIdx+12 : stcoIdx+16]))
	chunk1Off := int(binary.BigEndian.Uint32(moovBytes[stcoIdx+16 : stcoIdx+20]))
	if chunk0Off != mdatOffset+8 {
		t.Fatalf("chunk0 offset mismatch: got %d want %d", chunk0Off, mdatOffset+8)
	}
	var first16Len int
	for i := 0; i < 16; i++ {
		first16Len += len(origFrames[i])
	}
	if chunk1Off != mdatOffset+8+first16Len {
		t.Fatalf("chunk1 offset mismatch: got %d want %d", chunk1Off, mdatOffset+8+first16Len)
	}
	if !bytes.Equal(m4a[chunk1Off:chunk1Off+len(origFrames[16])], origFrames[16]) {
		t.Fatal("chunk1 offset does not align with frame 16")
	}
}

func TestRepairAudioMIMEAndAppleStreamProxy(t *testing.T) {
	// NetEase / Kuwo CDN misreporting audio/mpeg on .flac must be repaired to audio/flac.
	if got := repairAudioMIME("audio/mpeg; charset=UTF-8", "/music/media/stream/audio.flac", ""); got != "audio/flac" {
		t.Fatalf("expected audio/flac for .flac with broken audio/mpeg header, got %q", got)
	}
	if got := repairAudioMIME("audio/mpeg; charset=UTF-8", "/song.mp3", ""); got != "audio/mpeg" {
		t.Fatalf("expected audio/mpeg for .mp3, got %q", got)
	}

	rawFLAC, _ := buildSyntheticFLAC(18, 2048, nil)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg; charset=UTF-8") // Simulate NetEase broken FLAC MIME
		http.ServeContent(w, r, "song.flac", time.Unix(1700000000, 0), bytes.NewReader(rawFLAC))
	}))
	defer upstream.Close()

	signer := NewTokenSigner("apple-flac-test-secret")
	pool := NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)
	cm := NewCacheManager(pool, t.TempDir(), 64)
	sp := NewStreamProxy(pool, signer, cm)

	tk, err := signer.Sign(CapabilityClaims{
		Kind:     "stream",
		URL:      upstream.URL + "/track.flac",
		Source:   "wy",
		TrackID:  "999",
		Quality:  "flac",
		Filename: "泡沫.flac",
	}, time.Minute)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	// 1. AppleCoreMedia client automatically gets faststart FLAC-in-MP4 with HTTP 206 Range.
	reqIOS := httptest.NewRequest(http.MethodGet, "/music/media/stream/audio.flac?tk="+tk, nil)
	reqIOS.Header.Set("User-Agent", "AppleCoreMedia/1.0.0.22A3354 (iPhone; U; CPU OS 18_0 like Mac OS X)")
	reqIOS.Header.Set("Range", "bytes=0-31")
	recIOS := httptest.NewRecorder()
	sp.ServeStream(recIOS, reqIOS, "stream", true)

	if recIOS.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 for iOS FLAC-in-MP4, got %d body=%s", recIOS.Code, recIOS.Body.String())
	}
	if recIOS.Header().Get("Content-Type") != "audio/mp4" {
		t.Fatalf("expected audio/mp4 for iOS FLAC-in-MP4, got %q", recIOS.Header().Get("Content-Type"))
	}
	if recIOS.Header().Get("X-Suxin-Container") != "flac-mp4" {
		t.Fatalf("expected X-Suxin-Container=flac-mp4, got %q", recIOS.Header().Get("X-Suxin-Container"))
	}
	if !bytes.Contains(recIOS.Body.Bytes(), []byte("ftypM4A ")) {
		t.Fatalf("expected ftypM4A header in iOS response, got %x", recIOS.Body.Bytes())
	}

	// 2. Android client still receives raw audio/flac (with repaired MIME, not audio/mpeg).
	reqAnd := httptest.NewRequest(http.MethodGet, "/music/media/stream/audio.flac?tk="+tk, nil)
	reqAnd.Header.Set("User-Agent", "Dalvik/2.1.0 (Linux; U; Android 14)")
	reqAnd.Header.Set("Range", "bytes=0-15")
	recAnd := httptest.NewRecorder()
	sp.ServeStream(recAnd, reqAnd, "stream", false)

	if recAnd.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 for Android FLAC, got %d", recAnd.Code)
	}
	if recAnd.Header().Get("Content-Type") != "audio/flac" {
		t.Fatalf("expected repaired audio/flac for Android, got %q", recAnd.Header().Get("Content-Type"))
	}
	if !bytes.HasPrefix(recAnd.Body.Bytes(), []byte("fLaC")) {
		t.Fatalf("expected raw fLaC bytes for Android, got %x", recAnd.Body.Bytes())
	}
}
