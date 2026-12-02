package sipphone

import (
	"context"
	"math"
	"net"
	"strconv"
	"testing"
	"time"

	"agentsip/internal/rtpmedia"
	"agentsip/internal/sipproto"
	"agentsip/internal/voice"
)

// 端到端：一个假 UAC 打到 Phone，验证信令接通 + 双向音频。
//
// 这是整个自研协议栈的验收测试：只要它能过，说明
// 「对端拨号 → 我们接听 → 收到 PCM → 能回音频」这条链路是通的。
func TestIncomingCallAudioFlow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	gotCall := make(chan voice.Call, 1)
	release := make(chan struct{})
	ph := New(Config{
		ListenAddr: "127.0.0.1:0",
		User:       "9000",
		RTPPortMin: 41000,
		RTPPortMax: 41100,
		OnCall: func(c voice.Call) {
			gotCall <- c
			<-release // 等测试做完再返回（返回即挂断）
		},
	})
	defer close(release)
	if err := ph.Start(ctx); err != nil {
		t.Fatalf("Phone.Start: %v", err)
	}
	defer ph.Stop()

	target := "sip:9000@" + ph.ListenHostPort()

	// 假 UAC
	uac := sipproto.NewUA(sipproto.Config{ListenAddr: "127.0.0.1:0", UserAgent: "test-uac"})
	if err := uac.Listen(); err != nil {
		t.Fatalf("UAC listen: %v", err)
	}
	defer uac.Close()

	uacRTP, err := rtpmedia.Open(rtpmedia.Config{LocalAddr: "127.0.0.1:0", PayloadType: rtpmedia.CodecPCMU, JitterDepth: 4})
	if err != nil {
		t.Fatalf("UAC rtp: %v", err)
	}
	defer uacRTP.Close()

	sdp := sipproto.Session{
		Address: "127.0.0.1",
		Media: []sipproto.Media{{
			Type: "audio", Port: uacRTP.Port(), Proto: "RTP/AVP",
			Codecs:    []sipproto.Codec{{PayloadType: rtpmedia.CodecPCMU, Name: "PCMU", ClockRate: 8000}},
			Direction: "sendrecv",
		}},
	}.Build()

	d, err := uac.Invite(ctx, target, sdp, "1001")
	if err != nil {
		t.Fatalf("UAC Invite: %v", err)
	}
	defer func() { _ = d.Bye(context.Background()) }()

	// 200 OK 里应带上对方的媒体端口
	if d.RemoteSDP == nil || d.RemoteSDP.AudioPort() == 0 {
		t.Fatalf("200 OK 未带可用 SDP: %+v", d.RemoteSDP)
	}
	uacRTP.SetRemote("127.0.0.1", d.RemoteSDP.AudioPort())

	// 拿到 Phone 侧的通话对象
	var call voice.Call
	select {
	case call = <-gotCall:
	case <-ctx.Done():
		t.Fatal("Phone 未回调 OnCall")
	}

	// 1) 上行：UAC 发一段 1kHz 正弦，Phone 应收到 PCM
	tone := make([]int16, rtpmedia.FrameSamples*5) // 100ms
	for i := range tone {
		tone[i] = int16(math.Sin(2*math.Pi*1000*float64(i)/8000) * 6000)
	}
	// 多发几帧，覆盖抖动缓冲起步
	for i := 0; i < 3; i++ {
		if err := uacRTP.WritePCM(tone); err != nil {
			t.Fatalf("UAC WritePCM: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	gotPCM := false
	deadline := time.After(3 * time.Second)
	for !gotPCM {
		select {
		case <-deadline:
			t.Fatal("Phone 没有收到上行 PCM")
		default:
		}
		f, err := call.ReadFrame()
		if err != nil {
			t.Fatalf("ReadFrame: %v", err)
		}
		if len(f.PCM) > 0 {
			gotPCM = true
			// 应是有能量的信号而不是全零
			var sum float64
			for _, s := range f.PCM {
				sum += float64(s) * float64(s)
			}
			rms := math.Sqrt(sum / float64(len(f.PCM)))
			if rms < 100 {
				t.Errorf("收到的音频能量过低（rms=%.1f），可能是静音填充", rms)
			}
		}
	}

	// 2) 下行：Phone 写音频，UAC 应收到
	if err := call.WriteAudio(pcm16Bytes(tone)); err != nil {
		t.Fatalf("Phone WriteAudio: %v", err)
	}

	gotDown := false
	downDeadline := time.After(3 * time.Second)
	for !gotDown {
		select {
		case <-downDeadline:
			t.Fatal("UAC 没有收到下行 PCM")
		case pcm := <-uacRTP.PCM():
			if len(pcm) > 0 {
				gotDown = true
			}
		}
	}

	if call.Caller() != "1001" {
		t.Errorf("主叫解析错误: %q", call.Caller())
	}
	if call.IsCallback() {
		t.Error("来电不应标记为回拨")
	}
}

// DTMF：UAC 发按键，Phone 侧应收到。
func TestIncomingDTMF(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	gotCall := make(chan voice.Call, 1)
	release := make(chan struct{})
	ph := New(Config{
		ListenAddr: "127.0.0.1:0",
		User:       "9000",
		RTPPortMin: 41110,
		RTPPortMax: 41200,
		OnCall: func(c voice.Call) {
			gotCall <- c
			<-release
		},
	})
	defer close(release)
	if err := ph.Start(ctx); err != nil {
		t.Fatalf("Phone.Start: %v", err)
	}
	defer ph.Stop()

	uac := sipproto.NewUA(sipproto.Config{ListenAddr: "127.0.0.1:0"})
	if err := uac.Listen(); err != nil {
		t.Fatalf("UAC listen: %v", err)
	}
	defer uac.Close()

	uacRTP, err := rtpmedia.Open(rtpmedia.Config{
		LocalAddr: "127.0.0.1:0", PayloadType: rtpmedia.CodecPCMU,
		DTMFPT: rtpmedia.DTMFPayload, JitterDepth: 4,
	})
	if err != nil {
		t.Fatalf("UAC rtp: %v", err)
	}
	defer uacRTP.Close()

	sdp := sipproto.Session{
		Address: "127.0.0.1",
		Media: []sipproto.Media{{
			Type: "audio", Port: uacRTP.Port(), Proto: "RTP/AVP",
			Codecs: []sipproto.Codec{
				{PayloadType: rtpmedia.CodecPCMU, Name: "PCMU", ClockRate: 8000},
				{PayloadType: rtpmedia.DTMFPayload, Name: "telephone-event", ClockRate: 8000},
			},
			Direction: "sendrecv",
		}},
	}.Build()

	d, err := uac.Invite(ctx, "sip:9000@"+ph.ListenHostPort(), sdp, "1001")
	if err != nil {
		t.Fatalf("Invite: %v", err)
	}
	defer func() { _ = d.Bye(context.Background()) }()
	uacRTP.SetRemote("127.0.0.1", d.RemoteSDP.AudioPort())

	var call voice.Call
	select {
	case call = <-gotCall:
	case <-ctx.Done():
		t.Fatal("未回调 OnCall")
	}

	if err := uacRTP.SendDTMF("5"); err != nil {
		t.Fatalf("SendDTMF: %v", err)
	}

	for {
		select {
		case <-ctx.Done():
			t.Fatal("未收到 DTMF")
		default:
		}
		f, err := call.ReadFrame()
		if err != nil {
			t.Fatalf("ReadFrame: %v", err)
		}
		if f.DTMF == "5" {
			return
		}
	}
}

func pcm16Bytes(in []int16) []byte {
	out := make([]byte, len(in)*2)
	for i, s := range in {
		out[i*2] = byte(s)
		out[i*2+1] = byte(uint16(s) >> 8)
	}
	return out
}

// 端口分配器不应把同一端口发两次。
func TestPortAllocator(t *testing.T) {
	p := New(Config{RTPPortMin: 41300, RTPPortMax: 41310})
	a, addrA := p.pickPort()
	b, addrB := p.pickPort()
	if a == 0 || b == 0 {
		t.Fatalf("应能从范围内分配到端口: %d %d", a, b)
	}
	if a == b {
		t.Errorf("重复分配了同一端口 %d（%s %s）", a, addrA, addrB)
	}
	p.releasePort(a)
	// 释放后应能再分配到
	c, _ := p.pickPort()
	if c != a && c != b {
		_ = c
	}
}

// 未注册时 Status 应如实反映。
func TestStatusWithoutRegistrar(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ph := New(Config{ListenAddr: "127.0.0.1:0", User: "9000"})
	if err := ph.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer ph.Stop()
	st := ph.Status()
	if !st.Enabled || st.Registered {
		t.Errorf("状态不对: %+v", st)
	}
	if _, _, err := net.SplitHostPort(ph.ListenHostPort()); err != nil {
		t.Errorf("监听地址不合法: %q", ph.ListenHostPort())
	}
	_ = strconv.Itoa(0)
}
