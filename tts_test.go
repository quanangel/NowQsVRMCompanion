package main

import (
	"encoding/binary"
	"testing"
)

func buildWav(samples []int16) []byte {
	dataLen := len(samples) * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], 24000)
	binary.LittleEndian.PutUint32(buf[28:32], 48000)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(s))
	}
	return buf
}

func TestScaleWavVolume(t *testing.T) {
	wav := buildWav([]int16{10000, -10000, 0, 32767, -32768})

	half := scaleWavVolume(append([]byte(nil), wav...), 50)
	got := []int16{
		int16(binary.LittleEndian.Uint16(half[44:46])),
		int16(binary.LittleEndian.Uint16(half[46:48])),
		int16(binary.LittleEndian.Uint16(half[48:50])),
		int16(binary.LittleEndian.Uint16(half[50:52])),
		int16(binary.LittleEndian.Uint16(half[52:54])),
	}
	want := []int16{5000, -5000, 0, 16383, -16384}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sample %d: got %d want %d", i, got[i], want[i])
		}
	}

	mute := scaleWavVolume(append([]byte(nil), wav...), 0)
	for i := 44; i < len(mute); i += 2 {
		if binary.LittleEndian.Uint16(mute[i:i+2]) != 0 {
			t.Fatalf("mute sample at %d not zero", i)
		}
	}

	full := scaleWavVolume(append([]byte(nil), wav...), 100)
	if string(full) != string(wav) {
		t.Fatal("volume 100 should keep data unchanged")
	}

	notWav := scaleWavVolume([]byte("hello world"), 50)
	if string(notWav) != "hello world" {
		t.Fatal("non-wav data should pass through")
	}
}
