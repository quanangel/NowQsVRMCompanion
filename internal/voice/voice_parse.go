package voice

import "strings"

// 语音列表解析器：纯函数、无平台依赖，便于在任意平台单测。
// 各平台 proc_*.go 的 parseVoices 指向对应实现；services.go ListVoices 统一调用。

// parsePipeVoices 解析「name|culture|gender」行（Windows PowerShell 枚举输出）。
func parsePipeVoices(out []byte) []VoiceInfo {
	var list []VoiceInfo
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 3 {
			continue
		}
		list = append(list, VoiceInfo{
			Name:    strings.TrimSpace(parts[0]),
			Culture: strings.TrimSpace(parts[1]),
			Gender:  strings.TrimSpace(parts[2]),
		})
	}
	return list
}

// parseSayVoices 解析 macOS `say -v ?` 输出，形如：
//
//	Alex                en_US    # Most people recognize me by my voice.
//
// 语音名无空格；性别未知记 Unknown。
func parseSayVoices(out []byte) []VoiceInfo {
	var list []VoiceInfo
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		list = append(list, VoiceInfo{
			Name:    fields[0],
			Culture: fields[1],
			Gender:  "Unknown",
		})
	}
	return list
}

// parseEspeakVoices 解析 `espeak-ng --voices` 输出（首行表头）：
//
//	Pty Language Age/Gender VoiceName File Other Languages
//	 5  en-gb    M          english-mb-en1 mbrola/en1/en1 ...
//
// Age/Gender 列可能带修饰符（如 !M），取其中首个 M/F；无则 Unknown。
func parseEspeakVoices(out []byte) []VoiceInfo {
	var list []VoiceInfo
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] == "Pty" {
			continue
		}
		gender := "Unknown"
		for _, c := range fields[2] {
			if c == 'M' || c == 'F' {
				gender = string(c)
				break
			}
		}
		list = append(list, VoiceInfo{
			Name:    fields[3],
			Culture: fields[1],
			Gender:  gender,
		})
	}
	return list
}
