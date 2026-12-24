package audio

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestGeneratePCMAndEncodeWAV(t *testing.T) {
	tones := []Tone{
		{FreqHz: 200, Duration: 100 * time.Millisecond, Volume: 0.5},
		{FreqHz: 300, Duration: 100 * time.Millisecond, Volume: 0.5},
	}
	pcm := GeneratePCM(tones)
	expectedSamples := int(float64(SampleRate)*0.1) * 2
	expectedBytes := expectedSamples * BitDepth
	if len(pcm) != expectedBytes {
		t.Fatalf("expected %d PCM bytes, got %d", expectedBytes, len(pcm))
	}

	// Verify non-zero waveform amplitude.
	var maxAbs int16
	for i := 0; i < len(pcm); i += 2 {
		s := int16(binary.LittleEndian.Uint16(pcm[i : i+2]))
		if s < 0 {
			s = -s
		}
		if s > maxAbs {
			maxAbs = s
		}
	}
	if maxAbs < 10000 {
		t.Fatalf("expected audible sine wave amplitude, got maxAbs=%d", maxAbs)
	}

	wav := EncodeWAV(pcm)
	if len(wav) != 44+len(pcm) {
		t.Fatalf("expected WAV length %d, got %d", 44+len(pcm), len(wav))
	}
	if !bytes.Equal(wav[0:4], []byte("RIFF")) || !bytes.Equal(wav[8:12], []byte("WAVE")) {
		t.Fatalf("invalid WAV header: %q / %q", wav[0:4], wav[8:12])
	}
}
