package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestWAVFormat(t *testing.T) {
	samples := synth([]note{{440, 100, false}})
	wav := wavFile(samples)
	le := binary.LittleEndian
	if !bytes.HasPrefix(wav, []byte("RIFF")) || string(wav[8:16]) != "WAVEfmt " || string(wav[36:40]) != "data" {
		t.Fatal("bad WAV header")
	}
	if got := le.Uint32(wav[4:]); int(got) != len(wav)-8 {
		t.Errorf("RIFF size %d, file is %d bytes", got, len(wav))
	}
	if le.Uint16(wav[20:]) != 1 || le.Uint16(wav[22:]) != 1 || le.Uint32(wav[24:]) != sampleRate || le.Uint16(wav[34:]) != 16 {
		t.Error("expected 16-bit mono PCM at the sample rate")
	}
	if le.Uint32(wav[40:]) != uint32(2*len(samples)) || len(samples) != sampleRate/10 {
		t.Errorf("100 ms should be %d samples, got %d", sampleRate/10, len(samples))
	}
}

func TestSynthShape(t *testing.T) {
	// Pitch: a 440 Hz tone crosses zero about 880 times per second.
	s := synth([]note{{440, 1000, false}})
	crossings := 0
	for i := 1; i < len(s); i++ {
		if (s[i-1] < 0) != (s[i] < 0) {
			crossings++
		}
	}
	if crossings < 870 || crossings > 890 {
		t.Errorf("440 Hz gave %d zero crossings, want about 880", crossings)
	}
	// Loudness is capped, and the edges are faded so that nothing clicks.
	peak := 0
	for _, v := range s {
		peak = max(peak, int(math.Abs(float64(v))))
	}
	if limit := int(math.Floor(volume * math.MaxInt16)); peak > limit || peak < limit*9/10 {
		t.Errorf("peak %d, want just under %d", peak, limit)
	}
	if s[0] != 0 || abs16(s[len(s)-1]) > 200 {
		t.Errorf("edges are not faded: first %d, last %d", s[0], s[len(s)-1])
	}
	// A chime note dies away.
	c := synth([]note{{440, 500, true}})
	if early, late := rms(c[:len(c)/10]), rms(c[len(c)*8/10:]); late > early/4 {
		t.Errorf("a chime should fade: early %.0f, late %.0f", early, late)
	}
	// The HP-41 chime is four notes, 560 ms in all.
	if got := len(synth(hp41Chime)); got != 4410+4410+4410+11466 {
		t.Errorf("chime has %d samples", got)
	}
}

func abs16(v int16) int16 {
	if v < 0 {
		return -v
	}
	return v
}

func rms(s []int16) float64 {
	sum := 0.0
	for _, v := range s {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(s)))
}

func TestSoundWords(t *testing.T) {
	var played []int
	old := playWAV
	defer func() { playWAV = old }()
	playWAV = func(path string) error {
		data, err := os.ReadFile(path)
		played = append(played, len(data))
		return err
	}
	vm := newTestVM(t)
	if err := vm.Run(`440 200 beep tone`); err != nil {
		t.Fatal(err)
	}
	if len(vm.Stack) != 0 || len(played) != 2 || played[0] != 44+2*8820 {
		t.Errorf("stack %v, played %v", vm.Stack, played)
	}
	for in, code := range map[string]int{
		`19 100 beep`:        4,
		`440 0 beep`:         4,
		`440 10001 beep`:     4,
		`1e9 100 beep`:       4,
		`"a" 100 beep`:       3,
		`440 beep`:           2,
		`440 100 beep 1 0 /`: 4,
	} {
		before := len(played)
		err := vm.Run(in)
		if err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
		if len(played) != before {
			if in != `440 100 beep 1 0 /` {
				t.Errorf("%s: should not play anything", in)
			}
		}
	}
}

func TestPlayerSelection(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	player := filepath.Join(dir, "fake-player.sh")
	os.WriteFile(player, []byte("#!/bin/sh\necho \"$@\" >> "+log+"\ntest -s \"$2\"\n"), 0o755)

	t.Setenv("PUNCH_PLAYER", player+" -q")
	vm := newTestVM(t)
	if err := vm.Run(`440 50 beep`); err != nil {
		t.Fatal(err)
	}
	logged, _ := os.ReadFile(log)
	if !bytes.HasPrefix(logged, []byte("-q ")) || !bytes.Contains(logged, []byte(".wav")) {
		t.Errorf("player was called with %q", logged)
	}
	// The temporary file is removed once the sound has played.
	path := string(bytes.Fields(logged)[1])
	if _, err := os.Stat(path); err == nil {
		t.Error("temporary WAV file was left behind")
	}

	t.Setenv("PUNCH_PLAYER", "off")
	if err := vm.Run(`tone`); err != nil {
		t.Errorf("PUNCH_PLAYER=off should be silent, got %v", err)
	}
	t.Setenv("PUNCH_PLAYER", "false")
	if err := vm.Run(`tone`); err == nil || errorCode(err) != 7 {
		t.Errorf("a failing player should give E0007, got %v", err)
	}
	t.Setenv("PUNCH_PLAYER", "")
	t.Setenv("PATH", dir) // no players at all
	if err := vm.Run(`tone`); err == nil || errorCode(err) != 7 {
		t.Errorf("no player should give E0007, got %v", err)
	}
}
