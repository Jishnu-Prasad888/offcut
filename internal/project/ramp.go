package project

import (
	"math"
	"slices"
	"strings"
)

// Ramps are ready-made speed curves: how fast the clip plays at evenly spaced
// moments, compared with each other. The clip keeps its length and its first and
// last frames, so a curve only moves time around inside it.
var Ramps = map[string][]float64{
	"hit":       {3.4, 3.4, 2.4, 0.7, 0.5, 0.5, 0.5, 0.7, 2.4, 3.4, 3.4}, // rush in, hang on the moment, rush out
	"speed-up":  {0.5, 0.5, 0.6, 0.9, 1.8, 3.2, 4},
	"slow-down": {4, 3.2, 1.8, 0.9, 0.6, 0.5, 0.5},
	"pulse":     {0.6, 0.7, 3, 0.7, 0.6, 0.7, 3, 0.7, 0.6, 0.7, 3, 0.7, 0.6},
	"edges":     {6, 2.5, 0.9, 0.8, 0.8, 0.8, 0.9, 2.5, 6}, // a whip at each end, to cut on
}

func RampNames() []string {
	var o []string
	for k := range Ramps {
		o = append(o, k)
	}
	slices.Sort(o)
	return o
}

// area is the distance covered from 0 to x, with the speeds joined by straight lines.
func area(r []float64, x float64) float64 {
	n := float64(len(r) - 1)
	sum := 0.0
	for i := 0; i < len(r)-1; i++ {
		u := x*n - float64(i)
		if u <= 0 {
			break
		}
		u = math.Min(u, 1)
		sum += (r[i]*u + (r[i+1]-r[i])*u*u/2) / n
	}
	return sum
}

// Warp tells how much of its footage a clip has played at a share x of its
// length. Without a curve that is x itself. Past the end it carries on evenly.
func (c *Clip) Warp(x float64) float64 {
	if len(c.Ramp) < 2 {
		return x
	}
	all := area(c.Ramp, 1)
	if x > 1 {
		return 1 + (x-1)*c.Ramp[len(c.Ramp)-1]/all
	}
	return area(c.Ramp, math.Max(0, x)) / all
}

// Source is the moment of the footage that plays at a time inside the clip.
func (c *Clip) Source(t float64) float64 {
	return c.In + c.Duration*c.Speed*c.Warp(t/c.Duration)
}

// RateAt is how fast the footage plays at a time inside the clip.
func (c *Clip) RateAt(t float64) float64 {
	if len(c.Ramp) < 2 {
		return c.Speed
	}
	x := math.Min(1, math.Max(0, t/c.Duration)) * float64(len(c.Ramp)-1)
	i := min(int(x), len(c.Ramp)-2)
	return c.Speed * (c.Ramp[i] + (c.Ramp[i+1]-c.Ramp[i])*(x-float64(i))) / area(c.Ramp, 1)
}

// part cuts the curve down to the stretch from a to b.
func part(r []float64, a, b float64) []float64 {
	if len(r) < 2 {
		return nil
	}
	o := make([]float64, 25)
	for i := range o {
		x := (a + (b-a)*float64(i)/float64(len(o)-1)) * float64(len(r)-1)
		j := min(int(x), len(r)-2)
		o[i] = math.Round((r[j]+(r[j+1]-r[j])*(x-float64(j)))*1e4) / 1e4
	}
	return o
}

// strength makes a curve flatter or steeper: 0 is even, 1 as it is, 2 extreme.
func strength(r []float64, k float64) []float64 {
	o := make([]float64, len(r))
	for i, v := range r {
		o[i] = math.Round(math.Pow(v, k)*1e4) / 1e4
	}
	return o
}

func (p *Project) ramp(o *Op) ([]string, string, error) {
	curve := o.Curve
	if o.Kind != "" && o.Kind != "none" {
		if curve = Ramps[o.Kind]; curve == nil {
			return nil, "", errf("no speed curve %q; choose none, %s, or give speeds such as 3,0.5,3", o.Kind, strings.Join(RampNames(), ", "))
		}
	}
	if curve != nil && len(curve) < 2 || len(curve) > 33 {
		return nil, "", errf("a speed curve needs 2 to 33 speeds")
	}
	if o.Value != nil {
		if *o.Value < 0 || *o.Value > 2 {
			return nil, "", errf("strength goes from 0 to 2")
		}
		curve = strength(curve, *o.Value)
	}
	for _, v := range curve {
		if !(v >= 0.05 && v <= 40) {
			return nil, "", errf("each speed in a curve must be between 0.05 and 40")
		}
	}
	for _, id := range o.ids() {
		_, c, err := p.lead(id)
		if err != nil {
			return nil, "", err
		}
		if c.Kind != "media" || c.Freeze || p.FindMedia(c.MediaID).Kind == "image" {
			return nil, "", errf("%s has no speed to change", id)
		}
		if c.Reverse && curve != nil {
			return nil, "", errf("%s plays backwards; speed curves work forwards only", id)
		}
		was := c.Clone()
		c.Ramp = slices.Clone(curve)
		p.follow(c, was, nil)
	}
	if curve == nil {
		return nil, "Even speed", nil
	}
	return nil, "Speed curve", nil
}
