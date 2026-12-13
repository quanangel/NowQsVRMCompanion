package voice

import (
	"encoding/base64"
	"log"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/settings"
)

// VoiceInfo 描述一个已安装的 SAPI 语音。
type VoiceInfo struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	Gender  string `json:"gender"`
}

// VoiceService 负责 TTS 语音合成（SAPI / OpenAI 兼容 / VOICEVOX），
// 音频以 WAV 事件交给主窗口播放（便于 AnalyserNode 驱动口型）。
type VoiceService struct {
	// App 由 main 装配期注入（wails 应用实例晚于服务构造创建）。
	App          *application.App
	cfg          *settings.Config
	mu           sync.Mutex
	voices       []VoiceInfo
	voicesLoaded bool
}

// NewVoiceService 构造 TTS 服务（App 由 main 装配期注入）。
func NewVoiceService(cfg *settings.Config) *VoiceService {
	return &VoiceService{cfg: cfg}
}

// SpeechAudioEvent 合成结果（base64 WAV），主窗口负责播放与口型。
type SpeechAudioEvent struct {
	Base64 string `json:"base64"`
	Mime   string `json:"mime"`
	Volume int    `json:"volume"`
}

// ListVoices 枚举已安装语音（缓存，refresh=true 强制刷新）。
func (v *VoiceService) ListVoices(refresh bool) ([]VoiceInfo, error) {
	v.mu.Lock()
	if v.voicesLoaded && !refresh {
		cached := v.voices
		v.mu.Unlock()
		return cached, nil
	}
	v.mu.Unlock()

	out, err := platform.OutputWithTimeout(listVoicesCmd(), 15*time.Second)
	if err != nil {
		return nil, i18n.E("err.listVoices", err)
	}
	list := parseVoices(out)

	v.mu.Lock()
	v.voices = list
	v.voicesLoaded = true
	v.mu.Unlock()
	return list, nil
}

// Speak 合成语音并通过 voice:audio 事件交给主窗口播放；播放前先发 voice:stop 打断上一条。
func (v *VoiceService) Speak(text string) error {
	if text == "" {
		return nil
	}
	settings.RLock()
	vs := v.cfg.Voice
	settings.RUnlock()
	vs.Normalize()
	log.Printf("[TTS] Speak provider=%s len=%d vol=%d", vs.Provider, len(text), vs.Volume)

	if v.App == nil {
		return i18n.E("err.appNotReady")
	}
	v.App.Event.Emit("voice:stop", struct{}{})

	data, err := v.synthesize(text, vs)
	if err != nil {
		log.Printf("[TTS] provider=%s failed: %v", vs.Provider, err)
		return err
	}
	if len(data) == 0 {
		return i18n.E("err.ttsEmpty")
	}
	log.Printf("[TTS] synthesized %d bytes", len(data))
	v.App.Event.Emit("voice:audio", SpeechAudioEvent{
		Base64: base64.StdEncoding.EncodeToString(data),
		Mime:   "audio/wav",
		Volume: vs.Volume,
	})
	return nil
}

func (v *VoiceService) synthesize(text string, vs settings.VoiceSettings) ([]byte, error) {
	switch vs.Provider {
	case "openai":
		return v.synthOpenAI(text, vs)
	case "voicevox":
		return v.synthVoicevox(text, vs)
	default:
		return v.synthSAPI(text, vs)
	}
}

// synthSAPI 用 System.Speech 把语音写成临时 WAV 文件后读回。
func (v *VoiceService) synthSAPI(text string, vs settings.VoiceSettings) ([]byte, error) {
	f, err := os.CreateTemp("", "vrm-tts-*.wav")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_ = f.Close()
	defer func() { _ = os.Remove(path) }()

	handle, err := platform.StartProcess(sapiSynthCmd(path, vs.SAPI.VoiceName, vs.Rate), text)
	if err != nil {
		return nil, i18n.E("err.sapiStart", err)
	}
	// 限时等待，避免 PowerShell/System.Speech 卡死导致 Speak 永久阻塞。
	done := make(chan error, 1)
	go func() { done <- handle.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return nil, i18n.E("err.sapiSynth", err)
		}
	case <-time.After(60 * time.Second):
		_ = handle.Kill()
		return nil, i18n.E("err.sapiTimeout")
	}
	return os.ReadFile(path)
}

func (v *VoiceService) Stop() {
	if v.App != nil {
		v.App.Event.Emit("voice:stop", struct{}{})
	}
}
