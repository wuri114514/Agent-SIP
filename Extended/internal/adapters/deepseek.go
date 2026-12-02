package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

// DeepSeek 的语音工具 API（不属于 OpenAI 兼容协议）：
//
//	POST {base}/tools/asr   multipart，字段 file，返回 {"text": ...}
//	POST {base}/tools/tts   JSON {text, voice_id, format}，返回音频字节
//
// base 默认 https://api.deepseek.com/v1，所以实际地址是
// https://api.deepseek.com/v1/tools/asr。

// DefaultDeepSeekBase 是 DeepSeek 工具 API 的默认基址。
const DefaultDeepSeekBase = "https://api.deepseek.com/v1"

// DeepSeekASR 是 DeepSeek 语音识别适配器。
type DeepSeekASR struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// Transcribe 实现 pipeline.Transcriber。
//
// wav 必须是 16 位 PCM WAV；DeepSeek 支持 8k/16k/22.05k/24k/32k/44.1k/48k，
// 本项目统一送 16k 单声道。
func (d *DeepSeekASR) Transcribe(ctx context.Context, wav []byte) (string, error) {
	base := NormalizeBase(firstNonEmpty(d.BaseURL, DefaultDeepSeekBase))

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "utterance.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/tools/asr", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+d.APIKey)

	client := d.HTTP
	if client == nil {
		client = sharedClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("asr(deepseek): http %d: %s", resp.StatusCode, truncate(raw))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("asr(deepseek): decode: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}

// DeepSeekTTS 是 DeepSeek 语音合成适配器。
type DeepSeekTTS struct {
	BaseURL string
	APIKey  string
	// Voice 是 voice_id：stella（女声，默认）/ tide（男声）
	Voice string
	HTTP  *http.Client
}

// Speak 实现 pipeline.Synthesizer，返回 WAV 字节。
func (d *DeepSeekTTS) Speak(ctx context.Context, text string) ([]byte, error) {
	base := NormalizeBase(firstNonEmpty(d.BaseURL, DefaultDeepSeekBase))
	voice := strings.TrimSpace(d.Voice)
	if voice == "" {
		voice = "stella"
	}
	payload := map[string]any{
		"text":     text,
		"voice_id": voice,
		"format":   "wav", // 直接给 WAV，调用方无需再解码
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/tools/tts", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+d.APIKey)

	client := d.HTTP
	if client == nil {
		client = sharedClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("tts(deepseek): http %d: %s", resp.StatusCode, truncate(raw))
	}
	if len(raw) < 44 || string(raw[0:4]) != "RIFF" {
		return nil, fmt.Errorf("tts(deepseek): 返回的不是 WAV（%d 字节）", len(raw))
	}
	return raw, nil
}

// firstNonEmpty 返回第一个非空字符串。
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
