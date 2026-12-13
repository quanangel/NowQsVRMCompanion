package voice

import "testing"

func TestParsePipeVoices(t *testing.T) {
	out := []byte("Microsoft Huihui|zh-CN|Female\r\nMicrosoft Zira|en-US|Female\r\n\r\nbadline\r\n")
	list := parsePipeVoices(out)
	if len(list) != 2 {
		t.Fatalf("len = %d, want 2", len(list))
	}
	if list[0].Name != "Microsoft Huihui" || list[0].Culture != "zh-CN" || list[0].Gender != "Female" {
		t.Fatalf("first = %+v", list[0])
	}
}

func TestParseSayVoices(t *testing.T) {
	out := []byte("Alex                en_US    # Most people recognize me by my voice.\n" +
		"Samantha            en_US    # Hello, my name is Samantha.\n" +
		"Ting-Ting           zh_CN    # 你好，我叫婷婷。\n" +
		"\n")
	list := parseSayVoices(out)
	if len(list) != 3 {
		t.Fatalf("len = %d, want 3", len(list))
	}
	if list[0].Name != "Alex" || list[0].Culture != "en_US" || list[0].Gender != "Unknown" {
		t.Fatalf("first = %+v", list[0])
	}
	if list[2].Name != "Ting-Ting" || list[2].Culture != "zh_CN" {
		t.Fatalf("third = %+v", list[2])
	}
}

func TestParseEspeakVoices(t *testing.T) {
	out := []byte("Pty Language Age/Gender VoiceName File Other Languages\n" +
		" 5  en-gb    M          english-mb-en1 mbrola/en1/en1\n" +
		" 5  zh       !F         chinese-mb-cn1 mbrola/cn1/cn1\n" +
		" 5  en-us    --         english-us espeak-ng-data/en-us\n" +
		"\n")
	list := parseEspeakVoices(out)
	if len(list) != 3 {
		t.Fatalf("len = %d, want 3", len(list))
	}
	if list[0].Name != "english-mb-en1" || list[0].Culture != "en-gb" || list[0].Gender != "M" {
		t.Fatalf("first = %+v", list[0])
	}
	if list[1].Gender != "F" {
		t.Fatalf("second gender = %q, want F", list[1].Gender)
	}
	if list[2].Gender != "Unknown" {
		t.Fatalf("third gender = %q, want Unknown", list[2].Gender)
	}
}

func TestParseVoicesEmpty(t *testing.T) {
	for _, parse := range []func([]byte) []VoiceInfo{parsePipeVoices, parseSayVoices, parseEspeakVoices} {
		if list := parse(nil); len(list) != 0 {
			t.Fatalf("empty input yielded %d entries", len(list))
		}
	}
}
