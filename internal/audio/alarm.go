package audio

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	SampleRate = 44100
	Channels   = 1
	BitDepth   = 2 // 16-bit signed PCM
)

// Tone represents a single sine-wave segment in an alarm sequence.
type Tone struct {
	FreqHz   float64 // 0 means silence
	Duration time.Duration
	Volume   float64 // 0.0 to 1.0
}

// DefaultAlarmSequence returns a gentle, distinct multi-frequency sine-wave alarm
// (300Hz, 400Hz, 300Hz, 450Hz) repeated twice.
func DefaultAlarmSequence() []Tone {
	return []Tone{
		{FreqHz: 300, Duration: 220 * time.Millisecond, Volume: 0.45},
		{FreqHz: 0, Duration: 70 * time.Millisecond, Volume: 0},
		{FreqHz: 400, Duration: 220 * time.Millisecond, Volume: 0.45},
		{FreqHz: 0, Duration: 70 * time.Millisecond, Volume: 0},
		{FreqHz: 300, Duration: 220 * time.Millisecond, Volume: 0.45},
		{FreqHz: 0, Duration: 70 * time.Millisecond, Volume: 0},
		{FreqHz: 450, Duration: 350 * time.Millisecond, Volume: 0.50},
		{FreqHz: 0, Duration: 180 * time.Millisecond, Volume: 0},
		{FreqHz: 300, Duration: 220 * time.Millisecond, Volume: 0.45},
		{FreqHz: 0, Duration: 70 * time.Millisecond, Volume: 0},
		{FreqHz: 450, Duration: 420 * time.Millisecond, Volume: 0.50},
	}
}

// GeneratePCM synthesizes 16-bit signed little-endian mono PCM audio for the given tones.
// Applies a short 10ms fade-in/fade-out envelope to each tone to eliminate audio clicks.
func GeneratePCM(tones []Tone) []byte {
	var totalSamples int
	for _, t := range tones {
		totalSamples += int(float64(SampleRate) * t.Duration.Seconds())
	}
	buf := make([]byte, totalSamples*BitDepth)
	offset := 0

	fadeSamples := SampleRate / 100 // 10ms fade

	for _, t := range tones {
		n := int(float64(SampleRate) * t.Duration.Seconds())
		vol := t.Volume
		if vol < 0 {
			vol = 0
		}
		if vol > 1 {
			vol = 1
		}

		for i := 0; i < n; i++ {
			var sample int16
			if t.FreqHz > 0 && vol > 0 {
				env := 1.0
				if i < fadeSamples {
					env = float64(i) / float64(fadeSamples)
				} else if n-i < fadeSamples {
					env = float64(n-i) / float64(fadeSamples)
				}
				angle := 2.0 * math.Pi * t.FreqHz * float64(i) / float64(SampleRate)
				val := math.Sin(angle) * vol * env
				sample = int16(val * 32767.0)
			}
			binary.LittleEndian.PutUint16(buf[offset:offset+2], uint16(sample))
			offset += 2
		}
	}
	return buf
}

// EncodeWAV wraps raw 16-bit mono PCM data in a standard RIFF WAVE header.
func EncodeWAV(pcm []byte) []byte {
	var out bytes.Buffer
	dataLen := uint32(len(pcm))
	byteRate := uint32(SampleRate * Channels * BitDepth)
	blockAlign := uint16(Channels * BitDepth)

	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(36+dataLen))
	out.WriteString("WAVE")

	out.WriteString("fmt ")
	_ = binary.Write(&out, binary.LittleEndian, uint32(16)) // PCM chunk size
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))  // PCM format
	_ = binary.Write(&out, binary.LittleEndian, uint16(Channels))
	_ = binary.Write(&out, binary.LittleEndian, uint32(SampleRate))
	_ = binary.Write(&out, binary.LittleEndian, byteRate)
	_ = binary.Write(&out, binary.LittleEndian, blockAlign)
	_ = binary.Write(&out, binary.LittleEndian, uint16(BitDepth*8))

	out.WriteString("data")
	_ = binary.Write(&out, binary.LittleEndian, dataLen)
	out.Write(pcm)
	return out.Bytes()
}

var (
	otoOnce   sync.Once
	otoCtx    *oto.Context
	otoErr    error
	playMutex sync.Mutex
)

func getOtoContext() (*oto.Context, error) {
	otoOnce.Do(func() {
		op := &oto.NewContextOptions{
			SampleRate:   SampleRate,
			ChannelCount: Channels,
			Format:       oto.FormatSignedInt16LE,
		}
		var ready chan struct{}
		otoCtx, ready, otoErr = oto.NewContext(op)
		if otoErr == nil && ready != nil {
			<-ready
		}
	})
	return otoCtx, otoErr
}

// PlayAlarm plays the default multi-frequency sine-wave alarm.
func PlayAlarm() error {
	return PlayTones(DefaultAlarmSequence())
}

// PlayFrequency plays a single sine wave at freqHz for the given duration.
func PlayFrequency(freqHz float64, dur time.Duration) error {
	return PlayTones([]Tone{{FreqHz: freqHz, Duration: dur, Volume: 0.45}})
}

// PlayTones synthesizes and plays the provided tone sequence.
// Tries native Go audio (oto/v3) first, then Linux CLI players (pw-play, paplay, aplay),
// and falls back to terminal bell if no audio device is available.
func PlayTones(tones []Tone) error {
	playMutex.Lock()
	defer playMutex.Unlock()

	pcm := GeneratePCM(tones)
	if len(pcm) == 0 {
		return nil
	}

	if err := playWithOto(pcm); err == nil {
		return nil
	}

	if err := playWithCLI(pcm); err == nil {
		return nil
	}

	// Last-resort fallback: terminal bell
	_, _ = fmt.Fprint(os.Stdout, "\a")
	return nil
}

func playWithOto(pcm []byte) error {
	ctx, err := getOtoContext()
	if err != nil {
		return err
	}
	player := ctx.NewPlayer(bytes.NewReader(pcm))
	defer player.Close()

	player.Play()
	for player.IsPlaying() {
		time.Sleep(15 * time.Millisecond)
	}
	return nil
}

func playWithCLI(pcm []byte) error {
	players := []string{"pw-play", "paplay", "aplay"}
	var bin string
	for _, p := range players {
		if path, err := exec.LookPath(p); err == nil {
			bin = path
			break
		}
	}
	if bin == "" {
		return fmt.Errorf("no CLI audio player found")
	}

	tmp, err := os.CreateTemp("", "go-todo-alarm-*.wav")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(EncodeWAV(pcm)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	cmd := exec.Command(bin, tmpPath)
	return cmd.Run()
}
