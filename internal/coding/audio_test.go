package coding

import (
	"math"
	"strings"
	"testing"
)

func TestWAVRoundTrip(t *testing.T) {
	s, _ := makeSignal("sine", 48000)
	for _, f := range []struct {
		bits  int
		float bool
		err   float64
	}{{8, false, 1.0 / 100}, {16, false, 1.0 / 30000}, {24, false, 1e-6}, {32, false, 1e-8}, {32, true, 1e-7}, {64, true, 1e-12}} {
		back, err := readWAV(encodeWAV(s, f.bits, f.float))
		if err != nil {
			t.Fatalf("%d-bit: %v", f.bits, err)
		}
		if back.rate != 48000 || len(back.ch) != 2 || back.frames() != s.frames() {
			t.Fatalf("%d-bit: got %d Hz, %d channels, %d frames", f.bits, back.rate, len(back.ch), back.frames())
		}
		worst := 0.0
		for c := range s.ch {
			for i, v := range s.ch[c] {
				worst = math.Max(worst, math.Abs(back.ch[c][i]-v))
			}
		}
		if worst > f.err {
			t.Errorf("%d-bit (float %v): off by up to %g", f.bits, f.float, worst)
		}
	}
	if _, err := readWAV([]byte("RIFF....WAVEjunk")); err == nil {
		t.Error("a broken file was read")
	}
	// Full scale and beyond is kept in range by whole-number formats.
	loud := sound{rate: 44100, ch: [][]float64{{1.5, -1.5, 1, -1}}}
	back, _ := readWAV(encodeWAV(loud, 16, false))
	if back.ch[0][0] > 1 || back.ch[0][1] != -1 {
		t.Errorf("not clipped to full scale: %v", back.ch[0])
	}
}

func TestSignals(t *testing.T) {
	for _, name := range testSignals {
		s, ok := makeSignal(name, 44100)
		if !ok || len(s.ch) != 2 || s.frames() < 44100 {
			t.Fatalf("%s: no signal", name)
		}
		l := measure(s)
		if l.bad > 0 || l.over > 0 {
			t.Errorf("%s: broken samples", name)
		}
		switch name {
		case "silence":
			if l.peak != 0 {
				t.Errorf("silence isn't silent")
			}
		case "sine":
			if d := dB(l.rms); math.Abs(d-(-15.05)) > 0.1 {
				t.Errorf("sine is at %.2f dB, want -15.05", d)
			}
			if f := pitchOf(s.ch[0], 44100); math.Abs(f-sineHz) > 2 {
				t.Errorf("sine is at %.1f Hz", f)
			}
		default:
			if l.peak < 0.1 || l.peak > 0.6 {
				t.Errorf("%s peaks at %s", name, showDB(l.peak))
			}
		}
	}
	if _, ok := makeSignal("music", 44100); ok {
		t.Error("an unknown signal was made")
	}
}

func TestMeasurements(t *testing.T) {
	const rate = 44100
	in, _ := makeSignal("sine", rate)
	// A clean sine has almost no distortion; a clipped one has plenty.
	if thd, ok := distortion(in.ch[0], rate, sineHz); !ok || thd > 0.0001 {
		t.Errorf("clean sine: THD %g", thd)
	}
	clipped := make([]float64, len(in.ch[0]))
	for i, v := range in.ch[0] {
		clipped[i] = math.Max(-0.15, math.Min(0.15, v))
	}
	if thd, ok := distortion(clipped, rate, sineHz); !ok || thd < 0.05 {
		t.Errorf("clipped sine: THD %g", thd)
	}

	// Delay is found from where the sounds line up.
	noise := pinkNoise(rate, 3)
	late := append(make([]float64, 64), noise...)
	if d := delayOf(noise, late, 1000); d != 64 {
		t.Errorf("delay %d, want 64", d)
	}
	if d := difference(noise, late, 64); d > -200 {
		t.Errorf("lined-up copies differ by %.1f dB", d)
	}

	// A gentle low-pass turns the top octaves down and leaves the bottom.
	low := make([]float64, len(noise))
	var y float64
	for i, v := range noise {
		y += 0.2 * (v - y)
		low[i] = y
	}
	bands := bandGains(noise, low, rate, 1)
	if len(bands) < 9 || math.Abs(bands[0].gain) > 0.5 || bands[len(bands)-1].gain > -10 {
		t.Errorf("low-pass bands: %+v", bands)
	}

	if c, ok := correlation(noise, noise); !ok || c < 0.999 {
		t.Errorf("a sound correlates %.3f with itself", c)
	}
	flipped := make([]float64, len(noise))
	for i, v := range noise {
		flipped[i] = -v
	}
	if c, _ := correlation(noise, flipped); c > -0.999 {
		t.Errorf("a flipped sound correlates %.3f", c)
	}

	// An echo that fades rings for about as long as it takes to fall 60 dB.
	ring := make([]float64, rate)
	for i := range ring {
		ring[i] = math.Exp(-float64(i)/float64(rate)*6.9/0.3) * math.Sin(float64(i))
	}
	if r, still := ringTime(ring, rate); still || r < 0.25 || r > 0.35 {
		t.Errorf("ring %.2f s, still %v", r, still)
	}

	tone := make([]float64, rate)
	for i := range tone {
		tone[i] = 0.3*math.Sin(2*math.Pi*110*float64(i)/rate) + 0.6*math.Sin(2*math.Pi*220*float64(i)/rate)
	}
	if f := pitchOf(tone, rate); math.Abs(f-110) > 1.5 {
		t.Errorf("pitch %.1f Hz, want 110", f)
	}
	if n := noteName(440); n != "A4" {
		t.Errorf("440 Hz is %s", n)
	}
	if n := noteName(261.6); n != "C4" {
		t.Errorf("261.6 Hz is %s", n)
	}
}

func TestCompareSound(t *testing.T) {
	const rate = 44100
	for _, name := range []string{"sine", "sweep", "noise", "drums"} {
		in, _ := makeSignal(name, rate)
		if r := compareSound(name, in, in, 0, true); !strings.Contains(r.line, "unchanged") || len(r.problems) > 0 {
			t.Errorf("%s through nothing: %s %v", name, r.line, r.problems)
		}
	}

	in, _ := makeSignal("sine", rate)
	half := sound{rate: rate, ch: [][]float64{scaled(in.ch[0], 0.5), scaled(in.ch[1], 0.5)}}
	if r := compareSound("sine", in, half, 0, true); !strings.Contains(r.line, "level -6.0 dB") {
		t.Errorf("half as loud: %s", r.line)
	}

	loud := sound{rate: rate, ch: [][]float64{scaled(in.ch[0], 6), scaled(in.ch[1], 6)}}
	if r := compareSound("sine", in, loud, 0, true); len(r.problems) == 0 || !strings.Contains(strings.Join(r.problems, " "), "full scale") {
		t.Errorf("too loud: %s %v", r.line, r.problems)
	}

	quiet, _ := makeSignal("silence", rate)
	hum := sound{rate: rate, ch: [][]float64{make([]float64, rate), make([]float64, rate)}}
	for i := range hum.ch[0] {
		hum.ch[0][i] = 0.01 * math.Sin(float64(i)/10)
	}
	if r := compareSound("silence", quiet, hum, 0, true); len(r.problems) == 0 {
		t.Errorf("sound from silence went unnoticed: %s", r.line)
	}

	opposite := sound{rate: rate, ch: [][]float64{in.ch[0], scaled(in.ch[1], -1)}}
	if r := compareSound("sine", in, opposite, 0, true); !strings.Contains(strings.Join(r.problems, " "), "opposite") {
		t.Errorf("opposite sides went unnoticed: %v", r.problems)
	}

	broken := sound{rate: rate, ch: [][]float64{append([]float64{math.NaN()}, in.ch[0][1:]...), in.ch[1]}}
	if r := compareSound("sine", in, broken, 0, true); !strings.Contains(strings.Join(r.problems, " "), "broken samples") {
		t.Errorf("a broken sample went unnoticed: %v", r.problems)
	}

	click, _ := makeSignal("impulse", rate)
	shifted := sound{rate: rate, ch: [][]float64{append(make([]float64, 32), click.ch[0]...), append(make([]float64, 32), click.ch[1]...)}}
	if r := compareSound("impulse", click, shifted, 0, true); !strings.Contains(r.line, "32 samples after") {
		t.Errorf("impulse: %s", r.line)
	}
}

func scaled(x []float64, g float64) []float64 {
	out := make([]float64, len(x))
	for i, v := range x {
		out[i] = v * g
	}
	return out
}
