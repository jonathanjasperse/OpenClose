package coding

// Sound for testing audio plugins: test signals written as WAV files, WAV
// files read back, and plain measurements of what a plugin did to a signal.
// Samples are numbers where 1 is full scale, and levels are given in dB
// below full scale.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"strings"
)

// sound is audio as numbers: one list of samples per channel.
type sound struct {
	rate int
	ch   [][]float64
}

func (s sound) frames() int {
	if len(s.ch) == 0 {
		return 0
	}
	return len(s.ch[0])
}

func (s sound) seconds() float64 {
	if s.rate <= 0 {
		return 0
	}
	return float64(s.frames()) / float64(s.rate)
}

// mono is the channels mixed to one.
func (s sound) mono() []float64 {
	out := make([]float64, s.frames())
	if len(s.ch) == 0 {
		return out
	}
	for _, c := range s.ch {
		for i, v := range c {
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				out[i] += v
			}
		}
	}
	for i := range out {
		out[i] /= float64(len(s.ch))
	}
	return out
}

var errNotWAV = errors.New("this isn't a WAV file that can be read: it needs to be 8, 16, 24 or 32-bit, or 32 or 64-bit floating point")

// maxSamples keeps a huge file from filling the memory: about three minutes
// of stereo at 96 kHz.
const maxSamples = 32 << 20

// readWAV reads a WAV file of whole-number or floating-point samples.
func readWAV(data []byte) (sound, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return sound{}, errNotWAV
	}
	le := binary.LittleEndian
	var format, channels, rate, bits int
	var samples []byte
	haveFormat, haveData := false, false
	for p := 12; p+8 <= len(data); {
		id := string(data[p : p+4])
		size := int(le.Uint32(data[p+4:]))
		body := data[p+8:]
		if size < 0 || size > len(body) {
			size = len(body) // a file still being written says too much
		}
		body = body[:size]
		switch id {
		case "fmt ":
			if size < 16 {
				return sound{}, errNotWAV
			}
			format, channels = int(le.Uint16(body)), int(le.Uint16(body[2:]))
			rate, bits = int(le.Uint32(body[4:])), int(le.Uint16(body[14:]))
			if format == 0xFFFE && size >= 26 { // the real format is in the extension
				format = int(le.Uint16(body[24:]))
			}
			haveFormat = true
		case "data":
			samples, haveData = body, true
		}
		p += 8 + size + size&1
	}
	if !haveFormat || !haveData || channels < 1 || channels > 64 || rate < 1000 || rate > 768000 {
		return sound{}, errNotWAV
	}
	switch {
	case format == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32):
	case format == 3 && (bits == 32 || bits == 64):
	default:
		return sound{}, errNotWAV
	}
	size := bits / 8
	n := len(samples) / (size * channels)
	if n*channels > maxSamples {
		n = maxSamples / channels
	}
	s := sound{rate: rate, ch: make([][]float64, channels)}
	for c := range s.ch {
		s.ch[c] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		for c := 0; c < channels; c++ {
			b := samples[(i*channels+c)*size:]
			var v float64
			switch {
			case format == 3 && bits == 32:
				v = float64(math.Float32frombits(le.Uint32(b)))
			case format == 3:
				v = math.Float64frombits(le.Uint64(b))
			case bits == 8:
				v = (float64(b[0]) - 128) / 128
			case bits == 16:
				v = float64(int16(le.Uint16(b))) / (1 << 15)
			case bits == 24:
				v = float64(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24)>>8) / (1 << 23)
			default:
				v = float64(int32(le.Uint32(b))) / (1 << 31)
			}
			s.ch[c][i] = v
		}
	}
	return s, nil
}

// encodeWAV writes a sound as a WAV file with whole-number samples of 8, 16,
// 24 or 32 bits, or floating-point samples of 32 or 64 bits.
func encodeWAV(s sound, bits int, float bool) []byte {
	le := binary.LittleEndian
	channels, n, size := len(s.ch), s.frames(), bits/8
	dataSize := n * channels * size
	b := make([]byte, 44+dataSize)
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(36+dataSize))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	format := uint16(1)
	if float {
		format = 3
	}
	le.PutUint16(b[20:], format)
	le.PutUint16(b[22:], uint16(channels))
	le.PutUint32(b[24:], uint32(s.rate))
	le.PutUint32(b[28:], uint32(s.rate*channels*size))
	le.PutUint16(b[32:], uint16(channels*size))
	le.PutUint16(b[34:], uint16(bits))
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(dataSize))
	whole := func(v float64, bits int) int64 {
		top := float64(int64(1) << (bits - 1))
		return int64(math.Round(math.Max(-1, math.Min(v, (top-1)/top)) * top))
	}
	for i := 0; i < n; i++ {
		for c := 0; c < channels; c++ {
			v, o := s.ch[c][i], b[44+(i*channels+c)*size:]
			switch {
			case float && bits == 64:
				le.PutUint64(o, math.Float64bits(v))
			case float:
				le.PutUint32(o, math.Float32bits(float32(v)))
			case bits == 8:
				o[0] = byte(whole(v, 8) + 128)
			case bits == 16:
				le.PutUint16(o, uint16(whole(v, 16)))
			case bits == 24:
				w := uint32(whole(v, 24))
				o[0], o[1], o[2] = byte(w), byte(w>>8), byte(w>>16)
			default:
				le.PutUint32(o, uint32(whole(v, 32)))
			}
		}
	}
	return b
}

// writeWAV writes 32-bit floating point, which keeps every sample as it is.
func writeWAV(s sound) []byte { return encodeWAV(s, 32, true) }

// testSignals are the sounds test_plugin plays through an effect, by name.
var testSignals = []string{"sine", "sweep", "noise", "drums", "impulse", "silence"}

// testLevel is how loud the test signals are: -12 dB.
const testLevel = 0.25

// sineHz is the pitch of the sine.
const sineHz = 1000

// makeSignal makes a test signal in stereo, the same on both sides.
func makeSignal(name string, rate int) (sound, bool) {
	r := float64(rate)
	var x []float64
	switch name {
	case "sine":
		x = make([]float64, 2*rate)
		for i := range x {
			x[i] = testLevel * math.Sin(2*math.Pi*sineHz*float64(i)/r)
		}
		fade(x, rate/200)
	case "sweep":
		// A sweep that rises at the same speed through every octave.
		x = make([]float64, 3*rate)
		f1, f2 := 20.0, math.Min(20000, 0.45*r)
		k := math.Log(f2 / f1)
		T := float64(len(x)) / r
		for i := range x {
			t := float64(i) / r
			x[i] = testLevel * math.Sin(2*math.Pi*f1*T/k*(math.Exp(t/T*k)-1))
		}
		fade(x, rate/100)
	case "noise":
		x = pinkNoise(2*rate, 1)
	case "drums":
		x = drumLoop(rate)
	case "impulse":
		x = make([]float64, rate)
		x[rate/10] = 2 * testLevel
	case "silence":
		x = make([]float64, rate)
	default:
		return sound{}, false
	}
	return sound{rate: rate, ch: [][]float64{x, append([]float64(nil), x...)}}, true
}

// fade starts and ends a sound smoothly over n samples, so it doesn't click.
func fade(x []float64, n int) {
	n = min(n, len(x)/2)
	for i := 0; i < n; i++ {
		g := 0.5 - 0.5*math.Cos(math.Pi*float64(i)/float64(n))
		x[i] *= g
		x[len(x)-1-i] *= g
	}
}

// pinkNoise is noise with equal power in every octave, like most music, at
// -20 dB on average. The same seed gives the same noise.
func pinkNoise(n int, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, 0x0c105e))
	x := make([]float64, n)
	var b0, b1, b2 float64
	for i := range x {
		w := rng.Float64()*2 - 1
		b0 = 0.99765*b0 + w*0.0990460
		b1 = 0.96300*b1 + w*0.2965164
		b2 = 0.57000*b2 + w*1.0526913
		x[i] = b0 + b1 + b2 + w*0.1848
	}
	var mean float64
	for _, v := range x {
		mean += v
	}
	mean /= float64(n)
	for i := range x {
		x[i] -= mean // centred, so any offset that comes out was added
	}
	scale(x, 0.1/rms(x))
	fade(x, len(x)/400)
	return x
}

// drumLoop is two seconds of a simple beat at 120 beats a minute: kick,
// snare and hi-hat, peaking at about -6 dB.
func drumLoop(rate int) []float64 {
	r := float64(rate)
	x := make([]float64, 2*rate)
	rng := rand.New(rand.NewPCG(7, 0xd2))
	add := func(at float64, length float64, voice func(t float64) float64) {
		start := int(at * r)
		for i := 0; i < int(length*r) && start+i < len(x); i++ {
			x[start+i] += voice(float64(i) / r)
		}
	}
	kick := func(t float64) float64 {
		f := 45 + 75*math.Exp(-t/0.03)
		return 0.5 * math.Exp(-t/0.12) * math.Sin(2*math.Pi*f*t)
	}
	snare := func(t float64) float64 {
		return math.Exp(-t/0.05)*0.25*(rng.Float64()*2-1) + 0.2*math.Exp(-t/0.08)*math.Sin(2*math.Pi*190*t)
	}
	last := 0.0
	hat := func(t float64) float64 {
		w := rng.Float64()*2 - 1
		v := w - last // the change from one sample to the next keeps only the hiss
		last = w
		return 0.12 * math.Exp(-t/0.015) * v
	}
	for beat := 0; beat < 4; beat++ {
		at := float64(beat) * 0.5
		if beat%2 == 0 {
			add(at, 0.4, kick)
		} else {
			add(at, 0.25, snare)
		}
		add(at, 0.06, hat)
		add(at+0.25, 0.06, hat)
	}
	if p := peak(x); p > 0 {
		scale(x, 0.5/p)
	}
	return x
}

func scale(x []float64, g float64) {
	for i := range x {
		x[i] *= g
	}
}

func rms(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	var sum float64
	for _, v := range x {
		sum += v * v
	}
	return math.Sqrt(sum / float64(len(x)))
}

func peak(x []float64) float64 {
	var p float64
	for _, v := range x {
		p = math.Max(p, math.Abs(v))
	}
	return p
}

// dB turns a level, where 1 is full scale, into decibels.
func dB(v float64) float64 {
	if v <= 0 {
		return math.Inf(-1)
	}
	return 20 * math.Log10(v)
}

// showDB writes a level for the model, e.g. -12.0 dB, or "silent".
func showDB(v float64) string {
	d := dB(v)
	if d < -200 {
		return "silent"
	}
	return fmt.Sprintf("%.1f dB", d)
}

// showGain writes a change in level, e.g. +1.5 dB.
func showGain(g float64) string {
	if math.IsInf(g, 0) || math.IsNaN(g) {
		return "n/a"
	}
	if math.Abs(g) < 0.05 {
		return "0.0 dB"
	}
	return fmt.Sprintf("%+.1f dB", g)
}

// levels are the basic facts about a sound.
type levels struct {
	peak, rms float64 // of the loudest channel
	dc        float64 // the largest average of a channel, which should be 0
	bad       int     // samples that aren't numbers, or are infinite
	over      int     // samples beyond full scale, which would clip
}

func measure(s sound) levels {
	var l levels
	for _, c := range s.ch {
		var sum, mean float64
		n := 0
		for _, v := range c {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				l.bad++
				continue
			}
			a := math.Abs(v)
			l.peak = math.Max(l.peak, a)
			if a > 1+1e-6 {
				l.over++
			}
			sum += v * v
			mean += v
			n++
		}
		if n > 0 {
			l.rms = math.Max(l.rms, math.Sqrt(sum/float64(n)))
			l.dc = math.Max(l.dc, math.Abs(mean/float64(n)))
		}
	}
	return l
}

// fft transforms a in place. Its length must be a power of two.
func fft(a []complex128, inverse bool) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	sign := -1.0
	if inverse {
		sign = 1
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Rect(1, sign*2*math.Pi/float64(size))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := 0; k < size/2; k++ {
				u, v := a[start+k], a[start+k+size/2]*w
				a[start+k], a[start+k+size/2] = u+v, u-v
				w *= step
			}
		}
	}
	if inverse {
		for i := range a {
			a[i] /= complex(float64(n), 0)
		}
	}
}

func nextPow2(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

// power is the strength of each frequency in x, zero-padded to n samples,
// from 0 Hz up to half the sample rate in steps of rate/n.
func power(x []float64, n int, window bool) []float64 {
	a := make([]complex128, n)
	for i := 0; i < len(x) && i < n; i++ {
		v := x[i]
		if window {
			v *= 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(min(len(x), n)-1))
		}
		a[i] = complex(v, 0)
	}
	fft(a, false)
	p := make([]float64, n/2+1)
	for i := range p {
		p[i] = real(a[i])*real(a[i]) + imag(a[i])*imag(a[i])
	}
	return p
}

// band is a range of frequencies and how much louder it came out.
type band struct {
	hz   float64 // the middle of the band
	gain float64 // in dB; NaN when the input had too little there to tell
}

// bandGains compares in and out band by band: octaves when per is 1, or
// finer, from 20 Hz up to 20 kHz or the highest frequency the rate allows.
func bandGains(in, out []float64, rate int, per float64) []band {
	n := nextPow2(max(len(in), len(out)))
	pi, po := power(in, n, false), power(out, n, false)
	var total float64
	for _, v := range pi {
		total += v
	}
	var bands []band
	top := math.Min(20000, 0.48*float64(rate))
	for c := 31.25; c <= top*1.01; c *= math.Pow(2, 1/per) {
		if per == 1 && c < 30 {
			continue
		}
		lo, hi := c/math.Pow(2, 0.5/per), math.Min(c*math.Pow(2, 0.5/per), 0.5*float64(rate))
		a, b := int(lo*float64(n)/float64(rate)), int(hi*float64(n)/float64(rate))
		var ei, eo float64
		for k := max(a, 1); k <= b && k < len(pi); k++ {
			ei += pi[k]
			eo += po[k]
		}
		g := math.NaN()
		if ei > total*1e-7 && ei > 0 {
			g = 10 * math.Log10(math.Max(eo, 1e-30)/ei)
		}
		bands = append(bands, band{hz: c, gain: g})
	}
	return bands
}

// showHz writes a frequency the way people say it: 63 Hz, 1k, 16k.
func showHz(f float64) string {
	switch {
	case f >= 1000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f/1000), ".0") + "k"
	default:
		return fmt.Sprintf("%.0f Hz", f)
	}
}

// distortion is how much of a sine at hz came out as other harmonics, as a
// share of the sine (THD). It looks at a steady part in the middle.
func distortion(x []float64, rate int, hz float64) (float64, bool) {
	n := 1 << 15
	for n > len(x)/2 && n > 1024 {
		n >>= 1
	}
	start := (len(x) - n) / 2
	if start < 0 || n < 1024 {
		return 0, false
	}
	seg := make([]float64, n)
	for i := range seg {
		// Blackman-Harris: keeps each tone within four steps either side.
		t := 2 * math.Pi * float64(i) / float64(n-1)
		w := 0.35875 - 0.48829*math.Cos(t) + 0.14128*math.Cos(2*t) - 0.01168*math.Cos(3*t)
		seg[i] = x[start+i] * w
	}
	p := power(seg, n, false)
	at := func(f float64) float64 {
		k := int(math.Round(f * float64(n) / float64(rate)))
		var e float64
		for i := max(1, k-4); i <= k+4 && i < len(p); i++ {
			e += p[i]
		}
		return e
	}
	fund := at(hz)
	if fund <= 0 {
		return 0, false
	}
	var harm float64
	for h := 2; h <= 10 && float64(h)*hz < 0.45*float64(rate); h++ {
		harm += at(float64(h) * hz)
	}
	return math.Sqrt(harm / fund), true
}

// delayOf finds how many samples later out is than in, by where the two
// line up best, looking up to most samples either way.
func delayOf(in, out []float64, most int) int {
	n := nextPow2(len(in) + len(out))
	a, b := make([]complex128, n), make([]complex128, n)
	for i, v := range in {
		a[i] = complex(v, 0)
	}
	for i, v := range out {
		b[i] = complex(v, 0)
	}
	fft(a, false)
	fft(b, false)
	for i := range a {
		a[i] = b[i] * cmplx.Conj(a[i])
	}
	fft(a, true)
	best, at := -1.0, 0
	for lag := -most; lag <= most; lag++ {
		i := lag
		if i < 0 {
			i += n
		}
		if v := math.Abs(real(a[i])); v > best {
			best, at = v, lag
		}
	}
	return at
}

// difference is how far out is from in once lined up, in dB relative to in:
// very low, like -100 dB, means the same sound came out.
func difference(in, out []float64, lag int) float64 {
	var diff, ref float64
	for i, v := range in {
		j := i + lag
		if j < 0 || j >= len(out) {
			continue
		}
		d := out[j] - v
		diff += d * d
		ref += v * v
	}
	if ref == 0 {
		return math.NaN()
	}
	if diff == 0 {
		return math.Inf(-1)
	}
	return 10 * math.Log10(diff/ref)
}

// correlation says how alike the two sides are: 1 the same, 0 unrelated, -1
// opposite, which cancels out when played in mono.
func correlation(l, r []float64) (float64, bool) {
	var sl, sr, sll, srr, slr float64
	n := float64(min(len(l), len(r)))
	for i := 0; i < len(l) && i < len(r); i++ {
		a, b := l[i], r[i]
		sl, sr, sll, srr, slr = sl+a, sr+b, sll+a*a, srr+b*b, slr+a*b
	}
	vl, vr := sll-sl*sl/n, srr-sr*sr/n
	if n == 0 || vl <= 1e-12 || vr <= 1e-12 {
		return 0, false
	}
	return (slr - sl*sr/n) / math.Sqrt(vl*vr), true
}

// ringTime is how long a sound lasts after its loudest moment before it
// falls 60 dB, and whether it was still going at the end.
func ringTime(x []float64, rate int) (float64, bool) {
	at, top := 0, 0.0
	for i, v := range x {
		if a := math.Abs(v); a > top {
			at, top = i, a
		}
	}
	if top == 0 {
		return 0, false
	}
	floor := top / 1000
	last := at
	for i := len(x) - 1; i > at; i-- {
		if math.Abs(x[i]) > floor {
			last = i
			break
		}
	}
	return float64(last-at) / float64(rate), last >= len(x)-rate/200
}

// pitchOf is the note a sound plays, in Hz, or 0 when it has none.
func pitchOf(x []float64, rate int) float64 {
	n := min(nextPow2(len(x)), 1<<16)
	if len(x) < 2048 {
		return 0
	}
	p := power(x[:min(len(x), n)], n, true)
	step := float64(rate) / float64(n)
	lo, hi := int(25/step), min(int(5000/step), len(p)-2)
	best := lo
	for k := lo; k <= hi; k++ {
		if p[k] > p[best] {
			best = k
		}
	}
	if p[best] <= 0 {
		return 0
	}
	// A loud overtone can hide the note itself: take the lowest strong peak
	// that the loudest one is a multiple of.
	for d := 4; d >= 2; d-- {
		k := best / d
		if k < lo {
			continue
		}
		top := k
		for i := max(lo, k-2); i <= k+2; i++ {
			if p[i] > p[top] {
				top = i
			}
		}
		if p[top] > p[best]*0.05 {
			best = top
			break
		}
	}
	// Between steps, where the peak's sides say it is.
	a, b, c := p[best-1], p[best], p[best+1]
	shift := 0.0
	if d := a - 2*b + c; d != 0 {
		shift = 0.5 * (a - c) / d
	}
	return (float64(best) + shift) * step
}

// noteName names the note nearest a pitch, e.g. C4 or A#2.
func noteName(hz float64) string {
	if hz <= 0 {
		return "?"
	}
	m := int(math.Round(69 + 12*math.Log2(hz/440)))
	names := []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	return fmt.Sprintf("%s%d", names[((m%12)+12)%12], m/12-1)
}

// heard is what one signal showed on its way through a plugin.
type heard struct {
	line     string   // one line for the model
	problems []string // what looks wrong
	lag      int      // how many samples late it came out
	diff     float64  // how far it is from the input once lined up, in dB
}

// compareSound describes what happened to signal name, played into a plugin
// as in and rendered as out. lag is how many samples late out is, when known
// from the impulse; otherwise it is found here.
func compareSound(name string, in, out sound, lag int, knownLag bool) heard {
	r := heard{diff: math.NaN()}
	li, lo := measure(in), measure(out)
	mi, mo := in.mono(), out.mono()
	var parts []string
	add := func(format string, args ...any) { parts = append(parts, fmt.Sprintf(format, args...)) }
	gain := dB(lo.rms) - dB(li.rms)
	switch name {
	case "silence":
		if lo.peak < 1e-6 {
			add("stays silent")
		} else {
			add("makes sound from silence: peak %s", showDB(lo.peak))
			r.problems = append(r.problems, fmt.Sprintf("it makes sound when nothing goes in (peak %s)", showDB(lo.peak)))
		}
	case "impulse":
		if lo.peak < 1e-6 {
			add("no sound came out")
			break
		}
		d := peakAt(mo) - peakAt(mi)
		add("its loudest moment comes %d samples after the click (%.1f ms)", d, 1000*float64(d)/float64(out.rate))
		ring, still := ringTime(mo[min(len(mo), max(0, peakAt(mi))):], out.rate)
		if still {
			add("it is still sounding at the end, %.1f s later", ring)
		} else {
			add("it rings for %.0f ms", 1000*ring)
		}
	default:
		add("level %s (in %s), loudest %s", showGain(gain), showDB(li.rms), showDB(lo.peak))
	}
	if !knownLag && name != "silence" && name != "impulse" && li.rms > 0 && lo.rms > 0 {
		lag = delayOf(mi, mo, out.rate/2)
	}
	switch name {
	case "sine":
		if thd, ok := distortion(mo, out.rate, sineHz); ok && lo.rms > 1e-6 {
			add("distortion %s (%.1f dB)", showPercent(thd), dB(thd))
		}
	case "sweep", "noise":
		if lo.rms > 1e-6 {
			add("%s", bandsText(bandGains(mi, mo, in.rate, 1), gain))
		}
	case "drums":
		if lo.rms > 1e-6 && li.rms > 0 {
			add("peaks stand %.1f dB above the average (in: %.1f dB)", dB(lo.peak)-dB(lo.rms), dB(li.peak)-dB(li.rms))
		}
	}
	if name != "silence" && name != "impulse" && li.rms > 0 {
		d := difference(mi, mo, lag)
		r.lag, r.diff = lag, d
		if d < -90 {
			parts = append(parts[:0], "comes out unchanged")
		} else if !math.IsNaN(d) && d < -20 {
			add("differs from the input by %.0f dB", d)
		}
		if lag != 0 && d < -20 {
			add("comes out %d samples late", lag)
		}
		if li.rms > 1e-4 && lo.peak < 1e-5 {
			r.problems = append(r.problems, "no sound comes out of it for the "+name)
		}
	}
	if lo.bad > 0 {
		r.problems = append(r.problems, fmt.Sprintf("it puts out %d broken samples (not a number, or infinite) for the %s", lo.bad, name))
	}
	if lo.over > 0 && li.over == 0 {
		r.problems = append(r.problems, fmt.Sprintf("it goes over full scale for the %s, up to %s, which clips when saved", name, showDB(lo.peak)))
	}
	if lo.dc > li.dc+0.001 {
		r.problems = append(r.problems, fmt.Sprintf("its output is pushed off centre (DC offset %.3f) for the %s", lo.dc, name))
	}
	if len(out.ch) >= 2 && len(in.ch) >= 2 && lo.rms > 1e-4 {
		ci, okIn := correlation(in.ch[0], in.ch[1])
		co, okOut := correlation(out.ch[0], out.ch[1])
		if okOut && (!okIn || ci > 0.999) {
			switch {
			case co < -0.3:
				r.problems = append(r.problems, fmt.Sprintf("left and right come out opposite (correlation %.2f), so it cancels in mono", co))
			case co < 0.98:
				add("left and right differ (correlation %.2f)", co)
			}
		}
	}
	r.line = name + ": " + strings.Join(parts, ", ")
	return r
}

func peakAt(x []float64) int {
	at, top := 0, -1.0
	for i, v := range x {
		if a := math.Abs(v); a > top {
			at, top = i, a
		}
	}
	return at
}

func showPercent(v float64) string {
	p := 100 * v
	switch {
	case p >= 10:
		return fmt.Sprintf("%.0f%%", p)
	case p >= 0.1:
		return fmt.Sprintf("%.2f%%", p)
	default:
		return fmt.Sprintf("%.4f%%", p)
	}
}

// bandsText says how the level changed in each octave, or that it changed
// the same everywhere.
func bandsText(bands []band, overall float64) string {
	var parts []string
	flat := true
	for _, b := range bands {
		if math.IsNaN(b.gain) {
			continue
		}
		if math.Abs(b.gain-overall) > 0.5 {
			flat = false
		}
		parts = append(parts, showHz(b.hz)+" "+strings.TrimSuffix(showGain(b.gain), " dB"))
	}
	if len(parts) == 0 {
		return "too quiet to compare by frequency"
	}
	if flat {
		return "the same at every frequency (within 0.5 dB)"
	}
	return "by octave: " + strings.Join(parts, ", ") + " dB"
}
