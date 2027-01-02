// Package sfx makes sound effects from nothing but sums, so they can be used
// anywhere without a licence and fit any length.
package sfx

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

const Rate = 48000

// Sound is one kind of effect. Land is the moment that should fall on the cut:
// the hit of an impact, the loudest point of a whoosh, the end of a riser.
type Sound struct {
	ID      string  `json:"id"`
	About   string  `json:"about"`
	Seconds float64 `json:"seconds"`
	Land    float64 `json:"land"` // as a share of the length, 0 to 1
	make    func(*synth)
}

var All = []Sound{
	{"whoosh", "Air rushing past, for moves and transitions", 1.1, 0.55, whoosh(180, 2600, 0.9)},
	{"swish", "A quick light flick, for type and small moves", 0.42, 0.45, whoosh(900, 8000, 1.3)},
	{"rush", "A long heavy pass, for big camera moves", 2.4, 0.62, whoosh(70, 1500, 0.8)},
	{"impact", "A hard cinematic hit", 2.2, 0, impact(150, 42, 0.5)},
	{"boom", "A deep slow hit with a long tail", 4, 0, impact(95, 27, 1)},
	{"punch", "A short dry hit, for cuts on the beat", 0.5, 0, impact(190, 55, 0)},
	{"drop", "The bass falls away under you", 1.8, 0, drop},
	{"riser", "Tension that builds up to a cut", 3, 1, riser},
	{"reverse", "A cymbal played backwards into a cut", 1.6, 1, reverse},
	{"glitch", "Digital stutter and noise", 0.6, 0, glitch},
	{"shimmer", "Bright glassy sparkle, for reveals", 2.6, 0.02, shimmer},
	{"pop", "A soft bubble, for things that appear", 0.16, 0, pop},
	{"click", "A small button press", 0.07, 0, click},
	{"tick", "One tick of a counter or clock", 0.05, 0, tick},
	{"shutter", "A camera takes a picture", 0.3, 0, shutter},
	{"typing", "Keys being typed", 1.6, 0, typing},
	{"heartbeat", "Two low thuds", 1, 0, heartbeat},
}

func Find(id string) *Sound {
	i := slices.IndexFunc(All, func(s Sound) bool { return s.ID == id })
	if i < 0 {
		return nil
	}
	return &All[i]
}

// Make draws the sound as a WAV file. The same seed always gives the same sound.
func (s *Sound) Make(seconds float64, seed uint64) []byte {
	if seconds <= 0 {
		seconds = s.Seconds
	}
	seconds = math.Min(seconds, 30)
	y := &synth{n: int(seconds * Rate), d: seconds, r: rand.New(rand.NewPCG(seed, 7))}
	y.l, y.rr = make([]float64, y.n), make([]float64, y.n)
	s.make(y)
	top := 1e-6
	for i := range y.l {
		f := math.Min(1, math.Min(float64(i)/48, float64(y.n-1-i)/480)) // no clicks at the ends
		y.l[i] *= f
		y.rr[i] *= f
		top = max(top, math.Abs(y.l[i]), math.Abs(y.rr[i]))
	}
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	size := uint32(y.n * 4)
	b.WriteString("RIFF")
	w(size + 36)
	b.WriteString("WAVEfmt ")
	w([]uint32{16, 2<<16 | 1, Rate, Rate * 4, 16<<16 | 4})
	b.WriteString("data")
	w(size)
	o := make([]int16, 0, y.n*2)
	for i := range y.l {
		o = append(o, int16(y.l[i]/top*0.8*32767), int16(y.rr[i]/top*0.8*32767))
	}
	w(o)
	return b.Bytes()
}

// Name is a file name that says what is in the file.
func (s *Sound) Name(seconds float64, seed uint64) string {
	if seconds <= 0 {
		seconds = s.Seconds
	}
	return fmt.Sprintf("%s-%.2fs-%d.wav", s.ID, seconds, seed)
}

type synth struct {
	l, rr []float64
	n     int
	d     float64
	r     *rand.Rand
}

// each calls f for every sample with its time, and adds what it returns.
func (y *synth) each(f func(t float64) (l, r float64)) {
	for i := range y.l {
		a, b := f(float64(i) / Rate)
		y.l[i] += a
		y.rr[i] += b
	}
}
func (y *synth) noise() float64 { return y.r.Float64()*2 - 1 }

// filter is a state variable filter: one pass gives low, band and high.
type filter struct{ ic1, ic2 float64 }

func (f *filter) run(x, hz, q float64) (low, band, high float64) {
	g := math.Tan(math.Pi * min(hz, Rate*0.45) / Rate)
	k := 1 / q
	a1 := 1 / (1 + g*(g+k))
	v3 := x - f.ic2
	v1 := a1*f.ic1 + g*a1*v3
	v2 := f.ic2 + g*v1
	f.ic1, f.ic2 = 2*v1-f.ic1, 2*v2-f.ic2
	return v2, v1, x - k*v1 - v2
}

// room adds the sound of a space: combs and all-passes, a little different on each side.
func (y *synth) room(wet, size float64) {
	for side, ch := range [][]float64{y.l, y.rr} {
		in := slices.Clone(ch)
		sum := make([]float64, y.n)
		for _, d := range []int{1557, 1617, 1491, 1422, 1277, 1356} {
			d = int(float64(d+side*23) * (1 + size))
			buf, lp := make([]float64, d), 0.0
			fb := 0.78 + 0.15*math.Min(1, size)
			for i := range in {
				v := buf[i%d]
				lp += (v - lp) * 0.45
				buf[i%d] = in[i] + lp*fb
				sum[i] += v
			}
		}
		for _, d := range []int{556, 441, 341, 225} {
			d += side * 23
			buf := make([]float64, d)
			for i := range sum {
				v := buf[i%d]
				buf[i%d] = sum[i] + v*0.5
				sum[i] = v - sum[i]*0.5
			}
		}
		for i := range ch {
			ch[i] = in[i]*(1-wet*0.5) + sum[i]*wet*0.12
		}
	}
}

func bell(x, mid, width float64) float64 {
	return math.Exp(-(x - mid) * (x - mid) / (2 * width * width))
}
func pan(v, p float64) (float64, float64) {
	a := (p + 1) * math.Pi / 4
	return v * math.Cos(a), v * math.Sin(a)
}

func whoosh(low, high, sharp float64) func(*synth) {
	mid := map[float64]float64{180: 0.55, 900: 0.45, 70: 0.62}[low]
	return func(y *synth) {
		var a, b, c filter
		dir := 1.0
		if y.r.IntN(2) == 0 {
			dir = -1
		}
		wob := y.r.Float64() * 9
		y.each(func(t float64) (float64, float64) {
			x := t / y.d
			w := 0.2 / sharp
			if x > mid {
				w *= 0.85
			}
			e := bell(x, mid, w)
			hz := low + (high-low)*math.Pow(bell(x, mid, w*1.25), 1.6)
			n := y.noise()
			_, band, _ := a.run(n, hz, 1.1)
			_, air, _ := b.run(n, math.Min(hz*3.2, 15000), 0.7)
			body, _, _ := c.run(y.noise(), hz*0.45, 0.8)
			flutter := 1 + 0.16*math.Sin(t*34+wob)*math.Sin(t*13)
			return pan((band*0.9+air*0.28+body*0.8)*e*flutter, dir*(x-mid)*1.7)
		})
		y.room(0.22, 0.2)
	}
}

func impact(from, to, tail float64) func(*synth) {
	return func(y *synth) {
		var lo, mid, hp filter
		ph, ph2 := 0.0, 0.0
		long := 0.28 + tail*1.1
		y.each(func(t float64) (float64, float64) {
			hz := to + (from-to)*math.Exp(-t*17)
			ph += hz / Rate
			ph2 += hz * 1.5 / Rate
			sub := math.Sin(2*math.Pi*ph)*math.Exp(-t/long) + 0.3*math.Sin(2*math.Pi*ph2)*math.Exp(-t/(long*0.4))
			n := y.noise()
			thud, _, _ := lo.run(n, 90+2400*math.Exp(-t*30), 0.8)
			_, crack, _ := mid.run(n, 1700, 0.7)
			_, _, snap := hp.run(n, 5000, 0.7)
			v := sub*1.15 + thud*1.5*math.Exp(-t*9) + crack*0.55*math.Exp(-t*38) + snap*0.35*math.Exp(-t*120)
			v = math.Tanh(v*2.1) * (0.5 + 0.5*math.Exp(-t*9))
			return v, v
		})
		if tail > 0 {
			y.room(0.3+0.05*tail, 0.5+0.4*tail)
		}
	}
}

func drop(y *synth) {
	ph := 0.0
	y.each(func(t float64) (float64, float64) {
		x := t / y.d
		ph += (26 + 190*math.Pow(1-x, 3)) / Rate
		v := math.Tanh(1.8*math.Sin(2*math.Pi*ph)) * math.Pow(1-x, 0.8)
		return v, v
	})
}

func riser(y *synth) {
	var a, b filter
	ph := make([]float64, 7)
	trem := 0.0
	y.each(func(t float64) (float64, float64) {
		x := t / y.d
		e := math.Pow(x, 2.1)
		n := y.noise()
		_, band, _ := a.run(n, 300+9000*x*x, 1.6)
		_, _, high := b.run(n, 2000+7000*x, 0.7)
		base := 110 * math.Pow(2, x*2)
		l, r := 0.0, 0.0
		for i := range ph { // a stack of slightly different saws
			ph[i] += base * (1 + float64(i-3)*0.006) / Rate
			s := 2*(ph[i]-math.Floor(ph[i])) - 1
			if i%2 == 0 {
				l += s
			} else {
				r += s
			}
		}
		trem += (4 + 22*x*x) / Rate
		gate := 1 - 0.55*x*(0.5+0.5*math.Sin(2*math.Pi*trem))
		v := (band*0.8 + high*0.3*x) * e
		return v*gate + l*0.1*e*gate, v*gate + r*0.13*e*gate
	})
	y.room(0.35, 0.6)
}

func reverse(y *synth) {
	var a, b filter
	y.each(func(t float64) (float64, float64) {
		x := t / y.d
		e := math.Pow(x, 3.4)
		_, _, h := a.run(y.noise(), 2200+2500*x, 0.7)
		_, _, g := b.run(y.noise(), 2200+2500*x, 0.7)
		return h * e, g * e
	})
}

func glitch(y *synth) {
	t := 0
	for t < y.n {
		n := 240 + y.r.IntN(3600)
		kind, hz, vol, p := y.r.IntN(5), 60*math.Pow(2, y.r.Float64()*6), 0.3+y.r.Float64()*0.7, y.r.Float64()*1.6-0.8
		hold, v := 1+y.r.IntN(30), 0.0
		for i := 0; i < n && t+i < y.n; i++ {
			switch kind {
			case 0:
				v = 0
			case 1:
				v = math.Copysign(1, math.Sin(2*math.Pi*hz*float64(i)/Rate)) * 0.6
			case 2:
				if i%hold == 0 {
					v = y.noise()
				}
			case 3:
				v = math.Sin(2 * math.Pi * hz * float64(i) / Rate * (1 + float64(i%600)/600))
			case 4:
				if i%(hold*40) < 30 {
					v = y.noise()
				} else {
					v = 0
				}
			}
			a, b := pan(v*vol, p)
			y.l[t+i] += a
			y.rr[t+i] += b
		}
		t += n
	}
}

func shimmer(y *synth) {
	type note struct{ at, hz, p, vol float64 }
	var ns []note
	scale := []float64{1, 1.125, 1.25, 1.5, 1.6875, 2, 2.25, 2.5, 3, 3.375, 4}
	for i := range 22 {
		ns = append(ns, note{math.Pow(float64(i)/22, 1.4) * y.d * 0.45, 1046 * scale[y.r.IntN(len(scale))], y.r.Float64()*1.6 - 0.8, 0.4 + y.r.Float64()*0.6})
	}
	y.each(func(t float64) (l, r float64) {
		for _, n := range ns {
			if u := t - n.at; u >= 0 && u < 1.6 {
				e := math.Exp(-u*4.2) * math.Min(1, u*900) * n.vol
				v := (math.Sin(2*math.Pi*n.hz*u) + 0.4*math.Sin(2*math.Pi*n.hz*2.76*u)*math.Exp(-u*6) + 0.2*math.Sin(2*math.Pi*n.hz*5.4*u)*math.Exp(-u*14)) * e
				a, b := pan(v, n.p)
				l += a
				r += b
			}
		}
		return
	})
	y.room(0.6, 1)
}

func pop(y *synth) {
	ph := 0.0
	y.each(func(t float64) (float64, float64) {
		ph += (320 + 900*math.Pow(t/y.d, 0.7)) / Rate
		v := math.Sin(2*math.Pi*ph) * math.Exp(-t*26) * math.Min(1, t*700)
		return v, v
	})
}

// knock is a tiny hit of something hard: the base of clicks, keys and shutters.
func (y *synth) knock(at, hz, vol, p float64) {
	var f filter
	i0 := int(at * Rate)
	for i := i0; i < min(y.n, i0+3600); i++ {
		t := float64(i-i0) / Rate
		_, b, _ := f.run(y.noise(), hz, 2.5)
		v := (b*1.4*math.Exp(-t*210) + 0.5*math.Sin(2*math.Pi*hz*0.5*t)*math.Exp(-t*260) + 0.35*math.Sin(2*math.Pi*hz*0.11*t)*math.Exp(-t*90)) * vol
		l, r := pan(v, p)
		y.l[i] += l
		y.rr[i] += r
	}
}

func click(y *synth) { y.knock(0, 2600, 0.8, 0); y.knock(0.032, 3600, 0.45, 0) }
func tick(y *synth)  { y.knock(0, 4200, 1, 0) }
func shutter(y *synth) {
	y.knock(0, 1900, 1, -0.2)
	y.knock(0.022, 3100, 0.6, 0.2)
	y.knock(0.115, 2300, 0.9, 0.15)
	y.knock(0.135, 1500, 0.6, -0.1)
	var f filter
	y.each(func(t float64) (float64, float64) {
		_, b, _ := f.run(y.noise(), 3800, 0.9)
		v := b * 0.16 * bell(t, 0.07, 0.03)
		return v, v
	})
	y.room(0.12, 0.1)
}

func typing(y *synth) {
	for t := 0.0; t < y.d-0.08; t += 0.065 + y.r.Float64()*0.11 {
		y.knock(t, 1700+y.r.Float64()*1500, 0.5+y.r.Float64()*0.5, y.r.Float64()*0.6-0.3)
		y.knock(t+0.045, 2600+y.r.Float64()*900, 0.22, 0)
	}
	y.room(0.1, 0.1)
}

func heartbeat(y *synth) {
	for _, b := range [][2]float64{{0, 1}, {0.27, 0.7}} {
		ph := 0.0
		for i := int(b[0] * Rate); i < y.n; i++ {
			t := float64(i)/Rate - b[0]
			ph += (44 + 40*math.Exp(-t*40)) / Rate
			v := math.Tanh(1.6*math.Sin(2*math.Pi*ph)) * math.Exp(-t*13) * b[1]
			y.l[i] += v
			y.rr[i] += v
		}
	}
}
