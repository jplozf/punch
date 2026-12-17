package main

// Sound: beep and tone. Sounds are synthesized into a WAV file and played by
// a program already installed on the system, so no audio library is needed.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const (
	sampleRate = 44100
	volume     = 0.35 // of full scale, so that a beep is never a shock
	minHz      = 20
	maxHz      = 20000
	maxBeepMs  = 10000
)

// A note of a melody. Decay makes it ring out like a bell instead of staying flat.
type note struct {
	hz, ms float64
	decay  bool
}

// The HP-41's BEEP is four tones: TONE 7, 5, 8, 7.
var hp41Chime = []note{{629, 100, true}, {394, 100, true}, {788, 100, true}, {629, 260, true}}

// synth renders notes one after another as 16-bit mono samples.
func synth(notes []note) []int16 {
	var out []int16
	for _, n := range notes {
		count := int(n.ms / 1000 * sampleRate)
		fade := min(count/2, sampleRate/200) // 5 ms in and out: no clicks
		for i := 0; i < count; i++ {
			t := float64(i) / sampleRate
			// A little second harmonic makes the pure sine sound warmer.
			s := math.Sin(2*math.Pi*n.hz*t) + 0.2*math.Sin(4*math.Pi*n.hz*t)
			env := 1.0
			if n.decay {
				env = math.Exp(-4 * float64(i) / float64(count))
			}
			if i < fade {
				env *= float64(i) / float64(fade)
			}
			if i >= count-fade {
				env *= float64(count-i) / float64(fade)
			}
			out = append(out, int16(s/1.07*env*volume*math.MaxInt16))
		}
	}
	return out
}

// wavFile wraps samples in a WAV header.
func wavFile(samples []int16) []byte {
	var buf bytes.Buffer
	put := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) } // a Buffer never fails
	buf.WriteString("RIFF")
	put(uint32(36 + 2*len(samples)))
	buf.WriteString("WAVEfmt ")
	put(uint32(16)) // size of the format block
	put(uint16(1))  // PCM
	put(uint16(1))  // mono
	put(uint32(sampleRate))
	put(uint32(sampleRate * 2)) // bytes per second
	put(uint16(2))              // bytes per sample frame
	put(uint16(16))             // bits per sample
	buf.WriteString("data")
	put(uint32(2 * len(samples)))
	put(samples)
	return buf.Bytes()
}

// playerCommands lists the programs to try, in order; the file name is added last.
func playerCommands() [][]string {
	switch runtime.GOOS {
	case "darwin":
		return [][]string{{"afplay"}}
	case "windows":
		return nil // handled separately
	}
	return [][]string{
		{"paplay"}, {"pw-play"}, {"aplay", "-q"}, {"play", "-q"},
		{"ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet"}, {"mpv", "--no-video", "--really-quiet"},
	}
}

// playWAV plays a WAV file; tests replace it. $PUNCH_PLAYER names the command
// to use instead (for example "aplay -q"), and "off" silences everything.
var playWAV = func(path string) error {
	var cmd *exec.Cmd
	if custom := strings.Fields(os.Getenv("PUNCH_PLAYER")); len(custom) > 0 {
		if custom[0] == "off" {
			return nil
		}
		cmd = exec.Command(custom[0], append(custom[1:], path)...)
	} else if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-Command",
			fmt.Sprintf("(New-Object Media.SoundPlayer '%s').PlaySync()", path))
	} else {
		for _, c := range playerCommands() {
			if exe, err := exec.LookPath(c[0]); err == nil {
				cmd = exec.Command(exe, append(c[1:], path)...)
				break
			}
		}
	}
	if cmd == nil {
		return errors.New("no audio player found: install pulseaudio-utils, alsa-utils, sox or ffmpeg, or set $PUNCH_PLAYER")
	}
	if err := cmd.Run(); err != nil {
		if err.Error() == "signal: interrupt" { // Ctrl+C reached the player too
			return errInterrupted
		}
		return fmt.Errorf("audio player failed: %v", err)
	}
	return nil
}

func play(samples []int16) error {
	f, err := os.CreateTemp("", "punch-*.wav")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(wavFile(samples))
	if err := errors.Join(werr, f.Close()); err != nil {
		return err
	}
	return playWAV(f.Name())
}

func init() {
	register("Sound", map[string]nativeWord{
		"beep": {"( hz ms -- )", "Play a tone: frequency in Hz (20 to 20000), duration in ms (1 to 10000)", "nn", func(a []Value) (Value, error) {
			hz, ms := a[0].Num, a[1].Num
			if !(hz >= minHz && hz <= maxHz) {
				return Value{}, fmt.Errorf("beep frequency %v Hz is out of range (%d to %d)", hz, minHz, maxHz)
			}
			if !(ms >= 1 && ms <= maxBeepMs) {
				return Value{}, fmt.Errorf("beep duration %v ms is out of range (1 to %d)", ms, maxBeepMs)
			}
			return nothing, play(synth([]note{{hz, ms, false}}))
		}},
		"tone": {"( -- )", "Play the four-note chime of the HP-41", "", func([]Value) (Value, error) {
			return nothing, play(synth(hp41Chime))
		}},
	})
}
