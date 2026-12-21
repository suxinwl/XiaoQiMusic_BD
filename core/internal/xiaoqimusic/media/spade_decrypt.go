package media

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/bits"
	"strings"
)

const (
	mp4MaxSamples   = 200000
	mp4MaxChunks    = 200000
	mp4MaxStscEntry = 20000
)

var (
	mp4EncryptedBoxTypes = map[string]bool{
		"senc": true, "saio": true, "saiz": true, "sinf": true,
		"schi": true, "tenc": true, "schm": true, "frma": true,
	}
	mp4ContainerBoxTypes = map[string]bool{
		"moov": true, "trak": true, "mdia": true, "minf": true, "stbl": true, "stsd": true,
	}
)

func decodeBase36Byte(b byte) int {
	if b >= '0' && b <= '9' {
		return int(b - '0')
	}
	if b >= 'a' && b <= 'z' {
		return int(b-'a') + 10
	}
	if b >= 'A' && b <= 'Z' {
		return int(b-'A') + 10
	}
	return 0xFF
}

func decryptSpadeInner(spadeKey []byte) []byte {
	result := make([]byte, len(spadeKey))
	buf := make([]byte, 2+len(spadeKey))
	buf[0] = 0xFA
	buf[1] = 0x55
	copy(buf[2:], spadeKey)
	for i := 0; i < len(spadeKey); i++ {
		val := int(spadeKey[i]^buf[i]) - bits.OnesCount(uint(i)) - 21
		for val < 0 {
			val += 0xFF
		}
		result[i] = byte(val)
	}
	return result
}

// DecryptSpadeA decodes Soda Music's base64-encoded spade_a PlayAuth key into a 32-char lowercase hex AES-128 key.
func DecryptSpadeA(spadeA string) (string, error) {
	trimmed := strings.TrimSpace(spadeA)
	if trimmed == "" {
		return "", errors.New("spade_a 不能为空")
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(trimmed)
		if err != nil {
			return "", fmt.Errorf("spade_a base64 解码失败: %w", err)
		}
	}
	if len(raw) < 3 {
		return "", errors.New("spade_a 长度无效")
	}
	paddingLen := int(raw[0]^raw[1]^raw[2]) - 48
	if paddingLen < 0 || len(raw) < paddingLen+2 {
		return "", errors.New("spade_a 填充长度无效")
	}
	inner := raw[1 : len(raw)-paddingLen]
	decoded := decryptSpadeInner(inner)
	if len(decoded) == 0 {
		return "", errors.New("spade_a 内层解码为空")
	}
	skipBytes := decodeBase36Byte(decoded[0])
	msgLen := len(raw) - paddingLen - 2
	endIdx := 1 + msgLen - skipBytes
	if endIdx < 1 || endIdx > len(decoded) {
		return "", errors.New("spade_a 密钥边界无效")
	}
	hexKey := strings.ToLower(strings.TrimSpace(string(decoded[1:endIdx])))
	if !IsValidAES128HexKey(hexKey) {
		return "", errors.New("spade_a 解出的 AES-128 密钥格式无效")
	}
	return hexKey, nil
}

// IsValidAES128HexKey checks whether s is a 32-character hexadecimal AES-128 key.
func IsValidAES128HexKey(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 32 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type mp4Box struct {
	offset int
	size   int
	typ    string
	data   []byte
}

func findMP4Box(fileData []byte, boxType string, start, end int) *mp4Box {
	if end <= 0 || end > len(fileData) {
		end = len(fileData)
	}
	pos := start
	for pos+8 <= end {
		sz := int(binary.BigEndian.Uint32(fileData[pos : pos+4]))
		if sz < 8 || sz > end-pos {
			break
		}
		typ := string(fileData[pos+4 : pos+8])
		if typ == boxType {
			return &mp4Box{
				offset: pos,
				size:   sz,
				typ:    typ,
				data:   fileData[pos+8 : pos+sz],
			}
		}
		pos += sz
	}
	return nil
}

type stscEntry struct {
	firstChunk      uint32
	samplesPerChunk uint32
	id              uint32
}

func parseMP4Stsz(data []byte) ([]uint32, error) {
	if len(data) < 12 {
		return nil, errors.New("stsz box 长度不足")
	}
	sampleSize := binary.BigEndian.Uint32(data[4:8])
	sampleCount := binary.BigEndian.Uint32(data[8:12])
	if sampleCount > mp4MaxSamples {
		return nil, errors.New("音频样本数量超过限制")
	}
	out := make([]uint32, sampleCount)
	if sampleSize != 0 {
		for i := range out {
			out[i] = sampleSize
		}
		return out, nil
	}
	if int(12+sampleCount*4) > len(data) {
		return nil, errors.New("stsz 样本数据不完整")
	}
	for i := uint32(0); i < sampleCount; i++ {
		off := 12 + int(i)*4
		out[i] = binary.BigEndian.Uint32(data[off : off+4])
	}
	return out, nil
}

func parseMP4Stsc(data []byte) ([]stscEntry, error) {
	if len(data) < 8 {
		return nil, errors.New("stsc box 长度不足")
	}
	count := binary.BigEndian.Uint32(data[4:8])
	if count > mp4MaxStscEntry {
		return nil, errors.New("stsc entry 数量超过限制")
	}
	if int(8+count*12) > len(data) {
		return nil, errors.New("stsc 数据不完整")
	}
	out := make([]stscEntry, count)
	for i := uint32(0); i < count; i++ {
		off := 8 + int(i)*12
		out[i] = stscEntry{
			firstChunk:      binary.BigEndian.Uint32(data[off : off+4]),
			samplesPerChunk: binary.BigEndian.Uint32(data[off+4 : off+8]),
			id:              binary.BigEndian.Uint32(data[off+8 : off+12]),
		}
	}
	return out, nil
}

func parseMP4Senc(data []byte) ([][16]byte, error) {
	if len(data) < 8 {
		return nil, errors.New("senc box 长度不足")
	}
	count := binary.BigEndian.Uint32(data[4:8])
	if count > mp4MaxSamples {
		return nil, errors.New("senc 样本数量超过限制")
	}
	if int(8+count*8) > len(data) {
		return nil, errors.New("senc IV 数据不完整")
	}
	ivs := make([][16]byte, count)
	pos := 8
	for i := uint32(0); i < count; i++ {
		copy(ivs[i][:8], data[pos:pos+8])
		pos += 8
	}
	return ivs, nil
}

func calcMP4ChunkOffsets(sampleSizes []uint32, entries []stscEntry, chunkCount uint32, baseOffset uint32) []uint32 {
	offsets := make([]uint32, 0, chunkCount)
	cur := baseOffset
	sampleIdx := 0
	for chunk := uint32(1); chunk <= chunkCount; chunk++ {
		offsets = append(offsets, cur)
		var spc uint32
		for idx, e := range entries {
			var nextFirst uint32
			if idx+1 < len(entries) {
				nextFirst = entries[idx+1].firstChunk
			}
			if chunk >= e.firstChunk && (nextFirst == 0 || chunk < nextFirst) {
				spc = e.samplesPerChunk
				break
			}
		}
		for s := uint32(0); s < spc; s++ {
			if sampleIdx < len(sampleSizes) {
				cur += sampleSizes[sampleIdx]
			}
			sampleIdx++
		}
	}
	return offsets
}

func updateMP4Stco(stcoData []byte, offsets []uint32) ([]byte, error) {
	if len(stcoData) < 8 {
		return nil, errors.New("stco 数据无效")
	}
	chunkCount := binary.BigEndian.Uint32(stcoData[4:8])
	if len(offsets) < int(chunkCount) {
		return nil, errors.New("stco 偏移数量不足")
	}
	out := make([]byte, 8+int(chunkCount)*4)
	copy(out[:8], stcoData[:8])
	for i := uint32(0); i < chunkCount; i++ {
		binary.BigEndian.PutUint32(out[8+int(i)*4:12+int(i)*4], offsets[i])
	}
	return out, nil
}

type mp4RewriteCtx struct {
	sampleSizes []uint32
	stscEntries []stscEntry
	chunkCount  uint32
}

func processMP4BoxTree(fileData []byte, offset, size int, newMdatOffset uint32, ctx mp4RewriteCtx) ([]byte, error) {
	var out bytes.Buffer
	pos := offset + 8
	end := offset + size
	for pos < end {
		if pos+8 > end {
			out.Write(fileData[pos:end])
			break
		}
		boxSize := int(binary.BigEndian.Uint32(fileData[pos : pos+4]))
		if boxSize < 8 || boxSize > end-pos {
			out.Write(fileData[pos:end])
			break
		}
		typ := string(fileData[pos+4 : pos+8])
		if mp4EncryptedBoxTypes[typ] {
			pos += boxSize
			continue
		}
		if typ == "enca" {
			inner, err := processMP4BoxTree(fileData, pos, boxSize, newMdatOffset, ctx)
			if err != nil {
				return nil, err
			}
			var hdr [8]byte
			binary.BigEndian.PutUint32(hdr[0:4], uint32(len(inner)+8))
			copy(hdr[4:8], "mp4a")
			out.Write(hdr[:])
			out.Write(inner)
			pos += boxSize
			continue
		}
		if typ == "stco" {
			offsets := calcMP4ChunkOffsets(ctx.sampleSizes, ctx.stscEntries, ctx.chunkCount, newMdatOffset)
			body, err := updateMP4Stco(fileData[pos+8:pos+boxSize], offsets)
			if err != nil {
				return nil, err
			}
			var hdr [8]byte
			binary.BigEndian.PutUint32(hdr[0:4], uint32(len(body)+8))
			copy(hdr[4:8], "stco")
			out.Write(hdr[:])
			out.Write(body)
			pos += boxSize
			continue
		}
		if mp4ContainerBoxTypes[typ] {
			inner, err := processMP4BoxTree(fileData, pos, boxSize, newMdatOffset, ctx)
			if err != nil {
				return nil, err
			}
			var hdr [8]byte
			binary.BigEndian.PutUint32(hdr[0:4], uint32(len(inner)+8))
			copy(hdr[4:8], typ)
			out.Write(hdr[:])
			out.Write(inner)
			pos += boxSize
			continue
		}
		out.Write(fileData[pos : pos+boxSize])
		pos += boxSize
	}
	return out.Bytes(), nil
}

// DecryptMP4Audio decrypts a CENC AES-128-CTR encrypted Soda Music MP4/M4A container into a standard playable audio file.
func DecryptMP4Audio(fileData []byte, hexKey string) (decrypted []byte, contentType string, ext string, err error) {
	if !IsValidAES128HexKey(hexKey) {
		return nil, "", "", errors.New("AES-128 hex 密钥无效")
	}
	keyBytes, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil {
		return nil, "", "", err
	}
	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return nil, "", "", err
	}

	ftyp := findMP4Box(fileData, "ftyp", 0, len(fileData))
	moov := findMP4Box(fileData, "moov", 0, len(fileData))
	if moov == nil {
		return nil, "", "", errors.New("音频容器缺少 moov box")
	}
	trak := findMP4Box(fileData, "trak", moov.offset+8, moov.offset+moov.size)
	if trak == nil {
		return nil, "", "", errors.New("音频容器缺少 trak box")
	}
	mdia := findMP4Box(fileData, "mdia", trak.offset+8, trak.offset+trak.size)
	if mdia == nil {
		return nil, "", "", errors.New("音频容器缺少 mdia box")
	}
	minf := findMP4Box(fileData, "minf", mdia.offset+8, mdia.offset+mdia.size)
	if minf == nil {
		return nil, "", "", errors.New("音频容器缺少 minf box")
	}
	stbl := findMP4Box(fileData, "stbl", minf.offset+8, minf.offset+minf.size)
	if stbl == nil {
		return nil, "", "", errors.New("音频容器缺少 stbl box")
	}
	stsz := findMP4Box(fileData, "stsz", stbl.offset+8, stbl.offset+stbl.size)
	stsc := findMP4Box(fileData, "stsc", stbl.offset+8, stbl.offset+stbl.size)
	stco := findMP4Box(fileData, "stco", stbl.offset+8, stbl.offset+stbl.size)
	mdat := findMP4Box(fileData, "mdat", 0, len(fileData))
	if stsz == nil || stsc == nil || stco == nil || mdat == nil {
		return nil, "", "", errors.New("音频容器缺少必要表结构")
	}
	senc := findMP4Box(fileData, "senc", stbl.offset+8, stbl.offset+stbl.size)
	if senc == nil {
		senc = findMP4Box(fileData, "senc", moov.offset+8, moov.offset+moov.size)
	}
	if senc == nil {
		// Container is already unencrypted; return as-is.
		return fileData, "audio/mp4", ".m4a", nil
	}

	sampleSizes, err := parseMP4Stsz(stsz.data)
	if err != nil {
		return nil, "", "", err
	}
	stscEntries, err := parseMP4Stsc(stsc.data)
	if err != nil {
		return nil, "", "", err
	}
	if len(stco.data) < 8 {
		return nil, "", "", errors.New("stco box 长度不足")
	}
	chunkCount := binary.BigEndian.Uint32(stco.data[4:8])
	if chunkCount > mp4MaxChunks || int(8+chunkCount*4) > len(stco.data) {
		return nil, "", "", errors.New("stco chunk 数据不完整")
	}
	ivs, err := parseMP4Senc(senc.data)
	if err != nil {
		return nil, "", "", err
	}
	if len(ivs) < len(sampleSizes) {
		return nil, "", "", errors.New("senc IV 数量少于样本数量")
	}

	// Decrypt mdat payload sample-by-sample using AES-128-CTR.
	decryptedMdat := make([]byte, len(mdat.data))
	pos := 0
	for i, sSize := range sampleSizes {
		n := int(sSize)
		if pos+n > len(mdat.data) {
			return nil, "", "", errors.New("mdat 样本越界")
		}
		iv := ivs[i]
		stream := cipher.NewCTR(block, iv[:])
		stream.XORKeyStream(decryptedMdat[pos:pos+n], mdat.data[pos:pos+n])
		pos += n
	}
	if pos < len(mdat.data) {
		copy(decryptedMdat[pos:], mdat.data[pos:])
	}

	ctx := mp4RewriteCtx{
		sampleSizes: sampleSizes,
		stscEntries: stscEntries,
		chunkCount:  chunkCount,
	}

	var ftypBytes []byte
	if ftyp != nil {
		ftypBytes = fileData[ftyp.offset : ftyp.offset+ftyp.size]
	}
	// First pass to compute exact rewritten moov size, then recompute stco with exact mdat data offset.
	moovInnerDraft, err := processMP4BoxTree(fileData, moov.offset, moov.size, 0, ctx)
	if err != nil {
		return nil, "", "", err
	}
	newMdatDataOffset := uint32(len(ftypBytes) + len(moovInnerDraft) + 8 + 8)
	moovInner, err := processMP4BoxTree(fileData, moov.offset, moov.size, newMdatDataOffset, ctx)
	if err != nil {
		return nil, "", "", err
	}

	var out bytes.Buffer
	out.Grow(len(ftypBytes) + len(moovInner) + 8 + len(decryptedMdat) + 8)
	out.Write(ftypBytes)
	var moovHdr [8]byte
	binary.BigEndian.PutUint32(moovHdr[0:4], uint32(len(moovInner)+8))
	copy(moovHdr[4:8], "moov")
	out.Write(moovHdr[:])
	out.Write(moovInner)
	var mdatHdr [8]byte
	binary.BigEndian.PutUint32(mdatHdr[0:4], uint32(len(decryptedMdat)+8))
	copy(mdatHdr[4:8], "mdat")
	out.Write(mdatHdr[:])
	out.Write(decryptedMdat)

	return out.Bytes(), "audio/mp4", ".m4a", nil
}
