package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vrm-companion/llm"
	"vrm-companion/settings"
)

type listenState struct {
	cancelled atomic.Bool
}

// AsrRecognizer 描述一个可用的语音识别引擎。
type AsrRecognizer struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	ID      string `json:"id"`
}

// AsrService 使用 Windows SAPI 听写做语音输入（零依赖），并支持云端 Whisper 方言识别。
type AsrService struct {
	cfg    *settings.Config
	gw     *llm.Gateway
	mu     sync.Mutex
	cmd    processHandle
	cur    *listenState
	rec    []AsrRecognizer
	loaded bool
}

func NewAsrService(cfg *settings.Config, gw *llm.Gateway) *AsrService {
	return &AsrService{cfg: cfg, gw: gw}
}

// TranscribeRequest 云端识别的请求体（音频由 WebView 端录音）。
type TranscribeRequest struct {
	AudioBase64 string `json:"audioBase64"`
	MimeType    string `json:"mimeType"`
	ProviderID  string `json:"providerId"`
	Model       string `json:"model"`
	Language    string `json:"language"`
}

// TranscribeCloud 把录音发送到 OpenAI 兼容 /v1/audio/transcriptions（Whisper / SenseVoice），
// 支持粤语等方言（language=yue）。
func (s *AsrService) TranscribeCloud(req TranscribeRequest) (string, error) {
	vs := s.cfg.Voice
	vs.Normalize()

	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = vs.ASRCloudProvider
	}
	base, key, ok := s.gw.ResolveCloud(providerID)
	if !ok {
		return "", fmt.Errorf("云端识别不可用：Provider「%s」不是云端服务（请在 设置 → 语音输入 选择云端 Provider，或改用本地 SAPI）", providerID)
	}
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("云端识别不可用：Provider「%s」未配置 API Key（设置 → 对话通道）", providerID)
	}

	audio, err := base64.StdEncoding.DecodeString(req.AudioBase64)
	if err != nil || len(audio) == 0 {
		return "", fmt.Errorf("录音数据无效")
	}
	if len(audio) > 32<<20 {
		return "", fmt.Errorf("录音过大")
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = vs.ASRModel
	}
	language := strings.TrimSpace(req.Language)
	if language == "" {
		language = vs.ASRLanguage
	}
	// Whisper 系列将粤语归入中文（不接受 yue 语言码，会 400）
	if language == "yue" && strings.HasPrefix(strings.ToLower(model), "whisper") {
		language = "zh"
	}
	mime := strings.TrimSpace(req.MimeType)
	if mime == "" {
		mime = "audio/webm"
	}
	ext := ".webm"
	if strings.Contains(mime, "wav") {
		ext = ".wav"
	} else if strings.Contains(mime, "ogg") {
		ext = ".ogg"
	} else if strings.Contains(mime, "mp4") || strings.Contains(mime, "m4a") {
		ext = ".m4a"
	} else if strings.Contains(mime, "mpeg") || strings.Contains(mime, "mp3") {
		ext = ".mp3"
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "audio"+ext)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(audio); err != nil {
		return "", err
	}
	_ = w.WriteField("model", model)
	_ = w.WriteField("response_format", "json")
	if language != "" && language != "auto" {
		_ = w.WriteField("language", language)
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	httpReq, err := http.NewRequest(http.MethodPost, strings.TrimRight(base, "/")+"/v1/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", w.FormDataContentType())
	httpReq.Header.Set("Authorization", "Bearer "+key)

	data, err := doRequest(httpReq, 90*time.Second, 8<<20)
	if err != nil {
		return "", fmt.Errorf("云端识别失败: %w", err)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("解析识别结果失败: %w", err)
	}
	text := strings.TrimSpace(out.Text)
	log.Printf("[ASR] cloud model=%s lang=%s textLen=%d", model, language, len(text))
	return text, nil
}

// ListRecognizers 枚举已安装的语音识别引擎（缓存，refresh=true 强制刷新）。
func (s *AsrService) ListRecognizers(refresh bool) ([]AsrRecognizer, error) {
	s.mu.Lock()
	if s.loaded && !refresh {
		cached := s.rec
		s.mu.Unlock()
		return cached, nil
	}
	s.mu.Unlock()

	out, err := asrRecognizersCmd().Output()
	if err != nil {
		return nil, fmt.Errorf("枚举识别引擎失败: %w", err)
	}
	var list []AsrRecognizer
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		parts := strings.Split(line, "|")
		if len(parts) < 3 {
			continue
		}
		list = append(list, AsrRecognizer{
			Name:    strings.TrimSpace(parts[0]),
			Culture: strings.TrimSpace(parts[1]),
			ID:      strings.TrimSpace(parts[2]),
		})
	}

	s.mu.Lock()
	s.rec = list
	s.loaded = true
	s.mu.Unlock()
	return list, nil
}

// Listen 录音并做一次听写识别（最长 seconds 秒，静音/超时返回空字符串）。
// 主动取消（StopListening）时返回空字符串 + nil，不视为错误。
func (s *AsrService) Listen(seconds int) (string, error) {
	if seconds <= 0 || seconds > 60 {
		seconds = 15
	}
	id := strings.TrimSpace(s.cfg.Voice.ASRRecognizer)

	// 结束上一轮（若存在），并让它按“取消”收尾
	s.mu.Lock()
	if s.cmd != nil {
		if s.cur != nil {
			s.cur.cancelled.Store(true)
		}
		_ = s.cmd.Kill()
		s.cmd = nil
	}
	s.mu.Unlock()

	cmd := asrListenCmd(id, seconds)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动语音识别失败: %w", err)
	}
	log.Printf("[ASR] listen id=%q seconds=%d", id, seconds)

	st := &listenState{}
	handle := &cmdHandle{cmd: cmd}
	s.mu.Lock()
	s.cmd = handle
	s.cur = st
	s.mu.Unlock()

	out, readErr := io.ReadAll(stdout)
	waitErr := cmd.Wait()

	s.mu.Lock()
	if s.cur == st {
		s.cur = nil
		s.cmd = nil
	}
	s.mu.Unlock()

	if st.cancelled.Load() {
		return "", nil
	}
	if readErr != nil {
		return "", readErr
	}
	if waitErr != nil {
		log.Printf("[ASR] wait err=%v stderr=%s", waitErr, snippet(stderr.String()))
		return "", waitErr
	}
	text := strings.TrimSpace(string(out))
	if text == "" && stderr.Len() > 0 {
		log.Printf("[ASR] empty result stderr=%s", snippet(stderr.String()))
	}
	log.Printf("[ASR] text=%q", text)
	return text, nil
}

func (s *AsrService) StopListening() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil {
		if s.cur != nil {
			s.cur.cancelled.Store(true)
		}
		_ = s.cmd.Kill()
		s.cmd = nil
		s.cur = nil
	}
}
