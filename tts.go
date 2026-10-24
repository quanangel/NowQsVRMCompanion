package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"vrm-companion/secrets"
	"vrm-companion/settings"
)

// VoicevoxStyleInfo 描述 VOICEVOX 的一个说话人风格。
type VoicevoxStyleInfo struct {
	SpeakerName string `json:"speakerName"`
	StyleName   string `json:"styleName"`
	StyleID     int    `json:"styleId"`
}

// ListVoicevoxStyles 枚举本地 VOICEVOX 引擎的说话人与风格。
func (v *VoiceService) ListVoicevoxStyles() ([]VoicevoxStyleInfo, error) {
	vs := v.cfg.Voice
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

// speakOpenAI 调用 OpenAI 兼容 /v1/audio/speech 合成 WAV 并播放。
func (v *VoiceService) speakOpenAI(text string, vs settings.VoiceSettings) error {
	key, err := secrets.Decrypt(vs.OpenAI.APIKey)
	if err != nil {
		return fmt.Errorf("TTS 密钥解密失败: %w", err)
	}
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("云端 TTS 未配置 API Key")
	}

	payload, err := json.Marshal(map[string]any{
		"model":           vs.OpenAI.Model,
		"input":           text,
		"voice":           vs.OpenAI.Voice,
		"response_format": "wav",
	})
	if err != nil {
		return err
	}

	base := strings.TrimRight(vs.OpenAI.BaseURL, "/")
	req, err := http.NewRequest(http.MethodPost, base+"/v1/audio/speech", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	data, err := doRequest(req, 90*time.Second, 64<<20)
	if err != nil {
		return fmt.Errorf("云端 TTS 失败: %w", err)
	}
	return v.playWav(data, vs.Volume)
}

// speakVoicevox 调用本地 VOICEVOX 引擎（audio_query → synthesis）合成 WAV 并播放。
func (v *VoiceService) speakVoicevox(text string, vs settings.VoiceSettings) error {
	base := strings.TrimRight(vs.Voicevox.URL, "/")
	speaker := strconv.Itoa(vs.Voicevox.StyleID)

	q := url.Values{}
	q.Set("text", text)
	q.Set("speaker", speaker)
	query, err := httpGetBytes(base+"/audio_query?"+q.Encode(), 30*time.Second)
	if err != nil {
		return fmt.Errorf("VOICEVOX 音频查询失败: %w", err)
	}

	sq := url.Values{}
	sq.Set("speaker", speaker)
	req, err := http.NewRequest(http.MethodPost, base+"/synthesis?"+sq.Encode(), bytes.NewReader(query))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	wav, err := doRequest(req, 120*time.Second, 64<<20)
	if err != nil {
		return fmt.Errorf("VOICEVOX 合成失败: %w", err)
	}
	return v.playWav(wav, vs.Volume)
}

// playWav 写入临时 WAV（按音量缩放 PCM）并阻塞播放。
func (v *VoiceService) playWav(data []byte, volume int) error {
	if len(data) == 0 {
		return fmt.Errorf("TTS 返回空音频")
	}
	data = scaleWavVolume(data, volume)

	f, err := os.CreateTemp("", "vrm-tts-*.wav")
	if err != nil {
		return err
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	defer func() { _ = os.Remove(path) }()

	handle, err := startCmd(playWavCmd(path))
	if err != nil {
		return fmt.Errorf("启动音频播放失败: %w", err)
	}
	return v.waitHandle(handle)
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
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

// scaleWavVolume 按 volume(0-100) 缩放 16-bit PCM WAV 数据；其他格式原样返回。
func scaleWavVolume(data []byte, volume int) []byte {
	if volume >= 100 {
		return data
	}
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return data
	}
	if volume < 0 {
		volume = 0
	}

	pos := 12
	bits := 0
	dataOff, dataLen := 0, 0
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		body := pos + 8
		if size < 0 || body+size > len(data) {
			if id == "data" {
				dataOff, dataLen = body, len(data)-body
			}
			break
		}
		if id == "fmt " && size >= 16 {
			bits = int(binary.LittleEndian.Uint16(data[body+14 : body+16]))
		}
		if id == "data" {
			dataOff, dataLen = body, size
			break
		}
		pos = body + size + size%2
	}
	if bits != 16 || dataOff == 0 || dataLen <= 0 {
		return data
	}

	scale := float64(volume) / 100
	end := dataOff + dataLen
	if end > len(data) {
		end = len(data)
	}
	for i := dataOff; i+1 < end; i += 2 {
		s := int16(binary.LittleEndian.Uint16(data[i : i+2]))
		n := int32(float64(s) * scale)
		if n > 32767 {
			n = 32767
		}
		if n < -32768 {
			n = -32768
		}
		binary.LittleEndian.PutUint16(data[i:i+2], uint16(int16(n)))
	}
	return data
}
