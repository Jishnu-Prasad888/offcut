package project

import (
	"fmt"
	"math"
	"slices"
)

// Clips with the same Group belong together, such as a picture and its sound.
// They move, split, trim, change speed and go as one, whichever of them is
// named. Everything else is set on each clip by itself.

// tied is what one operation has to put right in groups when it is done.
type tied struct {
	pushed map[string]float64 // how far clips were pushed along their own track
	loose  map[string]bool    // clips that followed another one, and may have landed on something
	halves map[string]string  // group and time of a cut -> group of the right-hand parts
}

type placed struct {
	t *Track
	c *Clip
}

func (p *Project) members(group string) []placed {
	var o []placed
	if group != "" {
		for _, t := range p.Tracks {
			for _, c := range t.Clips {
				if c.Group == group {
					o = append(o, placed{t, c})
				}
			}
		}
	}
	return o
}

// mates are the other clips of c's group that may be changed.
func (p *Project) mates(c *Clip) []placed {
	return slices.DeleteFunc(p.members(c.Group), func(x placed) bool { return x.c == c || x.t.Locked })
}

// whole adds the rest of each clip's group to a list of ids.
func (p *Project) whole(ids []string) []string {
	var o []string
	add := func(id string) {
		if !slices.Contains(o, id) {
			o = append(o, id)
		}
	}
	for _, id := range ids {
		add(id)
	}
	for _, id := range ids {
		if _, c := p.FindClip(id); c != nil {
			for _, x := range p.mates(c) {
				add(x.c.ID)
			}
		}
	}
	return o
}

// inStep tells whether two clips show the same stretch at the same time, so
// that a change to the timing of one fits the other as it is.
func inStep(a, b *Clip) bool {
	near := func(x, y float64) bool { return math.Abs(x-y) < 1e-3 }
	return a.Kind == "media" && b.Kind == "media" && !a.Freeze && !b.Freeze && a.Reverse == b.Reverse &&
		near(a.Start, b.Start) && near(a.Duration, b.Duration) && near(a.In, b.In) && near(a.Speed, b.Speed) && slices.Equal(a.Ramp, b.Ramp)
}

// lead finds the clip to change the timing of: for a sound, the picture it is in
// step with, because the neighbours of the picture are the ones that matter.
func (p *Project) lead(id string) (*Track, *Clip, error) {
	t, c, err := p.editable(id)
	if err == nil && t.Kind == "audio" {
		for _, x := range p.mates(c) {
			if x.t.Kind == "video" && inStep(c, x.c) {
				return x.t, x.c, nil
			}
		}
	}
	return t, c, err
}

// follow gives c's new timing to the clips that were in step with it before.
func (p *Project) follow(c, was *Clip, keys func(*Clip)) {
	for _, x := range p.mates(c) {
		if inStep(x.c, was) {
			x.c.Start, x.c.Duration, x.c.In, x.c.Speed, x.c.Reverse = c.Start, c.Duration, c.In, c.Speed, c.Reverse
			x.c.Ramp = slices.Clone(c.Ramp)
			if keys != nil {
				keys(x.c)
			}
			p.tied.loose[x.c.ID] = true
		}
	}
}

func (p *Project) push(id string, d float64) {
	if p.tied.pushed != nil {
		p.tied.pushed[id] += d
	}
}

// halfGroup names the group for the right-hand part of a clip cut at a time.
// When the whole group is cut there, the right-hand parts form their own.
func (p *Project) halfGroup(c *Clip, at float64, id string) string {
	if c.Group == "" {
		return ""
	}
	key := fmt.Sprintf("%s@%.4f", c.Group, at)
	if g, ok := p.tied.halves[key]; ok {
		return g
	}
	g := "g" + id
	for _, x := range p.members(c.Group) {
		if x.c.Start >= at-eps || x.c.End() < at-eps {
			g = c.Group // some of it lies elsewhere, so it stays one group
		}
	}
	if p.tied.halves != nil {
		p.tied.halves[key] = g
	}
	return g
}

// settle brings clips along whose partner was pushed, and finds a free track for
// any that would land on something.
func (p *Project) settle() {
	groups := map[string][]placed{}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Group != "" {
				groups[c.Group] = append(groups[c.Group], placed{t, c})
			}
		}
	}
	gone := map[*Clip]float64{}
	for _, g := range groups {
		for _, m := range g {
			if m.t.Locked {
				continue
			}
			a := m.c.Start - p.tied.pushed[m.c.ID]
			for _, l := range g { // pictures come first
				d := p.tied.pushed[l.c.ID]
				if l.t == m.t || math.Abs(d) < eps {
					continue
				}
				if b := l.c.Start - d; a < b+l.c.Duration-eps && b < a+m.c.Duration-eps { // they played together
					if by := d - p.tied.pushed[m.c.ID]; math.Abs(by) > eps && (m.t.Kind == "audio" || math.Abs(p.tied.pushed[m.c.ID]) < eps) {
						gone[m.c] = by
					}
					break
				}
			}
		}
	}
	for c, by := range gone {
		c.Start = p.Snap(math.Max(0, c.Start+by))
		p.tied.loose[c.ID] = true
	}
	var up []placed
	for _, t := range p.Tracks {
		t.Clips = slices.DeleteFunc(t.Clips, func(c *Clip) bool {
			if p.tied.loose[c.ID] {
				up = append(up, placed{t, c})
				return true
			}
			return false
		})
	}
	slices.SortStableFunc(up, func(a, b placed) int { return cmpf(a.c.Start, b.c.Start) })
	for _, x := range up {
		if x.t.busy(x.c.Start, x.c.End(), nil) != nil {
			x.t = p.freeTrack(x.t, x.c.Start, x.c.End(), nil)
		}
		x.t.Clips = append(x.t.Clips, x.c)
		x.t.sort()
	}
	p.tied.pushed, p.tied.loose = map[string]float64{}, map[string]bool{}
}

func cmpf(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// alone ends groups that only have one clip left.
func (p *Project) alone() {
	n := map[string]int{}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			n[c.Group]++
		}
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if n[c.Group] == 1 {
				c.Group = ""
			}
		}
	}
}

// soundKeys are the settings of a clip that are only heard.
var soundKeys = []string{"volume", "muted", "denoise", "normalize", "bass", "treble", "pan", "voice"}

// soundOf returns the clip that plays c's sound: c, or its partner on an audio track.
func (p *Project) soundOf(c *Clip) *Clip {
	if t, _ := p.FindClip(c.ID); t != nil && t.Kind == "video" && c.Muted {
		for _, x := range p.members(c.Group) {
			if x.t.Kind == "audio" && inStep(c, x.c) {
				return x.c
			}
		}
	}
	return c
}

// liftSound takes the sound out of a video clip and returns it as a clip of its own.
func (p *Project) liftSound(c *Clip) *Clip {
	k := defaultClip("media")
	k.ID, k.MediaID, k.Name = p.id("c"), c.MediaID, c.Name
	k.Start, k.In, k.Duration, k.Speed, k.Reverse = c.Start, c.In, c.Duration, c.Speed, c.Reverse
	k.Ramp = slices.Clone(c.Ramp)
	k.Volume, k.FadeIn, k.FadeOut, k.Denoise, k.Normalize = c.Volume, c.FadeIn, c.FadeOut, c.Denoise, c.Normalize
	k.Bass, k.Treble, k.Pan, k.Voice, k.Transition = c.Bass, c.Treble, c.Pan, c.Voice, c.Transition
	if v := c.Keys["volume"]; len(v) > 0 {
		k.Keys["volume"] = v
		delete(c.Keys, "volume")
	}
	c.Muted, c.Volume, c.Denoise, c.Normalize, c.Bass, c.Treble, c.Pan, c.Voice = true, 1, false, false, 0, 0, 0, false
	return k
}

// placeSound puts a sound on the first audio track with room for it.
func (p *Project) placeSound(k *Clip) error {
	for _, t := range p.Tracks {
		if t.Kind == "audio" && !t.Locked {
			return p.place(k, t.ID, k.Start, "free", nil)
		}
	}
	return p.place(k, p.addTrack("audio").ID, k.Start, "free", nil)
}
