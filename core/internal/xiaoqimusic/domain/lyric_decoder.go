package domain

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// =============================================================================
// 1. QQ Music QRC Decoder (Non-standard DES-EDE3 ECB + zlib inflate)
//    Ported 1:1 from lxserver's tx/qrcDecode.js (S2[23]=15, S4[53]=10).
// =============================================================================

var qrcSBox = [8][64]uint32{
	{
		14, 4, 13, 1, 2, 15, 11, 8, 3, 10, 6, 12, 5, 9, 0, 7, 0, 15, 7, 4, 14, 2, 13, 1, 10, 6, 12, 11, 9, 5, 3, 8,
		4, 1, 14, 8, 13, 6, 2, 11, 15, 12, 9, 7, 3, 10, 5, 0, 15, 12, 8, 2, 4, 9, 1, 7, 5, 11, 3, 14, 10, 0, 6, 13,
	},
	{
		15, 1, 8, 14, 6, 11, 3, 4, 9, 7, 2, 13, 12, 0, 5, 10, 3, 13, 4, 7, 15, 2, 8, 15, 12, 0, 1, 10, 6, 9, 11, 5,
		0, 14, 7, 11, 10, 4, 13, 1, 5, 8, 12, 6, 9, 3, 2, 15, 13, 8, 10, 1, 3, 15, 4, 2, 11, 6, 7, 12, 0, 5, 14, 9,
	},
	{
		10, 0, 9, 14, 6, 3, 15, 5, 1, 13, 12, 7, 11, 4, 2, 8, 13, 7, 0, 9, 3, 4, 6, 10, 2, 8, 5, 14, 12, 11, 15, 1,
		13, 6, 4, 9, 8, 15, 3, 0, 11, 1, 2, 12, 5, 10, 14, 7, 1, 10, 13, 0, 6, 9, 8, 7, 4, 15, 14, 3, 11, 5, 2, 12,
	},
	{
		7, 13, 14, 3, 0, 6, 9, 10, 1, 2, 8, 5, 11, 12, 4, 15, 13, 8, 11, 5, 6, 15, 0, 3, 4, 7, 2, 12, 1, 10, 14, 9,
		10, 6, 9, 0, 12, 11, 7, 13, 15, 1, 3, 14, 5, 2, 8, 4, 3, 15, 0, 6, 10, 10, 13, 8, 9, 4, 5, 11, 12, 7, 2, 14,
	},
	{
		2, 12, 4, 1, 7, 10, 11, 6, 8, 5, 3, 15, 13, 0, 14, 9, 14, 11, 2, 12, 4, 7, 13, 1, 5, 0, 15, 10, 3, 9, 8, 6,
		4, 2, 1, 11, 10, 13, 7, 8, 15, 9, 12, 5, 6, 3, 0, 14, 11, 8, 12, 7, 1, 14, 2, 13, 6, 15, 0, 9, 10, 4, 5, 3,
	},
	{
		12, 1, 10, 15, 9, 2, 6, 8, 0, 13, 3, 4, 14, 7, 5, 11, 10, 15, 4, 2, 7, 12, 9, 5, 6, 1, 13, 14, 0, 11, 3, 8,
		9, 14, 15, 5, 2, 8, 12, 3, 7, 0, 4, 10, 1, 13, 11, 6, 4, 3, 2, 12, 9, 5, 15, 10, 11, 14, 1, 7, 6, 0, 8, 13,
	},
	{
		4, 11, 2, 14, 15, 0, 8, 13, 3, 12, 9, 7, 5, 10, 6, 1, 13, 0, 11, 7, 4, 9, 1, 10, 14, 3, 5, 12, 2, 15, 8, 6,
		1, 4, 11, 13, 12, 3, 7, 14, 10, 15, 6, 8, 0, 5, 9, 2, 6, 11, 13, 8, 1, 4, 10, 7, 9, 5, 0, 15, 14, 2, 3, 12,
	},
	{
		13, 2, 8, 4, 6, 15, 11, 1, 10, 9, 3, 14, 5, 0, 12, 7, 1, 15, 13, 8, 10, 3, 7, 4, 12, 5, 6, 11, 0, 14, 9, 2,
		7, 11, 4, 1, 9, 12, 14, 2, 0, 6, 10, 13, 15, 3, 5, 8, 2, 1, 14, 7, 4, 10, 8, 13, 15, 12, 9, 0, 3, 5, 6, 11,
	},
}

var (
	qrcKeyRndShift    = [16]uint{1, 1, 2, 2, 2, 2, 2, 2, 1, 2, 2, 2, 2, 2, 2, 1}
	qrcKeyPermC       = [28]int{56, 48, 40, 32, 24, 16, 8, 0, 57, 49, 41, 33, 25, 17, 9, 1, 58, 50, 42, 34, 26, 18, 10, 2, 59, 51, 43, 35}
	qrcKeyPermD       = [28]int{62, 54, 46, 38, 30, 22, 14, 6, 61, 53, 45, 37, 29, 21, 13, 5, 60, 52, 44, 36, 28, 20, 12, 4, 27, 19, 11, 3}
	qrcKeyCompression = [48]int{
		13, 16, 10, 23, 0, 4, 2, 27, 14, 5, 20, 9, 22, 18, 11, 3, 25, 7, 15, 6, 26, 19, 12, 1,
		40, 51, 30, 36, 46, 54, 29, 39, 50, 44, 32, 47, 43, 48, 38, 55, 33, 52, 45, 41, 49, 35, 28, 31,
	}
	qrcFixedKey = []byte("!@#)(*$%123ZXC!@!@#)(NHL")
)

func qrcBitnum(a []byte, b, c int) uint32 {
	idx := (b/32)*4 + 3 - ((b % 32) / 8)
	return uint32((a[idx]>>(7-(b%8)))&1) << uint(c)
}

func qrcBitnumIntr(a uint32, b, c int) uint32 {
	return ((a >> uint(31-b)) & 1) << uint(c)
}

func qrcBitnumIntl(a uint32, b, c int) uint32 {
	return ((a << uint(b)) & 0x80000000) >> uint(c)
}

func qrcSBoxBit(a byte) byte {
	return (a & 32) | ((a & 31) >> 1) | ((a & 1) << 4)
}

func qrcInitialPermutation(in []byte) (uint32, uint32) {
	s0 := qrcBitnum(in, 57, 31) | qrcBitnum(in, 49, 30) | qrcBitnum(in, 41, 29) | qrcBitnum(in, 33, 28) |
		qrcBitnum(in, 25, 27) | qrcBitnum(in, 17, 26) | qrcBitnum(in, 9, 25) | qrcBitnum(in, 1, 24) |
		qrcBitnum(in, 59, 23) | qrcBitnum(in, 51, 22) | qrcBitnum(in, 43, 21) | qrcBitnum(in, 35, 20) |
		qrcBitnum(in, 27, 19) | qrcBitnum(in, 19, 18) | qrcBitnum(in, 11, 17) | qrcBitnum(in, 3, 16) |
		qrcBitnum(in, 61, 15) | qrcBitnum(in, 53, 14) | qrcBitnum(in, 45, 13) | qrcBitnum(in, 37, 12) |
		qrcBitnum(in, 29, 11) | qrcBitnum(in, 21, 10) | qrcBitnum(in, 13, 9) | qrcBitnum(in, 5, 8) |
		qrcBitnum(in, 63, 7) | qrcBitnum(in, 55, 6) | qrcBitnum(in, 47, 5) | qrcBitnum(in, 39, 4) |
		qrcBitnum(in, 31, 3) | qrcBitnum(in, 23, 2) | qrcBitnum(in, 15, 1) | qrcBitnum(in, 7, 0)

	s1 := qrcBitnum(in, 56, 31) | qrcBitnum(in, 48, 30) | qrcBitnum(in, 40, 29) | qrcBitnum(in, 32, 28) |
		qrcBitnum(in, 24, 27) | qrcBitnum(in, 16, 26) | qrcBitnum(in, 8, 25) | qrcBitnum(in, 0, 24) |
		qrcBitnum(in, 58, 23) | qrcBitnum(in, 50, 22) | qrcBitnum(in, 42, 21) | qrcBitnum(in, 34, 20) |
		qrcBitnum(in, 26, 19) | qrcBitnum(in, 18, 18) | qrcBitnum(in, 10, 17) | qrcBitnum(in, 2, 16) |
		qrcBitnum(in, 60, 15) | qrcBitnum(in, 52, 14) | qrcBitnum(in, 44, 13) | qrcBitnum(in, 36, 12) |
		qrcBitnum(in, 28, 11) | qrcBitnum(in, 20, 10) | qrcBitnum(in, 12, 9) | qrcBitnum(in, 4, 8) |
		qrcBitnum(in, 62, 7) | qrcBitnum(in, 54, 6) | qrcBitnum(in, 46, 5) | qrcBitnum(in, 38, 4) |
		qrcBitnum(in, 30, 3) | qrcBitnum(in, 22, 2) | qrcBitnum(in, 14, 1) | qrcBitnum(in, 6, 0)
	return s0, s1
}

func qrcInversePermutation(s0, s1 uint32, out []byte) {
	out[3] = byte(qrcBitnumIntr(s1, 7, 7) | qrcBitnumIntr(s0, 7, 6) | qrcBitnumIntr(s1, 15, 5) | qrcBitnumIntr(s0, 15, 4) | qrcBitnumIntr(s1, 23, 3) | qrcBitnumIntr(s0, 23, 2) | qrcBitnumIntr(s1, 31, 1) | qrcBitnumIntr(s0, 31, 0))
	out[2] = byte(qrcBitnumIntr(s1, 6, 7) | qrcBitnumIntr(s0, 6, 6) | qrcBitnumIntr(s1, 14, 5) | qrcBitnumIntr(s0, 14, 4) | qrcBitnumIntr(s1, 22, 3) | qrcBitnumIntr(s0, 22, 2) | qrcBitnumIntr(s1, 30, 1) | qrcBitnumIntr(s0, 30, 0))
	out[1] = byte(qrcBitnumIntr(s1, 5, 7) | qrcBitnumIntr(s0, 5, 6) | qrcBitnumIntr(s1, 13, 5) | qrcBitnumIntr(s0, 13, 4) | qrcBitnumIntr(s1, 21, 3) | qrcBitnumIntr(s0, 21, 2) | qrcBitnumIntr(s1, 29, 1) | qrcBitnumIntr(s0, 29, 0))
	out[0] = byte(qrcBitnumIntr(s1, 4, 7) | qrcBitnumIntr(s0, 4, 6) | qrcBitnumIntr(s1, 12, 5) | qrcBitnumIntr(s0, 12, 4) | qrcBitnumIntr(s1, 20, 3) | qrcBitnumIntr(s0, 20, 2) | qrcBitnumIntr(s1, 28, 1) | qrcBitnumIntr(s0, 28, 0))
	out[7] = byte(qrcBitnumIntr(s1, 3, 7) | qrcBitnumIntr(s0, 3, 6) | qrcBitnumIntr(s1, 11, 5) | qrcBitnumIntr(s0, 11, 4) | qrcBitnumIntr(s1, 19, 3) | qrcBitnumIntr(s0, 19, 2) | qrcBitnumIntr(s1, 27, 1) | qrcBitnumIntr(s0, 27, 0))
	out[6] = byte(qrcBitnumIntr(s1, 2, 7) | qrcBitnumIntr(s0, 2, 6) | qrcBitnumIntr(s1, 10, 5) | qrcBitnumIntr(s0, 10, 4) | qrcBitnumIntr(s1, 18, 3) | qrcBitnumIntr(s0, 18, 2) | qrcBitnumIntr(s1, 26, 1) | qrcBitnumIntr(s0, 26, 0))
	out[5] = byte(qrcBitnumIntr(s1, 1, 7) | qrcBitnumIntr(s0, 1, 6) | qrcBitnumIntr(s1, 9, 5) | qrcBitnumIntr(s0, 9, 4) | qrcBitnumIntr(s1, 17, 3) | qrcBitnumIntr(s0, 17, 2) | qrcBitnumIntr(s1, 25, 1) | qrcBitnumIntr(s0, 25, 0))
	out[4] = byte(qrcBitnumIntr(s1, 0, 7) | qrcBitnumIntr(s0, 0, 6) | qrcBitnumIntr(s1, 8, 5) | qrcBitnumIntr(s0, 8, 4) | qrcBitnumIntr(s1, 16, 3) | qrcBitnumIntr(s0, 16, 2) | qrcBitnumIntr(s1, 24, 1) | qrcBitnumIntr(s0, 24, 0))
}

func qrcDesF(state uint32, key [6]byte) uint32 {
	t1 := qrcBitnumIntl(state, 31, 0) | ((state & 0xF0000000) >> 1) | qrcBitnumIntl(state, 4, 5) |
		qrcBitnumIntl(state, 3, 6) | ((state & 0x0F000000) >> 3) | qrcBitnumIntl(state, 8, 11) |
		qrcBitnumIntl(state, 7, 12) | ((state & 0x00F00000) >> 5) | qrcBitnumIntl(state, 12, 17) |
		qrcBitnumIntl(state, 11, 18) | ((state & 0x000F0000) >> 7) | qrcBitnumIntl(state, 16, 23)

	t2 := qrcBitnumIntl(state, 15, 0) | ((state & 0x0000F000) << 15) | qrcBitnumIntl(state, 20, 5) |
		qrcBitnumIntl(state, 19, 6) | ((state & 0x00000F00) << 13) | qrcBitnumIntl(state, 24, 11) |
		qrcBitnumIntl(state, 23, 12) | ((state & 0x000000F0) << 11) | qrcBitnumIntl(state, 28, 17) |
		qrcBitnumIntl(state, 27, 18) | ((state & 0x0000000F) << 9) | qrcBitnumIntl(state, 0, 23)

	lrg := [6]byte{
		byte(t1>>24) ^ key[0], byte(t1>>16) ^ key[1], byte(t1>>8) ^ key[2],
		byte(t2>>24) ^ key[3], byte(t2>>16) ^ key[4], byte(t2>>8) ^ key[5],
	}

	s := (qrcSBox[0][qrcSBoxBit(lrg[0]>>2)] << 28) |
		(qrcSBox[1][qrcSBoxBit(((lrg[0]&0x03)<<4)|(lrg[1]>>4))] << 24) |
		(qrcSBox[2][qrcSBoxBit(((lrg[1]&0x0F)<<2)|(lrg[2]>>6))] << 20) |
		(qrcSBox[3][qrcSBoxBit(lrg[2]&0x3F)] << 16) |
		(qrcSBox[4][qrcSBoxBit(lrg[3]>>2)] << 12) |
		(qrcSBox[5][qrcSBoxBit(((lrg[3]&0x03)<<4)|(lrg[4]>>4))] << 8) |
		(qrcSBox[6][qrcSBoxBit(((lrg[4]&0x0F)<<2)|(lrg[5]>>6))] << 4) |
		qrcSBox[7][qrcSBoxBit(lrg[5]&0x3F)]

	return qrcBitnumIntl(s, 15, 0) | qrcBitnumIntl(s, 6, 1) | qrcBitnumIntl(s, 19, 2) | qrcBitnumIntl(s, 20, 3) |
		qrcBitnumIntl(s, 28, 4) | qrcBitnumIntl(s, 11, 5) | qrcBitnumIntl(s, 27, 6) | qrcBitnumIntl(s, 16, 7) |
		qrcBitnumIntl(s, 0, 8) | qrcBitnumIntl(s, 14, 9) | qrcBitnumIntl(s, 22, 10) | qrcBitnumIntl(s, 25, 11) |
		qrcBitnumIntl(s, 4, 12) | qrcBitnumIntl(s, 17, 13) | qrcBitnumIntl(s, 30, 14) | qrcBitnumIntl(s, 9, 15) |
		qrcBitnumIntl(s, 1, 16) | qrcBitnumIntl(s, 7, 17) | qrcBitnumIntl(s, 23, 18) | qrcBitnumIntl(s, 13, 19) |
		qrcBitnumIntl(s, 31, 20) | qrcBitnumIntl(s, 26, 21) | qrcBitnumIntl(s, 2, 22) | qrcBitnumIntl(s, 8, 23) |
		qrcBitnumIntl(s, 18, 24) | qrcBitnumIntl(s, 12, 25) | qrcBitnumIntl(s, 29, 26) | qrcBitnumIntl(s, 5, 27) |
		qrcBitnumIntl(s, 21, 28) | qrcBitnumIntl(s, 10, 29) | qrcBitnumIntl(s, 3, 30) | qrcBitnumIntl(s, 24, 31)
}

func qrcKeySchedule(key []byte, decrypt bool) [16][6]byte {
	var sched [16][6]byte
	var c, d uint32
	for i := 0; i < 28; i++ {
		c |= qrcBitnum(key, qrcKeyPermC[i], 31-i)
		d |= qrcBitnum(key, qrcKeyPermD[i], 31-i)
	}
	for i := 0; i < 16; i++ {
		shift := qrcKeyRndShift[i]
		c = ((c << shift) | (c >> (28 - shift))) & 0xFFFFFFF0
		d = ((d << shift) | (d >> (28 - shift))) & 0xFFFFFFF0
		togen := i
		if decrypt {
			togen = 15 - i
		}
		for j := 0; j < 24; j++ {
			sched[togen][j/8] |= byte(qrcBitnumIntr(c, qrcKeyCompression[j], 7-(j%8)))
		}
		for j := 24; j < 48; j++ {
			sched[togen][j/8] |= byte(qrcBitnumIntr(d, qrcKeyCompression[j]-27, 7-(j%8)))
		}
	}
	return sched
}

func qrcDesCrypt(in []byte, sched [16][6]byte, out []byte) {
	s0, s1 := qrcInitialPermutation(in)
	for i := 0; i < 15; i++ {
		prev := s1
		s1 = qrcDesF(s1, sched[i]) ^ s0
		s0 = prev
	}
	s0 = qrcDesF(s1, sched[15]) ^ s0
	qrcInversePermutation(s0, s1, out)
}

// DecodeQRC decrypts hex-encoded QQ Music QRC word-by-word lyrics.
func DecodeQRC(hexData string) (string, error) {
	hexData = strings.TrimSpace(hexData)
	if len(hexData) == 0 || len(hexData)%2 != 0 {
		return "", nil
	}
	data, err := hex.DecodeString(hexData)
	if err != nil {
		return "", err
	}
	if len(data) < 8 {
		return "", nil
	}
	s0 := qrcKeySchedule(qrcFixedKey[16:24], true)
	s1 := qrcKeySchedule(qrcFixedKey[8:16], false)
	s2 := qrcKeySchedule(qrcFixedKey[0:8], true)

	var buf, out [8]byte
	for i := 0; i+8 <= len(data); i += 8 {
		qrcDesCrypt(data[i:i+8], s0, buf[:])
		qrcDesCrypt(buf[:], s1, out[:])
		qrcDesCrypt(out[:], s2, buf[:])
		copy(data[i:i+8], buf[:])
	}
	inflated, err := inflateTolerant(data)
	if err != nil {
		return "", err
	}
	return string(inflated), nil
}

// EncodeQRCForTest encrypts plaintext using QRC 3DES+zlib (for unit testing round-trips).
func EncodeQRCForTest(plain string) (string, error) {
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write([]byte(plain)); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	raw := zbuf.Bytes()
	if rem := len(raw) % 8; rem != 0 {
		raw = append(raw, make([]byte, 8-rem)...)
	}
	s0 := qrcKeySchedule(qrcFixedKey[0:8], false)
	s1 := qrcKeySchedule(qrcFixedKey[8:16], true)
	s2 := qrcKeySchedule(qrcFixedKey[16:24], false)
	var buf, out [8]byte
	for i := 0; i+8 <= len(raw); i += 8 {
		qrcDesCrypt(raw[i:i+8], s0, buf[:])
		qrcDesCrypt(buf[:], s1, out[:])
		qrcDesCrypt(out[:], s2, buf[:])
		copy(raw[i:i+8], buf[:])
	}
	return hex.EncodeToString(raw), nil
}

// =============================================================================
// 2. Kugou KRC Decoder (XOR 16-byte key + zlib inflate + language metadata)
// =============================================================================

var (
	krcKey       = [16]byte{0x40, 0x47, 0x61, 0x77, 0x5e, 0x32, 0x74, 0x47, 0x51, 0x36, 0x31, 0x2d, 0xce, 0xd2, 0x6e, 0x69}
	krcHeadRe    = regexp.MustCompile(`(?m)^.*\[id:\$\w+\]\n?`)
	krcLangRe    = regexp.MustCompile(`\[language:([\w=/+]+)\]`)
	krcLineRe    = regexp.MustCompile(`(?m)^\[(\d+),(\d+)\](.*)$`)
	krcWordRe    = regexp.MustCompile(`<(\d+,\d+),\d+>`)
	krcStripWord = regexp.MustCompile(`<\d+,\d+>`)
)

// DecodeKRC decodes base64-encoded Kugou KRC lyrics into standard LRC, translation, romanization, and word-by-word format.
func DecodeKRC(base64Data string) (Lyrics, error) {
	base64Data = strings.TrimSpace(base64Data)
	if base64Data == "" {
		return Lyrics{}, nil
	}
	raw, err := base64.StdEncoding.DecodeString(base64Data)
	if err != nil {
		return Lyrics{}, err
	}
	if len(raw) <= 4 {
		return Lyrics{}, errors.New("krc payload too short")
	}
	payload := make([]byte, len(raw)-4)
	for i, b := range raw[4:] {
		payload[i] = b ^ krcKey[i%len(krcKey)]
	}
	inflated, err := inflateTolerant(payload)
	if err != nil {
		return Lyrics{}, err
	}
	text := strings.ReplaceAll(string(inflated), "\r", "")
	text = krcHeadRe.ReplaceAllString(text, "")

	var romaLines, transLines [][]string
	if m := krcLangRe.FindStringSubmatch(text); len(m) == 2 {
		text = krcLangRe.ReplaceAllString(text, "")
		if langRaw, err := base64.StdEncoding.DecodeString(m[1]); err == nil {
			var langDoc struct {
				Content []struct {
					Type         int        `json:"type"`
					LyricContent [][]string `json:"lyricContent"`
				} `json:"content"`
			}
			if json.Unmarshal(langRaw, &langDoc) == nil {
				for _, item := range langDoc.Content {
					switch item.Type {
					case 0:
						romaLines = item.LyricContent
					case 1:
						transLines = item.LyricContent
					}
				}
			}
		}
	}

	var lxOut, tOut, rOut []string
	lineIdx := 0
	for _, line := range strings.Split(text, "\n") {
		if m := krcLineRe.FindStringSubmatch(line); len(m) == 4 {
			ms, _ := strconv.Atoi(m[1])
			ts := formatLRCTime(ms)
			body := krcWordRe.ReplaceAllString(m[3], "<$1>")
			lxOut = append(lxOut, fmt.Sprintf("[%s]%s", ts, body))
			if lineIdx < len(transLines) {
				tOut = append(tOut, fmt.Sprintf("[%s]%s", ts, strings.Join(transLines[lineIdx], "")))
			}
			if lineIdx < len(romaLines) {
				rOut = append(rOut, fmt.Sprintf("[%s]%s", ts, strings.Join(romaLines[lineIdx], "")))
			}
			lineIdx++
		} else if strings.TrimSpace(line) != "" {
			lxOut = append(lxOut, line)
		}
	}

	wordByWord := strings.Join(lxOut, "\n")
	plainLRC := krcStripWord.ReplaceAllString(wordByWord, "")
	return Lyrics{
		Lyric:        plainLRC,
		Translation:  strings.Join(tOut, "\n"),
		Romanization: strings.Join(rOut, "\n"),
		WordByWord:   wordByWord,
	}, nil
}

// =============================================================================
// 3. Migu MRC Decoder (64-bit TEA decrypt -> UTF-16LE string)
// =============================================================================

var mrcKey = [9]int64{
	27303562373562475,
	18014862372307051,
	22799692160172081,
	34058940340699235,
	30962724186095721,
	27303523720101991,
	27303523720101998,
	31244139033526382,
	28992395054481524,
}

const mrcDelta int64 = 2654435769

// DecodeMRC decrypts Migu Music MRC encrypted lyric hex payload into UTF-8 text.
func DecodeMRC(hexData string) string {
	hexData = strings.TrimSpace(hexData)
	if len(hexData) < 32 {
		return hexData
	}
	n := len(hexData) / 16
	data := make([]int64, n)
	for i := 0; i < n; i++ {
		u, err := strconv.ParseUint(hexData[i*16:i*16+16], 16, 64)
		if err != nil {
			return hexData
		}
		data[i] = int64(u)
	}
	if len(data) >= 1 {
		j2 := data[0]
		j3 := (6 + 52/int64(len(data))) * mrcDelta
		for j3 != 0 {
			j4 := j3
			j5 := 3 & (j4 >> 2)
			for j6 := int64(len(data)) - 1; j6 > 0; j6-- {
				j7 := data[j6-1]
				mx := ((j2 ^ j4) + (j7 ^ mrcKey[(3&j6)^j5])) ^ (((j7 >> 5) ^ (j2 << 2)) + ((j2 >> 3) ^ (j7 << 4)))
				j2 = data[j6] - mx
				data[j6] = j2
			}
			j8 := data[len(data)-1]
			mx0 := ((mrcKey[(0&3)^j5] ^ j8) + (j2 ^ j4)) ^ (((j8 >> 5) ^ (j2 << 2)) + ((j2 >> 3) ^ (j8 << 4)))
			j2 = data[0] - mx0
			data[0] = j2
			j3 = j4 - mrcDelta
		}
	}
	buf := make([]byte, len(data)*8)
	for i, v := range data {
		binary.LittleEndian.PutUint64(buf[i*8:], uint64(v))
	}
	u16 := make([]uint16, len(buf)/2)
	for i := 0; i < len(u16); i++ {
		u16[i] = binary.LittleEndian.Uint16(buf[i*2:])
	}
	return strings.TrimRight(string(utf16.Decode(u16)), "\x00")
}

// =============================================================================
// 4. Kuwo LRCX Decoder (zlib inflate + XOR "yeelion")
// =============================================================================

var kwKey = []byte("yeelion")

// EncodeKuwoLyricParams builds the yeelion-XOR + base64 query string expected by newlyric.kuwo.cn/newlyric.lrc.
func EncodeKuwoLyricParams(rid string, isLRCX bool) string {
	rid = strings.TrimPrefix(strings.TrimSpace(rid), "MUSIC_")
	plain := "user=12345,web,web,web&requester=localhost&req=1&rid=MUSIC_" + rid
	if isLRCX {
		plain += "&lrcx=1"
	}
	raw := []byte(plain)
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = b ^ kwKey[i%len(kwKey)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

func decodeGB18030IfNeeded(raw []byte) string {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if len(raw) == 0 || utf8.Valid(raw) {
		return string(raw)
	}
	if dec, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil && len(dec) > 0 {
		return string(dec)
	}
	return string(raw)
}

// DecodeKuwoLRCX decodes Kuwo binary lyric response (tp=content header + zlib + optional base64 XOR)
// and transparently converts GB18030/GBK responses to UTF-8.
func DecodeKuwoLRCX(raw []byte, isLRCX bool) (string, error) {
	idx := bytes.Index(raw, []byte("\r\n\r\n"))
	if idx < 0 {
		return "", errors.New("invalid kuwo lyric header")
	}
	body := raw[idx+4:]
	inflated, err := inflateTolerant(body)
	if err != nil {
		return "", err
	}
	if !isLRCX {
		return decodeGB18030IfNeeded(inflated), nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(inflated)))
	if err != nil {
		return decodeGB18030IfNeeded(inflated), nil
	}
	out := make([]byte, len(decoded))
	for i, b := range decoded {
		out[i] = b ^ kwKey[i%len(kwKey)]
	}
	return decodeGB18030IfNeeded(out), nil
}

// ExtractPlainLRCFromWordByWord converts YRC/QRC/KRC/LX word-by-word lyrics into standard `[mm:ss.xxx]text` LRC.
func ExtractPlainLRCFromWordByWord(wordByWord string) string {
	lines := parseWordByWord(wordByWord)
	if len(lines) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, ln := range lines {
		txt := strings.TrimSpace(ln.Text)
		if txt == "" {
			continue
		}
		sb.WriteString("[")
		sb.WriteString(formatLRCTime(ln.TimeMs))
		sb.WriteString("]")
		sb.WriteString(txt)
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String())
}

// =============================================================================
// 5. Unified Structured Lyric Parser (LRC + YRC + QRC/KRC/LX + Trans + Roma)
// =============================================================================

var (
	lrcTagRe     = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	offsetTagRe  = regexp.MustCompile(`(?i)\[offset:([+-]?\d+)\]`)
	yrcLineRe    = regexp.MustCompile(`^\[(\d+),(\d+)\](.*)$`)
	yrcWordRe    = regexp.MustCompile(`\((\d+),(\d+),\d+\)([^(]*)`)
	lxWordTagRe  = regexp.MustCompile(`<(\d+),(\d+)>([^<]*)`)
	qrcWordTagRe = regexp.MustCompile(`([^(]+)\((\d+),(\d+)\)`)
)

// ParseStructuredLyrics parses standard LRC, translation, romanization, and word-by-word lyrics into sorted lines.
func ParseStructuredLyrics(lrc, translation, romanization, wordByWord string) []LyricLine {
	var lines []LyricLine
	if strings.TrimSpace(wordByWord) != "" {
		lines = parseWordByWord(wordByWord)
	}
	if len(lines) == 0 {
		lines = parseStandardLRC(lrc)
	}
	if len(lines) == 0 && strings.TrimSpace(lrc) != "" {
		// Untimed lyric fallback.
		for _, raw := range strings.Split(strings.ReplaceAll(lrc, "\r", ""), "\n") {
			t := strings.TrimSpace(raw)
			if t != "" {
				lines = append(lines, LyricLine{TimeMs: -1, Text: t})
			}
		}
		return lines
	}

	transMap := indexLRCByTime(parseStandardLRC(translation))
	romaMap := indexLRCByTime(parseStandardLRC(romanization))
	for i := range lines {
		if t := lookupNearestLyric(transMap, lines[i].TimeMs); t != "" {
			lines[i].Translation = t
		}
		if r := lookupNearestLyric(romaMap, lines[i].TimeMs); r != "" {
			lines[i].Romanization = r
		}
	}
	return lines
}

func parseStandardLRC(raw string) []LyricLine {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	raw = strings.ReplaceAll(raw, "\r", "")
	offsetMs := 0
	if m := offsetTagRe.FindStringSubmatch(raw); len(m) == 2 {
		offsetMs, _ = strconv.Atoi(m[1])
	}
	var lines []LyricLine
	for _, line := range strings.Split(raw, "\n") {
		matches := lrcTagRe.FindAllStringSubmatchIndex(line, -1)
		if len(matches) == 0 {
			continue
		}
		text := strings.TrimSpace(lrcTagRe.ReplaceAllString(line, ""))
		for _, loc := range matches {
			sub := lrcTagRe.FindStringSubmatch(line[loc[0]:loc[1]])
			if len(sub) < 3 {
				continue
			}
			ms := parseLRCTimestamp(sub[1], sub[2], sub[3]) - offsetMs
			if ms < 0 {
				ms = 0
			}
			lines = append(lines, LyricLine{TimeMs: ms, Text: text})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].TimeMs < lines[j].TimeMs })
	return lines
}

func parseWordByWord(raw string) []LyricLine {
	raw = strings.ReplaceAll(raw, "\r", "")
	var lines []LyricLine
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Format A: NetEase YRC / QRC `[startMs,durationMs]...`
		if m := yrcLineRe.FindStringSubmatch(line); len(m) == 4 {
			startMs, _ := strconv.Atoi(m[1])
			durMs, _ := strconv.Atoi(m[2])
			body := m[3]
			var words []LyricWord
			var full strings.Builder
			if wm := yrcWordRe.FindAllStringSubmatch(body, -1); len(wm) > 0 {
				for _, w := range wm {
					ws, _ := strconv.Atoi(w[1])
					wd, _ := strconv.Atoi(w[2])
					words = append(words, LyricWord{StartMs: ws, DurationMs: wd, Text: w[3]})
					full.WriteString(w[3])
				}
			} else if qm := qrcWordTagRe.FindAllStringSubmatch(body, -1); len(qm) > 0 {
				for _, w := range qm {
					ws, _ := strconv.Atoi(w[2])
					wd, _ := strconv.Atoi(w[3])
					words = append(words, LyricWord{StartMs: ws, DurationMs: wd, Text: w[1]})
					full.WriteString(w[1])
				}
			}
			if len(words) > 0 {
				lines = append(lines, LyricLine{TimeMs: startMs, DurationMs: durMs, Text: full.String(), Words: words})
				continue
			}
		}
		// Format B: LX / KRC `[mm:ss.xxx]<offset,dur>word...`
		if loc := lrcTagRe.FindStringSubmatchIndex(line); len(loc) >= 2 && loc[0] == 0 {
			sub := lrcTagRe.FindStringSubmatch(line[loc[0]:loc[1]])
			baseMs := parseLRCTimestamp(sub[1], sub[2], sub[3])
			body := line[loc[1]:]
			if wm := lxWordTagRe.FindAllStringSubmatch(body, -1); len(wm) > 0 {
				var words []LyricWord
				var full strings.Builder
				maxEnd := 0
				for _, w := range wm {
					off, _ := strconv.Atoi(w[1])
					wd, _ := strconv.Atoi(w[2])
					words = append(words, LyricWord{StartMs: baseMs + off, DurationMs: wd, Text: w[3]})
					if off+wd > maxEnd {
						maxEnd = off + wd
					}
					full.WriteString(w[3])
				}
				lines = append(lines, LyricLine{TimeMs: baseMs, DurationMs: maxEnd, Text: full.String(), Words: words})
			}
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].TimeMs < lines[j].TimeMs })
	return lines
}

func parseLRCTimestamp(minStr, secStr, fracStr string) int {
	min, _ := strconv.Atoi(minStr)
	sec, _ := strconv.Atoi(secStr)
	ms := 0
	switch len(fracStr) {
	case 1:
		v, _ := strconv.Atoi(fracStr)
		ms = v * 100
	case 2:
		v, _ := strconv.Atoi(fracStr)
		ms = v * 10
	case 3:
		ms, _ = strconv.Atoi(fracStr)
	}
	return (min*60+sec)*1000 + ms
}

func formatLRCTime(ms int) string {
	if ms < 0 {
		ms = 0
	}
	m := ms / 60000
	s := (ms % 60000) / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d.%03d", m, s, rem)
}

func indexLRCByTime(lines []LyricLine) map[int]string {
	m := make(map[int]string, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l.Text) != "" {
			m[l.TimeMs] = l.Text
		}
	}
	return m
}

func lookupNearestLyric(m map[int]string, targetMs int) string {
	if len(m) == 0 {
		return ""
	}
	if exact, ok := m[targetMs]; ok {
		return exact
	}
	bestDiff := 180 // tolerate small 180ms timestamp drift between tracks
	best := ""
	for ts, txt := range m {
		diff := ts - targetMs
		if diff < 0 {
			diff = -diff
		}
		if diff <= bestDiff {
			bestDiff = diff
			best = txt
		}
	}
	return best
}

func inflateTolerant(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out, readErr := io.ReadAll(r)
	if len(out) > 0 && (readErr == nil || errors.Is(readErr, io.ErrUnexpectedEOF) || errors.Is(readErr, io.EOF)) {
		return out, nil
	}
	return out, readErr
}
