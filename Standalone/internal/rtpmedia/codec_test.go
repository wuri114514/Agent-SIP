package rtpmedia

import (
	"math"
	"testing"
)

// A-law 编解码往返：允许有量化误差，但不能有系统性偏移。
func TestAlawRoundTrip(t *testing.T) {
	in := make([]int16, 160)
	for i := range in {
		in[i] = int16(math.Sin(float64(i)/10.0) * 8000)
	}
	out := alawToLinear(linearToAlaw(in))
	var maxErr int
	for i := range in {
		d := int(in[i]) - int(out[i])
		if d < 0 {
			d = -d
		}
		if d > maxErr {
			maxErr = d
		}
	}
	// A-law 在小信号上误差较大，允许 400（约 5% 满量程）
	if maxErr > 400 {
		t.Errorf("A-law 往返误差过大: %d", maxErr)
	}
}

func TestAlawKnownValues(t *testing.T) {
	// 0 编码后再解码应回到接近 0 的正负小区间
	if v := alawDecode(alawEncode(0)); v > 32 || v < -32 {
		t.Errorf("零值往返异常: %d", v)
	}
	// 满量程附近不应溢出
	if v := alawDecode(alawEncode(32000)); v < 20000 {
		t.Errorf("大幅度往返衰减过多: %d", v)
	}
}

func TestDTMFEncodeDecode(t *testing.T) {
	digits := []string{"0", "5", "9", "*", "#", "A", "D"}
	for _, d := range digits {
		code, ok := dtmfCode(d)
		if !ok {
			t.Errorf("%q 无对应事件码", d)
			continue
		}
		payload := encodeDTMF(code, false, 1600, 10)
		got, ok2 := decodeDTMF(payload)
		if !ok2 || got != d {
			t.Errorf("%q 往返变成 %q (ok=%v)", d, got, ok2)
		}
	}
}

func TestDTMFRejectsInvalid(t *testing.T) {
	if _, ok := dtmfCode("Z"); ok {
		t.Error("非法按键应返回 false")
	}
	if _, ok := decodeDTMF([]byte{0xFF, 0, 0, 0}); ok {
		t.Error("越界事件码应返回 false")
	}
}

// 抖动缓冲：乱序到达也要按序输出。
func TestJitterBufferReorders(t *testing.T) {
	s := &Session{
		cfg:   Config{PayloadType: CodecPCMU, JitterDepth: 8},
		jbuf:  map[uint16]rtpFrame{},
		pcmCh: make(chan []int16, 32),
	}
	// 先到 100，顺序应以此为准
	s.putFrame(100, []int16{100})
	s.putFrame(102, []int16{102}) // 缺 101
	s.putFrame(101, []int16{101}) // 补齐后应连出 101、102

	var got []int16
	for i := 0; i < 3; i++ {
		select {
		case f := <-s.pcmCh:
			got = append(got, f[0])
		default:
		}
	}
	want := []int16{100, 101, 102}
	if len(got) != len(want) {
		t.Fatalf("输出帧数 %d，期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 帧 %d，期望 %d", i, got[i], want[i])
		}
	}
}

// 缺口过大时应跳过而不是永久卡住。
func TestJitterBufferSkipsLargeGap(t *testing.T) {
	s := &Session{
		cfg:   Config{PayloadType: CodecPCMU, JitterDepth: 4},
		jbuf:  map[uint16]rtpFrame{},
		pcmCh: make(chan []int16, 32),
	}
	s.putFrame(100, []int16{100})
	s.putFrame(150, []int16{150}) // 缺口 49 帧，远超深度

	n := len(s.pcmCh)
	if n < 1 {
		t.Fatalf("大缺口后应有帧输出，实际 %d", n)
	}
}

// 太旧的帧应被丢弃。
func TestJitterBufferDropsOld(t *testing.T) {
	s := &Session{
		cfg:   Config{PayloadType: CodecPCMU, JitterDepth: 8},
		jbuf:  map[uint16]rtpFrame{},
		pcmCh: make(chan []int16, 32),
	}
	s.putFrame(100, []int16{1})
	s.putFrame(99, []int16{2}) // 旧帧
	<-s.pcmCh
	if len(s.pcmCh) != 0 {
		t.Error("旧帧不应被输出")
	}
}

// 序列号回绕时的比较。
func TestSeqWrap(t *testing.T) {
	if !seqAfter(1, 65535) {
		t.Error("1 应在 65535 之后")
	}
	if !seqBefore(65535, 1) {
		t.Error("65535 应在 1 之前")
	}
}
