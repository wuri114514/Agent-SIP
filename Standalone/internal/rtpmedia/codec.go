package rtpmedia

import (
	"encoding/binary"
)

// G.711 编解码。
//
// 项目里 media 包已有 µ-law 实现；A 律这里补上，避免只为编解码引入依赖。
// 实现遵循 ITU-T G.711（与 libspandsp / Asterisk 的 codec_alaw 一致），
// 保证与真实话机互通。

// alawSegEnds 是段落边界（对应 13bit 线性值）。
var alawSegEnds = [8]int{0x1F, 0x3F, 0x7F, 0xFF, 0x1FF, 0x3FF, 0x7FF, 0xFFF}

// alawSearch 找出落在哪一段。
func alawSearch(val int, table []int, size int) int {
	for i := 0; i < size; i++ {
		if val <= table[i] {
			return i
		}
	}
	return size
}

// alawDecode 单样本解码。
func alawDecode(a byte) int16 {
	a ^= 0x55
	t := int(a&0x0F) << 4
	seg := int(a&0x70) >> 4
	switch seg {
	case 0:
		t += 8
	case 1:
		t += 0x108
	default:
		t += 0x108
		t <<= uint(seg - 1)
	}
	if a&0x80 != 0 {
		return clamp16(t)
	}
	return clamp16(-t)
}

// alawEncode 单样本编码。
func alawEncode(s int16) byte {
	v := int(s) >> 3 // 13bit
	var mask int
	if v >= 0 {
		mask = 0xD5
	} else {
		mask = 0x55
		v = -v - 1
	}
	seg := alawSearch(v, alawSegEnds[:], 8)
	if seg >= 8 {
		return byte(0x7F ^ mask)
	}
	aval := seg << 4
	if seg < 2 {
		aval |= (v >> 1) & 0x0F
	} else {
		aval |= (v >> uint(seg)) & 0x0F
	}
	return byte(aval ^ mask)
}

// alawToLinear 解 A-law 为 16bit PCM。
func alawToLinear(in []byte) []int16 {
	out := make([]int16, len(in))
	for i, b := range in {
		out[i] = alawDecode(b)
	}
	return out
}

// linearToAlaw 把 16bit PCM 编成 A-law。
func linearToAlaw(in []int16) []byte {
	out := make([]byte, len(in))
	for i, s := range in {
		out[i] = alawEncode(s)
	}
	return out
}

// clamp16 把结果限制在 int16 范围，避免溢出翻转。
func clamp16(v int) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

// ===== RFC 4733 DTMF =====

// dtmfDigits 是事件码 → 按键字符。
var dtmfDigits = []string{
	"0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
	"*", "#", "A", "B", "C", "D",
}

// encodeDTMF 生成一个 DTMF 事件负载。
//
// 负载结构（RFC 4733 §3.2）：
//
//	0                   1                   2                   3
//	0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|     event     |E|R| volume    |          duration             |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
func encodeDTMF(code byte, end bool, duration uint16, volume byte) []byte {
	b := make([]byte, 4)
	b[0] = code
	if end {
		b[1] = 0x80
	}
	b[1] |= volume & 0x3F
	binary.BigEndian.PutUint16(b[2:], duration)
	return b
}

// decodeDTMF 解析 DTMF 事件负载，返回按键字符（仅在起始包 marker 时使用）。
func decodeDTMF(payload []byte) (string, bool) {
	if len(payload) < 4 {
		return "", false
	}
	code := int(payload[0])
	if code < 0 || code >= len(dtmfDigits) {
		return "", false
	}
	d := dtmfDigits[code]
	if d == "" {
		return "", false
	}
	return d, true
}

// dtmfCode 把按键字符转成事件码。
func dtmfCode(d string) (byte, bool) {
	for i, v := range dtmfDigits {
		if v == d {
			return byte(i), true
		}
	}
	return 0, false
}
