package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nowqsvrmcompanion/secrets"
	"nowqsvrmcompanion/settings"
)

// VoicevoxStyleInfo 描述 VOICEVOX 的一个说话人风格。
type VoicevoxStyleInfo struct {
	SpeakerName string `json:"speakerName"`
	StyleName   string `json:"styleName"`
	StyleID     int    `json:"styleId"`
}

// ListVoicevoxStyles 枚举本地 VOICEVOX 引擎的说话人与风格。
func (v *VoiceService) ListVoicevoxStyles() ([]VoicevoxStyleInfo, error) {
	settings.RLock()
	vs := v.cfg.Voice
	settings.RUnlock()
	vs.Normalize()
	base := strings.TrimRight(vs.Voicevox.URL, "/")

	data, err := httpGetBytes(base+"/speakers", 8*time.Second)
	if err != nil {
		return nil, fmt.Errorf("连接 VOICEVOX 失败: %w", err)
	}
	var speakers []struct {
		Name   string `json:"name"`
		Styles []struct {
			Name string `json:"name"`
			ID   int    `json:"id"`
		} `json:"styles"`
	}
	if err := json.Unmarshal(data, &speakers); err != nil {
		return nil, fmt.Errorf("解析 VOICEVOX 引擎数据失败: %w", err)
	}

	out := make([]VoicevoxStyleInfo, 0, 32)
	for _, sp := range speakers {
		for _, st := range sp.Styles {
			out = append(out, VoicevoxStyleInfo{SpeakerName: sp.Name, StyleName: st.Name, StyleID: st.ID})
		}
	}
	return out, nil
}

// synthOpenAI 调用 OpenAI 兼容 /v1/audio/speech 合成 WAV。
func (v *VoiceService) synthOpenAI(text string, vs settings.VoiceSettings) ([]byte, error) {
	key, err := secrets.Decrypt(vs.OpenAI.APIKey)
	if err != nil {
		return nil, fmt.Errorf("TTS 密钥解密失败: %w", err)
	}
	if strings.TrimSpace(key) == "" {
		return nil, fmt.Errorf("云端 TTS 未配置 API Key")
	}

	payload, err := json.Marshal(map[string]any{
		"model":           vs.OpenAI.Model,
		"input":           text,
		"voice":           vs.OpenAI.Voice,
		"response_format": "wav",
		"speed":           clampRate(vs.Rate),
	})
	if err != nil {
		return nil, err
	}

	base := strings.TrimRight(vs.OpenAI.BaseURL, "/")
	req, err := http.NewRequest(http.MethodPost, base+"/v1/audio/speech", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	data, err := doRequest(req, 90*time.Second, 64<<20)
	if err != nil {
		return nil, fmt.Errorf("云端 TTS 失败: %w", err)
	}
	return data, nil
}

// synthVoicevox 调用本地 VOICEVOX 引擎（audio_query → synthesis）合成 WAV。
func (v *VoiceService) synthVoicevox(text string, vs settings.VoiceSettings) ([]byte, error) {
	base := strings.TrimRight(vs.Voicevox.URL, "/")
	speaker := strconv.Itoa(vs.Voicevox.StyleID)

	q := url.Values{}
	q.Set("text", text)
	q.Set("speaker", speaker)
	query, err := httpGetBytes(base+"/audio_query?"+q.Encode(), 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("VOICEVOX 音频查询失败: %w", err)
	}
	// 应用语速
	var qj map[string]any
	if err := json.Unmarshal(query, &qj); err == nil {
		qj["speedScale"] = clampRate(vs.Rate)
		if b, err := json.Marshal(qj); err == nil {
			query = b
		}
	}

	sq := url.Values{}
	sq.Set("speaker", speaker)
	req, err := http.NewRequest(http.MethodPost, base+"/synthesis?"+sq.Encode(), bytes.NewReader(query))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	wav, err := doRequest(req, 120*time.Second, 64<<20)
	if err != nil {
		return nil, fmt.Errorf("VOICEVOX 合成失败: %w", err)
	}
	return wav, nil
}

func httpGetBytes(target string, timeout time.Duration) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	return doRequest(req, timeout, 32<<20)
}

func doRequest(req *http.Request, timeout time.Duration, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req = req.WithContext(ctx)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet(string(data)))
	}
	return data, nil
}

func snippet(s string) string {
	s = strings.TrimSpace(s)
	// 按 rune 截断，避免把多字节 UTF-8 字符切成半个产生乱码。
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}

// clampRate 将语速限制在 0.5-2.0（默认 1.0）。
func clampRate(rate float64) float64 {
	if rate <= 0 {
		return 1
	}
	if rate < 0.5 {
		return 0.5
	}
	if rate > 2 {
		return 2
	}
	return rate
}
