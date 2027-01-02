package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Op is one edit. Only the fields an operation needs are read.
type Op struct {
	Op       string            `json:"op"`
	ID       string            `json:"id,omitempty"`
	IDs      []string          `json:"ids,omitempty"`
	Track    string            `json:"track,omitempty"`
	Curve    []float64         `json:"curve,omitempty"`
	Media    string            `json:"media,omitempty"`
	At       *float64          `json:"at,omitempty"`
	From     *float64          `json:"from,omitempty"`
	To       *float64          `json:"to,omitempty"`
	In       *float64          `json:"in,omitempty"`
	Out      *float64          `json:"out,omitempty"`
	Duration *float64          `json:"duration,omitempty"`
	Delta    *float64          `json:"delta,omitempty"`
	Value    *float64          `json:"value,omitempty"`
	Mode     string            `json:"mode,omitempty"` // when the spot is taken: "" (error), insert, overwrite, free
	Ripple   bool              `json:"ripple,omitempty"`
	All      bool              `json:"all,omitempty"`
	Text     string            `json:"text,omitempty"`
	Kind     string            `json:"kind,omitempty"`
	Set      map[string]any    `json:"set,omitempty"`
	Tracks   []string          `json:"tracks,omitempty"`
	NewMedia *Media            `json:"newMedia,omitempty"`
	Ranges   [][2]float64      `json:"ranges,omitempty"`
	Keys     []Key             `json:"keys,omitempty"`
	Ease     string            `json:"ease,omitempty"`
	Index    *int              `json:"index,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
	As       string            `json:"as,omitempty"` // a name for what this makes, so later operations can say "$name"
}

// named puts ids in place of the "$names" given by earlier operations.
func (o *Op) named(ids map[string]string) error {
	get := func(s *string) error {
		n, ok := strings.CutPrefix(*s, "$")
		if !ok {
			return nil
		}
		id, ok := ids[n]
		if !ok {
			return errf("nothing earlier was named %q; give an operation \"as\":%q first", n, n)
		}
		*s = id
		return nil
	}
	o.IDs, o.Tracks = slices.Clone(o.IDs), slices.Clone(o.Tracks)
	all := []*string{&o.ID, &o.Media, &o.Track}
	for i := range o.IDs {
		all = append(all, &o.IDs[i])
	}
	for i := range o.Tracks {
		all = append(all, &o.Tracks[i])
	}
	for _, s := range all {
		if err := get(s); err != nil {
			return err
		}
	}
	return nil
}

// these belong to an operation of their own, not to a change of settings
var elsewhere = map[string]string{"start": "use move", "duration": "use trim", "in": "use trim", "speed": "use speed", "ramp": "use ramp", "keys": "use key", "effects": "use effect", "graphic": "use graphic", "freeze": "use freeze", "group": "use group and ungroup"}

// fresh refuses settings that would contradict what a new clip is made from.
func fresh(set map[string]any) error {
	for _, k := range []string{"id", "kind", "mediaId", "start", "duration", "in", "freeze", "graphic", "group"} {
		if _, bad := set[k]; bad {
			hint := map[string]string{"start": "use at", "duration": "give it beside the settings", "in": "give it beside the settings"}[k]
			if hint == "" {
				hint = "it follows from what is added"
			}
			return errf("%s cannot be set on a new clip; %s", k, hint)
		}
	}
	return nil
}

func F(v float64) *float64 { return &v }

func (o *Op) ids() []string {
	if o.ID != "" {
		return append([]string{o.ID}, o.IDs...)
	}
	return o.IDs
}

func errf(f string, a ...any) error { return fmt.Errorf(f, a...) }

// run applies one op to p in place and returns the ids it created plus a short label.
func (p *Project) run(o *Op) (created []string, label string, err error) {
	p.tied = tied{pushed: map[string]float64{}, loose: map[string]bool{}, halves: map[string]string{}}
	if created, label, err = p.apply(o); err == nil {
		p.settle()
		p.alone()
	}
	return
}

func (p *Project) apply(o *Op) (created []string, label string, err error) {
	for _, f := range []*float64{o.At, o.From, o.To, o.In, o.Out, o.Duration, o.Delta, o.Value} {
		if f != nil && (math.IsNaN(*f) || math.IsInf(*f, 0) || math.Abs(*f) > 1e6) {
			return nil, "", errf("%s: a time or value is out of range", o.Op)
		}
	}
	switch o.Op {
	case "media.add":
		if o.NewMedia == nil {
			return nil, "", errf("media.add needs newMedia")
		}
		for _, m := range p.Media {
			if m.Path == o.NewMedia.Path {
				return []string{m.ID}, "Already imported " + m.Name, nil
			}
		}
		m := *o.NewMedia
		m.ID = p.id("m")
		p.Media = append(p.Media, &m)
		return []string{m.ID}, "Import " + m.Name, nil

	case "media.remove":
		m := p.FindMedia(o.ID)
		if m == nil {
			return nil, "", errf("no media %q", o.ID)
		}
		for _, t := range p.Tracks {
			t.Clips = slices.DeleteFunc(t.Clips, func(c *Clip) bool { return c.MediaID == m.ID })
			for _, c := range t.Clips {
				if c.Graphic != nil && Footage != nil {
					for _, n := range Footage(c.Graphic.SVG) {
						if footageID(c.Graphic.Values[n]) == m.ID {
							c.Graphic.Values[n] = ""
						}
					}
				}
			}
		}
		p.Media = slices.DeleteFunc(p.Media, func(x *Media) bool { return x == m })
		return nil, "Remove " + m.Name, nil

	case "media.set":
		m := p.FindMedia(o.ID)
		if m == nil {
			return nil, "", errf("no media %q", o.ID)
		}
		for k, v := range o.Set {
			s, ok := v.(string)
			if !ok || (k != "name" && k != "note") {
				return nil, "", errf("media can only change name and note (text)")
			}
			if k == "name" {
				m.Name = s
			} else {
				m.Note = s
			}
		}
		return nil, "Update " + m.Name, nil

	case "clip.add":
		return p.addMedia(o)

	case "text.add", "color.add", "graphic.add", "adjust.add":
		c := defaultClip("text")
		if o.Op == "adjust.add" {
			c.Kind, c.Name = "adjust", "Adjustment"
		} else if o.Op == "graphic.add" {
			c.Kind, c.Name = "graphic", "Graphic"
			c.Graphic = &Graphic{SVG: o.Text, Values: map[string]string{}, Template: o.Kind}
			if o.Kind != "" {
				c.Name = strings.ToUpper(o.Kind[:1]) + strings.ReplaceAll(o.Kind[1:], "-", " ")
			}
			if o.Text == "" {
				if Template == nil {
					return nil, "", errf("graphic.add needs text (the SVG) or kind (a template)")
				}
				if c.Graphic.SVG = Template(o.Kind); c.Graphic.SVG == "" {
					return nil, "", errf("no graphic template %q; run `offcut graphics` for the list", o.Kind)
				}
			}
			if err := p.setValues(c, o.Values); err != nil {
				return nil, "", err
			}
			if o.Kind != "" {
				p.fillFootage(c)
			}
		} else if o.Op == "text.add" {
			c.Text = defaultText()
			if o.Text != "" {
				c.Text.Content = o.Text
			}
			c.Name = firstLine(c.Text.Content)
		} else {
			c.Kind, c.Fill, c.Name = "color", "#000000", "Colour"
		}
		c.Duration = 4
		if o.Duration != nil {
			c.Duration = *o.Duration
		}
		c.ID = p.id("c")
		if err := fresh(o.Set); err != nil {
			return nil, "", err
		}
		if err := patchClip(c, o.Set); err != nil {
			return nil, "", err
		}
		at := p.Duration()
		if o.At != nil {
			at = *o.At
		}
		tr := o.Track
		mode := o.Mode
		if tr == "" {
			if o.Op != "color.add" { // titles go above the picture by default
				tr = p.topFree(at, at+c.Duration)
			} else {
				tr = "V1"
			}
			if mode == "" {
				mode = "free"
			}
		}
		if err := p.place(c, tr, at, mode, nil); err != nil {
			return nil, "", err
		}
		return []string{c.ID}, "Add " + c.Name, nil

	case "clip.set":
		ids := o.ids()
		if len(ids) == 0 {
			return nil, "", errf("clip.set needs a clip id")
		}
		for _, id := range ids {
			_, c, err := p.editable(id)
			if err != nil {
				return nil, "", err
			}
			for _, k := range []string{"id", "kind", "mediaId", "start", "duration", "in", "speed", "freeze", "keys", "effects", "graphic", "group"} {
				if _, bad := o.Set[k]; bad {
					hint := elsewhere[k]
					if hint == "" {
						hint = "it is fixed"
					}
					return nil, "", errf("%s cannot be set directly; %s", k, hint)
				}
			}
			if v, ok := o.Set["lut"].(string); ok && v != "" && CheckLUT != nil {
				if err := CheckLUT(v); err != nil {
					return nil, "", err
				}
			}
			was, set := c.Clone(), o.Set
			if s := p.soundOf(c); s != c { // the sound is a clip of its own
				own := map[string]any{}
				set = map[string]any{}
				for k, v := range o.Set {
					if slices.Contains(soundKeys, k) {
						own[k] = v
					} else {
						set[k] = v
					}
				}
				if len(own) > 0 {
					if _, _, err := p.editable(s.ID); err != nil {
						return nil, "", err
					}
					if err := patchClip(s, own); err != nil {
						return nil, "", err
					}
				}
			}
			if v, ok := o.Set["reverse"].(bool); ok && v && (c.Kind != "media" || p.FindMedia(c.MediaID).Kind == "image") {
				return nil, "", errf("%s has nothing to play backwards", id)
			}
			if err := patchClip(c, set); err != nil {
				return nil, "", err
			}
			if c.Reverse != was.Reverse {
				p.follow(c, was, nil)
			}
		}
		ks := []string{}
		for k := range o.Set {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		return nil, "Change " + strings.Join(ks, ", "), nil

	case "clip.ramp":
		return p.ramp(o)

	case "graphic.set": // change a graphic's fields, or its drawing
		for _, id := range o.ids() {
			_, c, err := p.editable(id)
			if err != nil {
				return nil, "", err
			}
			if c.Graphic == nil {
				return nil, "", errf("%s is not a graphic", id)
			}
			if o.Text != "" {
				c.Graphic.SVG = o.Text
			}
			if err := p.setValues(c, o.Values); err != nil {
				return nil, "", err
			}
		}
		return nil, "Change graphic", nil

	case "effect.add", "effect.set", "effect.remove", "effect.move":
		return nil, strings.ToUpper(o.Op[7:8]) + o.Op[8:] + " effect", p.effect(o)

	case "keys.set", "key.put", "key.remove":
		return nil, "Animate " + o.Kind, p.keys(o)

	case "clip.freeze": // hold one frame, pushing the rest along
		t, c, err := p.editable(o.ID)
		if err != nil {
			return nil, "", err
		}
		m := p.FindMedia(c.MediaID)
		if m == nil || m.Kind != "video" || c.Freeze {
			return nil, "", errf("only moving video can be frozen")
		}
		if o.At == nil {
			return nil, "", errf("freeze needs a time")
		}
		at, d := p.Snap(*o.At), 2.0
		if o.Duration != nil {
			d = math.Max(p.Frame(), *o.Duration)
		}
		if at < c.Start-eps || at >= c.End()-eps {
			return nil, "", errf("%.2f is not inside %s", at, o.ID)
		}
		k := c.Clone()
		k.ID, k.Freeze, k.Muted, k.Reverse, k.Group = p.id("c"), true, true, false, ""
		k.In, k.Ramp = c.Source(at-c.Start), nil
		if c.Reverse {
			k.In = math.Max(0, c.In+(c.End()-at)*c.Speed-p.Frame())
		}
		k.FadeIn, k.FadeOut, k.Transition, k.Duration, k.Motion, k.Speed = 0, 0, Transition{Type: "none"}, p.Snap(d), "none", 1
		for prop := range k.Keys { // stay exactly as the picture was at that moment
			v := c.At(prop, at-c.Start)
			k.Keys[prop] = []Key{{T: 0, V: v, Ease: "linear"}}
		}
		if at > c.Start+eps {
			for _, x := range append([]placed{{t, c}}, p.mates(c)...) {
				if x.c.Start < at-eps && x.c.End() > at+eps {
					created = append(created, p.splitAt(x.t, x.c, at).ID)
				}
			}
		}
		t.shift(at, k.Duration, "", p)
		k.Start = at
		t.Clips = append(t.Clips, k)
		t.sort()
		return append([]string{k.ID}, created...), "Freeze frame", nil

	case "clip.source": // same clip, different file
		_, c, err := p.editable(o.ID)
		if err != nil {
			return nil, "", err
		}
		m := p.FindMedia(o.Media)
		if m == nil || c.Kind != "media" {
			return nil, "", errf("clip.source needs a footage clip and media")
		}
		was := c.Clone()
		if o.In != nil {
			c.In = math.Max(0, *o.In)
		}
		if m.Kind != "image" && c.In+c.Duration*c.Speed > m.Duration+0.1 {
			c.In = was.In
			return nil, "", errf("%s is too short for this clip", m.Name)
		}
		if c.In != was.In && m.HasAudio { // the sound in step with it comes from the new file too
			for _, x := range p.mates(c) {
				if inStep(x.c, was) && x.c.MediaID == was.MediaID {
					x.c.MediaID, x.c.Name, x.c.In = m.ID, m.Name, c.In
				}
			}
		}
		c.MediaID, c.Name = m.ID, m.Name
		return nil, "Replace source", nil

	case "clip.speed":
		if o.Value == nil || *o.Value < 0.1 || *o.Value > 10 {
			return nil, "", errf("speed must be between 0.1 and 10")
		}
		for _, id := range o.ids() {
			t, c, err := p.lead(id)
			if err != nil {
				return nil, "", err
			}
			if c.Kind != "media" || c.Freeze || p.FindMedia(c.MediaID).Kind == "image" {
				return nil, "", errf("%s has no speed to change", id)
			}
			old, was := c.End(), c.Clone()
			c.scaleKeys(was.Speed / *o.Value)
			c.Duration = math.Max(p.Frame(), p.Snap(c.Duration*c.Speed / *o.Value))
			c.Speed = *o.Value
			p.follow(c, was, func(k *Clip) { k.scaleKeys(was.Speed / *o.Value) })
			d := c.End() - old
			if o.Ripple || d > 0 {
				if d > 0 && !o.Ripple { // only push when something is in the way
					if hit := t.busy(c.Start, c.End(), map[string]bool{c.ID: true}); hit != nil {
						d = c.End() - hit.Start
					} else {
						d = 0
					}
				}
				t.shift(old, d, c.ID, p)
			}
			p.settle() // the next one may be a partner of a clip that was pushed
		}
		return nil, fmt.Sprintf("Speed %gx", *o.Value), nil

	case "clip.move":
		return nil, "Move", p.move(o)

	case "clip.trim":
		return nil, "Trim", p.trim(o)

	case "clip.slip": // same place and length, another moment of the source: at is a source time, delta moves it
		for _, id := range o.ids() {
			_, c, err := p.lead(id)
			if err != nil {
				return nil, "", err
			}
			m := p.FindMedia(c.MediaID)
			if m == nil || m.Kind == "image" {
				return nil, "", errf("%s has no other moment to show", id)
			}
			was, in := c.Clone(), c.In
			if o.At != nil {
				in = *o.At
			} else if o.Delta != nil {
				in += *o.Delta
			} else {
				return nil, "", errf("slip needs a source time, or how far to go")
			}
			used := c.Duration * c.Speed
			if c.Freeze {
				used = p.Frame()
			}
			c.In = math.Max(0, math.Min(in, m.Duration-used))
			p.follow(c, was, nil)
		}
		return nil, "Show another moment", nil

	case "clip.split":
		if o.At == nil {
			return nil, "", errf("split needs a time")
		}
		at := p.Snap(*o.At)
		ids := p.whole(o.ids())
		for _, t := range p.Tracks {
			for _, c := range slices.Clone(t.Clips) {
				if (slices.Contains(ids, c.ID) || (o.All && !t.Locked)) && c.Start < at-eps && c.End() > at+eps {
					if t.Locked {
						return nil, "", errf("track %s is locked", t.ID)
					}
					created = append(created, p.splitAt(t, c, at).ID)
				}
			}
		}
		if len(created) == 0 {
			return nil, "", errf("nothing to split at %.3f", at)
		}
		return created, "Split", nil

	case "clip.delete":
		ids := o.ids()
		if len(ids) == 0 {
			return nil, "", errf("delete needs clip ids")
		}
		done := map[string]bool{}
		for _, id := range ids {
			if done[id] {
				continue
			}
			t, c, err := p.lead(id)
			if err != nil {
				return nil, "", err
			}
			for _, x := range append(p.mates(c), placed{t, c}) {
				x.t.Clips = slices.DeleteFunc(x.t.Clips, func(k *Clip) bool { return k == x.c })
				done[x.c.ID] = true
			}
			if o.Ripple {
				t.shift(c.End(), -c.Duration, "", p)
			}
			p.settle()
		}
		return nil, fmt.Sprintf("Delete %s", plural(len(ids), "clip")), nil

	case "clip.duplicate":
		done := map[string]bool{}
		for _, id := range o.ids() {
			if done[id] {
				continue
			}
			t, c, err := p.lead(id)
			if err != nil {
				return nil, "", err
			}
			mates := p.mates(c)
			k := c.Clone()
			k.ID = p.id("c")
			if done[c.ID] = true; k.Group != "" {
				k.Group = "g" + k.ID
			}
			at := c.End()
			if o.At != nil {
				at = *o.At
			}
			mode := o.Mode
			if mode == "" {
				mode = "insert"
			}
			from := c.Start
			if err := p.place(k, t.ID, at, mode, nil); err != nil {
				return nil, "", err
			}
			created = append(created, k.ID)
			by := k.Start - from
			for i, x := range mates { // copied before clips that were pushed along take their sound with them
				done[x.c.ID] = true
				mates[i].c = x.c.Clone()
			}
			p.settle()
			for _, x := range mates {
				x.c.ID, x.c.Group = p.id("c"), k.Group
				if err := p.place(x.c, x.t.ID, x.c.Start+by, "free", nil); err != nil {
					return nil, "", err
				}
				created = append(created, x.c.ID)
			}
		}
		return created, "Duplicate", nil

	case "clip.detach": // move a video clip's sound to its own audio clip
		for _, id := range o.ids() {
			_, c, err := p.editable(id)
			if err != nil {
				return nil, "", err
			}
			m := p.FindMedia(c.MediaID)
			if m == nil || m.Kind != "video" || !m.HasAudio || c.Muted {
				return nil, "", errf("%s has no sound to detach", id)
			}
			k := p.liftSound(c)
			if err := p.placeSound(k); err != nil {
				return nil, "", err
			}
			created = append(created, k.ID)
		}
		return created, "Detach audio", nil

	case "clip.group":
		ids := p.whole(o.ids())
		if len(ids) < 2 {
			return nil, "", errf("a group needs at least two clips")
		}
		g := p.id("g")
		for _, id := range ids {
			_, c, err := p.editable(id)
			if err != nil {
				return nil, "", err
			}
			c.Group = g
		}
		return nil, "Group", nil

	case "clip.ungroup":
		n := 0
		for _, id := range o.ids() {
			_, c, err := p.editable(id)
			if err != nil {
				return nil, "", err
			}
			for _, x := range p.members(c.Group) {
				x.c.Group = ""
				n++
			}
		}
		if n == 0 {
			return nil, "", errf("not part of a group")
		}
		return nil, "Ungroup", nil

	case "range.delete": // cut time out of the edit
		rs := o.Ranges
		if len(rs) == 0 {
			if o.From == nil || o.To == nil || *o.To <= *o.From {
				return nil, "", errf("cut needs a start and a later end")
			}
			rs = [][2]float64{{*o.From, *o.To}}
		}
		rs = slices.Clone(rs)
		slices.SortFunc(rs, func(a, b [2]float64) int { return int(math.Copysign(1, b[0]-a[0])) }) // last first
		total := 0.0
		for i, r := range rs {
			if r[1] <= r[0] || (i > 0 && r[1] > rs[i-1][0]+eps) {
				return nil, "", errf("ranges must not be empty or overlap")
			}
			a, b := p.Snap(r[0]), p.Snap(r[1])
			if b <= a {
				continue
			}
			p.cutRange(a, b, o.Tracks, !strings.EqualFold(o.Mode, "leave-gap"))
			total += b - a
		}
		if len(o.Tracks) > 0 { // only these tracks were meant
			p.tied.pushed = map[string]float64{}
		}
		return nil, fmt.Sprintf("Cut %.2fs", total), nil

	case "gaps.close":
		for _, t := range p.Tracks {
			if t.Locked || (o.Track != "" && !strings.EqualFold(o.Track, t.ID)) || (o.Track == "" && t.ID != "V1") {
				continue
			}
			at := 0.0
			for _, c := range t.Clips {
				was := c.Start
				c.Start = p.Snap(at)
				p.push(c.ID, c.Start-was)
				at = c.End()
			}
		}
		return nil, "Close gaps", nil

	case "transition.set":
		if !slices.Contains(Transitions, o.Kind) {
			return nil, "", errf("unknown transition %q; choose %s", o.Kind, strings.Join(Transitions, ", "))
		}
		d := 0.5
		if o.Duration != nil {
			d = *o.Duration
		}
		for _, id := range o.ids() {
			_, c, err := p.editable(id)
			if err != nil {
				return nil, "", err
			}
			c.Transition = Transition{Type: "none"}
			if o.Kind != "none" {
				c.Transition = Transition{Type: o.Kind, Duration: p.Snap(d)}
			}
			if s := p.soundOf(c); s != c { // the sound crosses over with the picture
				s.Transition = c.Transition
			}
		}
		return nil, "Transition " + o.Kind, nil

	case "track.add":
		kind := o.Kind
		if kind == "" {
			kind = "video"
		}
		if kind != "video" && kind != "audio" {
			return nil, "", errf("track kind must be video or audio")
		}
		return []string{p.addTrack(kind).ID}, "Add track", nil

	case "track.remove":
		t := p.FindTrack(o.ID)
		if t == nil {
			return nil, "", errf("no track %q", o.ID)
		}
		n := 0
		for _, x := range p.Tracks {
			if x.Kind == t.Kind {
				n++
			}
		}
		if n == 1 {
			return nil, "", errf("%s is the only %s track", t.ID, t.Kind)
		}
		if t.Locked {
			return nil, "", errf("track %s is locked", t.ID)
		}
		p.Tracks = slices.DeleteFunc(p.Tracks, func(x *Track) bool { return x == t })
		return nil, "Remove track " + t.ID, nil

	case "track.set":
		t := p.FindTrack(o.ID)
		if t == nil {
			return nil, "", errf("no track %q", o.ID)
		}
		for k, v := range o.Set {
			b, isB := v.(bool)
			s, isS := v.(string)
			switch {
			case k == "muted" && isB:
				t.Muted = b
			case k == "hidden" && isB:
				t.Hidden = b
			case k == "locked" && isB:
				t.Locked = b
			case k == "name" && isS:
				t.Name = s
			default:
				return nil, "", errf("track settings are name (text), muted, hidden, locked (true/false)")
			}
		}
		return nil, "Update track " + t.ID, nil

	case "marker.add":
		if o.At == nil {
			return nil, "", errf("marker needs a time")
		}
		m := Marker{ID: p.id("k"), Time: p.Snap(math.Max(0, *o.At)), Label: o.Text}
		p.Markers = append(p.Markers, m)
		slices.SortFunc(p.Markers, func(a, b Marker) int { return int(math.Copysign(1, a.Time-b.Time)) })
		return []string{m.ID}, "Add marker", nil

	case "marker.remove":
		n := len(p.Markers)
		p.Markers = slices.DeleteFunc(p.Markers, func(m Marker) bool { return m.ID == o.ID })
		if len(p.Markers) == n {
			return nil, "", errf("no marker %q", o.ID)
		}
		return nil, "Remove marker", nil

	case "project.set":
		for k, v := range o.Set {
			f, isF := v.(float64)
			s, isS := v.(string)
			switch {
			case k == "name" && isS && s != "":
				p.Name = s
			case (k == "width" || k == "height") && isF:
				if f < 128 || f > 7680 {
					return nil, "", errf("%s must be between 128 and 7680", k)
				}
				n := int(f) &^ 1
				if k == "width" {
					p.Width = n
				} else {
					p.Height = n
				}
			case k == "fps" && isF:
				if f < 10 || f > 120 {
					return nil, "", errf("fps must be between 10 and 120")
				}
				p.FPS = f
				for _, t := range p.Tracks {
					end := 0.0
					for _, c := range t.Clips {
						a, b := p.Snap(c.Start), p.Snap(c.End())
						a = math.Max(a, end)
						c.Start, c.Duration = a, math.Max(p.Snap(b-a), p.Snap(p.Frame()))
						end = c.End()
					}
				}
			default:
				return nil, "", errf("project settings are name, width, height, fps")
			}
		}
		return nil, "Project settings", nil
	}
	return nil, "", errf("unknown operation %q", o.Op)
}

func (p *Project) editable(id string) (*Track, *Clip, error) {
	t, c := p.FindClip(id)
	if c == nil {
		return nil, nil, errf("no clip %q", id)
	}
	if t.Locked {
		return nil, nil, errf("track %s is locked", t.ID)
	}
	return t, c, nil
}

func (p *Project) addMedia(o *Op) ([]string, string, error) {
	m := p.FindMedia(o.Media)
	if m == nil {
		return nil, "", errf("no media %q", o.Media)
	}
	c := defaultClip("media")
	c.MediaID, c.Name = m.ID, m.Name
	if m.Kind == "image" {
		c.Duration = 5
	} else {
		if o.In != nil {
			c.In = math.Max(0, *o.In)
		}
		out := m.Duration
		if o.Out != nil {
			out = math.Min(*o.Out, m.Duration)
		}
		if out <= c.In {
			return nil, "", errf("the out point must be after the in point (source is %.2fs long)", m.Duration)
		}
		c.Duration = out - c.In
	}
	if err := fresh(o.Set); err != nil {
		return nil, "", err
	}
	if v, ok := o.Set["lut"].(string); ok && v != "" && CheckLUT != nil {
		if err := CheckLUT(v); err != nil {
			return nil, "", err
		}
	}
	if err := patchClip(c, o.Set); err != nil {
		return nil, "", err
	}
	if m.Kind != "image" { // in and out are source times, so a fast clip is shorter on the timeline
		if c.Speed < 0.1 || c.Speed > 10 {
			return nil, "", errf("speed must be between 0.1 and 10")
		}
		c.Duration /= c.Speed
	} else if c.Speed != 1 {
		return nil, "", errf("%s has no speed to change", m.Name)
	}
	if o.Duration != nil {
		if m.Kind != "image" && *o.Duration > c.Duration+p.Frame() {
			return nil, "", errf("%s only has %.2fs from there", m.Name, c.Duration)
		}
		c.Duration = *o.Duration
	}
	c.Duration = math.Floor(c.Duration*p.FPS+0.01) / p.FPS
	tr, mode := o.Track, o.Mode
	music := tr == "" && m.Kind == "audio" // may share the track with the sound of videos
	if tr == "" {
		tr = "V1"
		if m.Kind == "audio" {
			tr = "A1"
			if mode == "" {
				mode = "free"
			}
		}
		if p.FindTrack(tr) == nil {
			for _, t := range p.Tracks {
				if (t.Kind == "audio") == (m.Kind == "audio") {
					tr = t.ID
				}
			}
		}
	}
	at := 0.0
	if o.At != nil {
		at = *o.At
	} else if t := p.FindTrack(tr); t != nil {
		for _, k := range t.Clips {
			if !music || k.Group == "" {
				at = k.End()
			}
		}
	}
	c.ID = p.id("c")
	if err := p.place(c, tr, at, mode, nil); err != nil {
		return nil, "", err
	}
	if t, _ := p.FindClip(c.ID); t.Kind == "video" && m.Kind == "video" && m.HasAudio && !c.Muted {
		p.settle() // clips that were pushed along make room for the sound first
		k := p.liftSound(c)
		k.Group = "g" + c.ID
		c.Group = k.Group
		return []string{c.ID, k.ID}, "Add " + m.Name, p.placeSound(k)
	}
	return []string{c.ID}, "Add " + m.Name, nil
}

func (p *Project) kindFor(c *Clip) string {
	if c.Kind == "media" {
		if m := p.FindMedia(c.MediaID); m != nil && m.Kind == "audio" {
			return "audio"
		}
	}
	return "video"
}

// place puts c on a track at a time and settles any collision according to mode.
func (p *Project) place(c *Clip, track string, at float64, mode string, except map[string]bool) error {
	t := p.FindTrack(track)
	if t == nil {
		return errf("no track %q", track)
	}
	if t.Locked {
		return errf("track %s is locked", t.ID)
	}
	if p.kindFor(c) == "audio" && t.Kind != "audio" {
		return errf("%s is audio, so it needs an audio track", c.Name)
	}
	if t.Kind == "audio" && c.Kind != "media" {
		return errf("titles, graphics and colours need a video track")
	}
	if t.Kind == "audio" {
		if m := p.FindMedia(c.MediaID); m != nil && m.Kind == "image" {
			return errf("images need a video track")
		}
	}
	c.Start = p.Snap(math.Max(0, at))
	c.Duration = math.Max(p.Snap(c.Duration), p.Snap(p.Frame()))
	hit := t.busy(c.Start, c.End(), except)
	if hit != nil {
		switch mode {
		case "insert":
			at := c.Start
			for _, k := range t.Clips { // snap to the nearer edge of the clip we landed on
				if !except[k.ID] && k.Start < at-eps && k.End() > at+eps {
					if at-k.Start < k.Duration/2 {
						at = k.Start
					} else {
						at = k.End()
					}
					break
				}
			}
			c.Start = p.Snap(at)
			first := math.Inf(1)
			for _, k := range t.Clips {
				if !except[k.ID] && k.Start >= c.Start-eps {
					first = math.Min(first, k.Start)
				}
			}
			if push := c.End() - first; push > eps {
				t.shift(c.Start, push, "", p)
			}
		case "overwrite":
			p.replace(t, c.Start, c.End(), except)
		case "free":
			t = p.freeTrack(t, c.Start, c.End(), except)
		default:
			return errf("%s is taken from %.2f to %.2f by %s (%s). Use insert to push it along, overwrite to replace it, or another track", t.ID, hit.Start, hit.End(), hit.ID, hit.Name)
		}
	}
	t.Clips = append(t.Clips, c)
	t.sort()
	return nil
}

func (p *Project) freeTrack(t *Track, a, b float64, except map[string]bool) *Track {
	i := slices.Index(p.Tracks, t)
	if t.Kind == "video" {
		for j := i; j >= 0; j-- {
			if x := p.Tracks[j]; x.Kind == "video" && !x.Locked && x.busy(a, b, except) == nil {
				return x
			}
		}
	} else {
		for j := i; j < len(p.Tracks); j++ {
			if x := p.Tracks[j]; x.Kind == "audio" && !x.Locked && x.busy(a, b, except) == nil {
				return x
			}
		}
	}
	return p.addTrack(t.Kind)
}

// topFree picks the lowest video track that is clear of picture from a to b at
// and above it, so a title lands on top of everything visible.
func (p *Project) topFree(a, b float64) string {
	pick := ""
	for _, t := range p.Tracks {
		if t.Kind != "video" || t.Locked || t.busy(a, b, nil) != nil {
			break
		}
		pick = t.ID
	}
	if pick == "" || pick == "V1" {
		if pick == "V1" {
			for _, t := range p.Tracks {
				if t.ID == "V2" {
					return "V2"
				}
			}
		}
		return p.addTrack("video").ID
	}
	return pick
}

func (p *Project) addTrack(kind string) *Track {
	letter := "V"
	if kind == "audio" {
		letter = "A"
	}
	n := 1
	for p.FindTrack(fmt.Sprintf("%s%d", letter, n)) != nil {
		n++
	}
	id := fmt.Sprintf("%s%d", letter, n)
	t := &Track{ID: id, Kind: kind, Name: id, Clips: []*Clip{}}
	if kind == "video" {
		p.Tracks = append([]*Track{t}, p.Tracks...)
	} else {
		p.Tracks = append(p.Tracks, t)
	}
	return t
}

func (t *Track) shift(from, delta float64, except string, p *Project) {
	for _, k := range t.Clips {
		if k.ID != except && k.Start >= from-eps {
			was := k.Start
			k.Start = p.Snap(math.Max(0, k.Start+delta))
			p.push(k.ID, k.Start-was)
		}
	}
}

// splitAt cuts c in two and returns the right-hand part.
func (p *Project) splitAt(t *Track, c *Clip, at float64) *Clip {
	k := c.Clone()
	k.ID = p.id("c")
	k.Group = p.halfGroup(c, at, k.ID)
	left := at - c.Start
	k.Start, k.Duration = at, p.Snap(c.End()-at)
	if c.Reverse && !c.Freeze {
		c.In += (c.Duration - left) * c.Speed
	} else if !c.Freeze {
		k.In = c.Source(left)
		if x := left / c.Duration; len(c.Ramp) > 1 { // each half keeps its part of the curve, so nothing on screen changes
			all, y := c.Duration*c.Speed, c.Warp(x)
			r := c.Ramp
			c.Ramp, k.Ramp = part(r, 0, x), part(r, x, 1)
			c.Speed, k.Speed = all*y/left, all*(1-y)/(c.Duration-left)
		}
	}
	if c.Graphic != nil && c.Graphic.Length == 0 { // both halves keep the timing of the whole
		c.Graphic.Length, k.Graphic.Length = c.Duration, c.Duration
	}
	k.shiftKeys(-left)
	k.FadeIn, k.Transition = 0, Transition{Type: "none"}
	c.Duration, c.FadeOut = p.Snap(left), 0
	t.Clips = append(t.Clips, k)
	t.sort()
	return k
}

func (p *Project) clear(t *Track, a, b float64, except map[string]bool) {
	for _, c := range slices.Clone(t.Clips) {
		if except[c.ID] || c.End() <= a+eps || c.Start >= b-eps {
			continue
		}
		if c.Start < a-eps {
			r := p.splitAt(t, c, a)
			c = r
		}
		if c.End() > b+eps {
			p.splitAt(t, c, b)
		}
		t.Clips = slices.DeleteFunc(t.Clips, func(k *Clip) bool { return k == c })
	}
}

// replace clears a stretch of a track, along with the sound of the pictures there.
func (p *Project) replace(t *Track, a, b float64, except map[string]bool) {
	if t.Kind == "video" {
		for _, c := range slices.Clone(t.Clips) {
			if except[c.ID] || c.End() <= a+eps || c.Start >= b-eps {
				continue
			}
			for _, x := range p.mates(c) {
				if x.t.Kind == "audio" && !except[x.c.ID] {
					others := map[string]bool{}
					for _, k := range x.t.Clips {
						others[k.ID] = k != x.c
					}
					p.clear(x.t, a, b, others)
				}
			}
		}
	}
	p.clear(t, a, b, except)
}

func (p *Project) cutRange(a, b float64, tracks []string, ripple bool) {
	for _, t := range p.Tracks {
		if t.Locked || (len(tracks) > 0 && !slices.ContainsFunc(tracks, func(s string) bool { return strings.EqualFold(s, t.ID) })) {
			continue
		}
		p.clear(t, a, b, nil)
		if ripple {
			t.shift(b, a-b, "", p)
		}
	}
	if ripple && len(tracks) == 0 {
		ms := p.Markers[:0:0]
		for _, m := range p.Markers {
			if m.Time >= b {
				m.Time = p.Snap(m.Time - (b - a))
			} else if m.Time > a {
				m.Time = a
			}
			ms = append(ms, m)
		}
		p.Markers = ms
	}
}

func (p *Project) move(o *Op) error {
	ids := o.ids()
	if len(ids) == 0 {
		return errf("move needs clip ids")
	}
	type item = placed
	var items, sounds []item // sounds go where the picture of their group goes
	lo := math.Inf(1)
	for _, id := range p.whole(ids) {
		t, c, err := p.editable(id)
		if err != nil {
			return err
		}
		if t.Kind == "audio" && slices.ContainsFunc(p.mates(c), func(x placed) bool { return x.t.Kind == "video" }) {
			sounds = append(sounds, item{t, c})
		} else {
			items = append(items, item{t, c})
		}
		lo = math.Min(lo, c.Start)
	}
	ft, fc := p.FindClip(ids[0])
	delta := 0.0
	if o.At != nil {
		delta = *o.At - fc.Start
	} else if o.Delta != nil {
		delta = *o.Delta
	}
	if lo+delta < 0 {
		delta = -lo
	}
	// track offset, from the first clip
	step := 0
	if o.Track != "" {
		dst := p.FindTrack(o.Track)
		if dst == nil {
			return errf("no track %q", o.Track)
		}
		step = slices.Index(p.Tracks, dst) - slices.Index(p.Tracks, ft)
	}
	n := len(items) + len(sounds)
	goes := func(it item) *Track {
		j := slices.Index(p.Tracks, it.t) + step
		if j < 0 || j >= len(p.Tracks) || n > 1 && (p.Tracks[j].Kind != it.t.Kind || it.t.Kind != ft.Kind) {
			return it.t
		}
		return p.Tracks[j]
	}
	slices.SortFunc(items, func(a, b item) int { return int(math.Copysign(1, a.c.Start-b.c.Start)) })
	dsts := make([]*Track, len(items))
	for i, it := range items {
		dsts[i] = goes(it)
	}
	was := map[*Clip]float64{}
	for _, it := range items {
		was[it.c] = it.c.Start
	}
	// lift everything first, then put it down
	for _, it := range slices.Concat(items, sounds) {
		it.t.Clips = slices.DeleteFunc(it.t.Clips, func(k *Clip) bool { return k == it.c })
	}
	if o.Ripple {
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			it.t.shift(it.c.End(), -it.c.Duration, "", p)
			if dsts[i] == it.t && it.c.Start+delta > it.c.Start {
				delta -= it.c.Duration // the target moved left with the closed gap
				if lo+delta < 0 {
					delta = -lo
				}
			}
		}
	}
	p.settle()
	for i, it := range items {
		if err := p.place(it.c, dsts[i].ID, it.c.Start+delta, o.Mode, nil); err != nil {
			return err
		}
		p.settle()
	}
	for _, s := range sounds {
		by, far := delta, math.Inf(1)
		for _, it := range items { // the nearest picture of the group
			if d := math.Abs(was[it.c] - s.c.Start); it.c.Group == s.c.Group && d < far {
				by, far = it.c.Start-was[it.c], d
			}
		}
		if err := p.place(s.c, goes(s).ID, s.c.Start+by, "free", nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) trim(o *Op) error {
	t, c, err := p.lead(o.ID)
	if err != nil {
		return err
	}
	was, keyed := c.Clone(), 0.0
	defer func() { p.follow(c, was, func(k *Clip) { k.shiftKeys(keyed) }) }()
	if len(o.IDs) > 0 {
		return errf("trim works on one clip at a time")
	}
	var m *Media
	if c.Kind == "media" {
		m = p.FindMedia(c.MediaID)
	}
	timed := m != nil && m.Kind != "image" && !c.Freeze
	start, end, in := c.Start, c.End(), c.In
	if c.Reverse && timed { // work on the source as if it ran forwards
		in = m.Duration - (c.In + c.Duration*c.Speed)
	}
	if o.In != nil || o.Out != nil { // source times
		if !timed {
			return errf("%s has no source times; trim it with start and end", c.ID)
		}
		if c.Reverse {
			return errf("%s plays backwards; trim it with start and end", c.ID)
		}
		out := c.In + c.Duration*c.Speed
		if o.In != nil {
			in = math.Max(0, *o.In)
		}
		if o.Out != nil {
			out = math.Min(m.Duration, *o.Out)
		}
		end = start + (out-in)/c.Speed
	}
	if o.From != nil { // timeline times
		s := p.Snap(math.Max(0, *o.From))
		if timed {
			s = math.Max(s, start-in/c.Speed)
			in += (s - start) * c.Speed
		}
		start = s
	}
	if o.To != nil {
		end = *o.To
	}
	if o.Duration != nil {
		end = start + *o.Duration
	}
	if timed {
		end = math.Min(end, start+(m.Duration-in)/c.Speed)
		end = math.Floor((end-start)*p.FPS+0.01)/p.FPS + start
	}
	start, end = p.Snap(start), p.Snap(end)
	if end-start < p.Frame()*0.9 {
		return errf("that would leave nothing of %s", c.ID)
	}
	oldStart, oldEnd := c.Start, c.End()
	c.Start, c.Duration, c.In = start, p.Snap(end-start), math.Max(0, in)
	if c.Reverse && timed {
		c.In = math.Max(0, m.Duration-in-c.Duration*c.Speed)
	}
	if o.From != nil {
		keyed = oldStart - start
		c.shiftKeys(keyed)
	}
	if o.Ripple {
		if start != oldStart { // keep the clip where it was and pull the rest in
			c.Start = oldStart
		}
		t.shift(oldEnd, c.End()-oldEnd, c.ID, p)
		return nil
	}
	if hit := t.busy(c.Start, c.End(), map[string]bool{c.ID: true}); hit != nil {
		switch o.Mode {
		case "overwrite":
			p.replace(t, c.Start, c.End(), map[string]bool{c.ID: true})
		case "clamp":
			for _, k := range t.Clips {
				if k == c {
					continue
				}
				if k.End() <= oldStart+eps && k.End() > c.Start {
					if timed && !c.Reverse {
						c.In += (k.End() - c.Start) * c.Speed
					}
					keyed += c.Start - k.End()
					c.shiftKeys(c.Start - k.End())
					c.Duration = p.Snap(c.End() - k.End())
					c.Start = k.End()
				}
				if k.Start >= oldEnd-eps && k.Start < c.End() {
					if timed && c.Reverse {
						c.In += (c.End() - k.Start) * c.Speed
					}
					c.Duration = p.Snap(k.Start - c.Start)
				}
			}
		default:
			return errf("%s would run into %s (%s). Use ripple to push it along", c.ID, hit.ID, hit.Name)
		}
	}
	return nil
}

var hexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// patchClip sets fields by name; nested ones use dots, such as text.size.
func patchClip(c *Clip, set map[string]any) error {
	if len(set) == 0 {
		return nil
	}
	m := toMap(c)
	for k, v := range set {
		if _, own := m[k]; !own && !strings.Contains(k, ".") { // contrast means color.contrast, and size text.size
			for _, part := range []string{"text", "color"} {
				if sub, ok := m[part].(map[string]any); ok {
					if _, ok := sub[k]; ok {
						k = part + "." + k
						break
					}
				}
			}
		}
		parts := strings.Split(k, ".")
		if len(parts) == 1 {
			if sub, ok := v.(map[string]any); ok { // {"text":{"size":90}}
				dst, ok := m[k].(map[string]any)
				if !ok {
					return errf("this clip has no %q", k)
				}
				for a, b := range sub {
					dst[a] = b
				}
				continue
			}
			if _, isObj := m[k].(map[string]any); isObj {
				return errf("%s has parts; use for example %s.%s", k, k, map[string]string{"color": "saturation", "text": "size", "transition": "type", "key": "on", "mask": "shape", "crop": "left"}[k])
			}
			m[k] = v
			continue
		}
		sub, ok := m[parts[0]].(map[string]any)
		if len(parts) != 2 || !ok {
			return errf("this clip has no %q", k)
		}
		sub[parts[1]] = v
	}
	b, _ := json.Marshal(m)
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var n Clip
	if err := d.Decode(&n); err != nil {
		msg := err.Error()
		msg = strings.Replace(msg, "json: ", "", 1)
		msg = strings.Replace(msg, "Go struct field Clip.", "", 1)
		return errf("%s", msg)
	}
	n.normalise()
	if err := n.validate(); err != nil {
		return err
	}
	if n.Kind == "text" && c.Name == firstLine(c.Text.Content) {
		n.Name = firstLine(n.Text.Content)
	}
	*c = n
	return nil
}

func (c *Clip) validate() error {
	rng := func(name string, v, lo, hi float64) error {
		if math.IsNaN(v) || v < lo || v > hi {
			return errf("%s must be between %g and %g", name, lo, hi)
		}
		return nil
	}
	oneOf := func(name, v string, opts []string) error {
		if !slices.Contains(opts, v) {
			return errf("%s must be one of %s", name, strings.Join(opts, ", "))
		}
		return nil
	}
	hex := func(name, v string) error {
		if !hexRe.MatchString(v) {
			return errf("%s must be a colour like #ff8800", name)
		}
		return nil
	}
	errs := []error{
		rng("volume", c.Volume, 0, 4), rng("fadeIn", c.FadeIn, 0, 60), rng("fadeOut", c.FadeOut, 0, 60),
		rng("x", c.X, -3, 3), rng("y", c.Y, -3, 3), rng("scale", c.Scale, 0.02, 10), rng("rotation", c.Rotation, -360, 360),
		rng("opacity", c.Opacity, 0, 1), rng("color.brightness", c.Color.Brightness, 0, 3), rng("color.contrast", c.Color.Contrast, 0, 3),
		rng("color.saturation", c.Color.Saturation, 0, 3), rng("color.temperature", c.Color.Temperature, -1, 1),
		rng("color.sepia", c.Color.Sepia, 0, 1), rng("color.blur", c.Color.Blur, 0, 100),
		oneOf("fit", c.Fit, Fits), oneOf("motion", c.Motion, Motions), oneOf("transition.type", c.Transition.Type, Transitions),
		rng("transition.duration", c.Transition.Duration, 0, 10),
	}
	if c.Kind == "color" {
		errs = append(errs, hex("fill", c.Fill))
	}
	errs = append(errs,
		rng("color.hue", c.Color.Hue, -360, 360), rng("color.gamma", c.Color.Gamma, 0.2, 5), rng("color.shadows", c.Color.Shadows, -1, 1), rng("color.highlights", c.Color.Highlights, -1, 1),
		rng("crop.left", c.Crop.Left, 0, 0.95), rng("crop.right", c.Crop.Right, 0, 0.95), rng("crop.top", c.Crop.Top, 0, 0.95), rng("crop.bottom", c.Crop.Bottom, 0, 0.95),
		rng("mask.x", c.Mask.X, -1, 1), rng("mask.y", c.Mask.Y, -1, 1), rng("mask.w", c.Mask.W, 0.01, 3), rng("mask.h", c.Mask.H, 0.01, 3), rng("mask.radius", c.Mask.Radius, 0, 1),
		rng("mask.feather", c.Mask.Feather, 0, 1), rng("mask.rotation", c.Mask.Rotation, -360, 360), rng("key.similarity", c.Key.Similarity, 0.01, 1), rng("key.smooth", c.Key.Smooth, 0, 1), rng("key.spill", c.Key.Spill, 0, 1),
		rng("bass", c.Bass, -20, 20), rng("treble", c.Treble, -20, 20), rng("pan", c.Pan, -1, 1), hex("key.color", c.Key.Color),
		oneOf("blend", c.Blend, Blends), oneOf("mask.shape", c.Mask.Shape, []string{"none", "rectangle", "ellipse"}))
	if c.Crop.Left+c.Crop.Right > 0.98 || c.Crop.Top+c.Crop.Bottom > 0.98 {
		errs = append(errs, errf("that crop leaves nothing"))
	}
	drawn := c.Kind == "text" || c.Kind == "graphic"
	if len(c.Effects) > 12 {
		errs = append(errs, errf("a clip can have at most 12 effects"))
	}
	for _, e := range c.Effects {
		errs = append(errs, oneOf("effect", e.Type, Effects), rng(e.Type+" amount", e.Amount, 0, 1))
		if e.Color != "" {
			errs = append(errs, hex("effect color", e.Color))
		}
		if e.Color2 != "" {
			errs = append(errs, hex("effect color2", e.Color2))
		}
		if (drawn || c.Kind == "adjust") && e.Type != "shadow" && e.Type != "shake" {
			errs = append(errs, errf("%s works on footage, images and colour clips; titles and graphics can use shadow and shake", e.Type))
		}
	}
	if (c.Key.On || c.LUT != "") && c.Kind != "media" {
		errs = append(errs, errf("green screen and LUTs need footage or an image"))
	}
	if c.Kind == "adjust" && (c.Blend != "normal" || len(c.Effects) > 0) {
		errs = append(errs, errf("an adjustment changes colour, tone and blur of what is below it; put effects on the clips themselves"))
	}
	if (drawn || c.Kind == "adjust") && (c.Color.Gamma != 1 || c.Color.Shadows != 0 || c.Color.Highlights != 0) {
		errs = append(errs, errf("gamma, shadows and highlights work on footage and images"))
	}
	for p, ks := range c.Keys {
		lim, ok := Animatable[p]
		if !ok {
			errs = append(errs, errf("%q cannot be animated; choose x, y, scale, rotation, opacity, volume or blur", p))
			continue
		}
		if len(ks) > 300 {
			errs = append(errs, errf("at most 300 keyframes for %s", p))
		}
		for i, k := range ks {
			errs = append(errs, rng(p+" keyframe", k.V, lim[0], lim[1]), oneOf("ease", k.Ease, Eases))
			if i > 0 && k.T <= ks[i-1].T {
				errs = append(errs, errf("%s keyframes must be in order of time", p))
			}
		}
	}
	if (c.Kind == "graphic") != (c.Graphic != nil) {
		errs = append(errs, errf("graphic clips need a drawing"))
	}
	if t := c.Text; t != nil {
		errs = append(errs, rng("text.size", t.Size, 8, 800), rng("text.lineHeight", t.LineHeight, 0.6, 3), rng("text.outline", t.Outline, 0, 40),
			rng("text.boxOpacity", t.BoxOpacity, 0, 1), hex("text.color", t.Color), hex("text.outlineColor", t.OutlineCol), hex("text.boxColor", t.BoxColor),
			oneOf("text.align", t.Align, []string{"left", "center", "right"}))
		if FontExists != nil && !FontExists(t.Font) {
			errs = append(errs, errf("no font %q; run `offcut fonts` for the list", t.Font))
		}
	}
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// FontExists is set by the program so this package does not depend on fonts.
var FontExists func(string) bool

// Template returns a built-in graphic, and CheckSVG vets one. Both are set by the program.
var (
	Template func(string) string
	CheckSVG func(svg string, values map[string]string) error
	Footage  func(src string) []string // the fields of a scene that take a video or picture
	CheckLUT func(path string) error
)

// footageID takes the file out of "m3@2.5*0.5", which is how a scene names footage.
func footageID(v string) string {
	if v = strings.TrimPrefix(v, "media:"); v == "small" {
		return ""
	}
	if i := strings.IndexAny(v, "@*"); i >= 0 {
		v = v[:i]
	}
	return v
}

// fillFootage puts the project's own videos into a template's empty places, so it shows something at once.
func (p *Project) fillFootage(c *Clip) {
	if Footage == nil {
		return
	}
	var have []string
	for _, kind := range []string{"video", "image"} {
		for _, m := range p.Media {
			if m.Kind == kind {
				have = append(have, m.ID)
			}
		}
	}
	if len(have) == 0 {
		return
	}
	for i, n := range Footage(c.Graphic.SVG) {
		if _, ok := c.Graphic.Values[n]; !ok {
			m := p.FindMedia(have[i%len(have)])
			v := m.ID
			if r := i / len(have); r > 0 && m.Duration > 2 { // the same video again: show another part of it
				v += fmt.Sprintf("@%.2f", math.Mod(float64(r)*m.Duration*0.37, m.Duration*0.8))
			}
			c.Graphic.Values[n] = v
		}
	}
}

func (p *Project) setValues(c *Clip, vs map[string]string) error {
	for k, v := range vs {
		if len(v) > 2000 {
			return errf("%s is too long", k)
		}
		c.Graphic.Values[k] = v
	}
	if Footage != nil {
		for _, n := range Footage(c.Graphic.SVG) {
			if id := footageID(c.Graphic.Values[n]); id != "" {
				if m := p.FindMedia(id); m == nil || m.Kind == "audio" {
					return errf("%s needs a video or picture from the project, such as m1 or m1@2.5 to start 2.5 seconds in; there is no %q", n, id)
				}
			}
		}
	}
	if CheckSVG != nil {
		return CheckSVG(c.Graphic.SVG, c.Graphic.Values)
	}
	return nil
}

func (p *Project) effect(o *Op) error {
	for _, id := range o.ids() {
		_, c, err := p.editable(id)
		if err != nil {
			return err
		}
		es := slices.Clone(c.Effects)
		at := slices.IndexFunc(es, func(e Effect) bool { return e.Type == o.Kind })
		if o.Index != nil {
			at = *o.Index
		}
		switch o.Op {
		case "effect.add":
			e := Effect{Type: o.Kind, Amount: 0.5}
			switch o.Kind {
			case "duotone":
				e.Amount, e.Color, e.Color2 = 1, "#2b1055", "#ffb36b"
			case "shadow":
				e.Color = "#000000"
			case "mirror", "invert":
				e.Amount = 1
			}
			es = append(es, e)
			at = len(es) - 1
			fallthrough
		case "effect.set":
			if at < 0 || at >= len(es) {
				return errf("%s has no such effect", id)
			}
			m := toMap(es[at])
			for k, v := range o.Set {
				m[k] = v
			}
			b, _ := json.Marshal(m)
			d := json.NewDecoder(bytes.NewReader(b))
			d.DisallowUnknownFields()
			var e Effect
			if err := d.Decode(&e); err != nil {
				return errf("effects have amount (0 to 1), color, color2 and off")
			}
			es[at] = e
		case "effect.remove":
			if o.All {
				es = []Effect{}
			} else if at < 0 || at >= len(es) {
				return errf("%s has no such effect", id)
			} else {
				es = slices.Delete(es, at, at+1)
			}
		case "effect.move":
			if at < 0 || at >= len(es) || o.To == nil || int(*o.To) < 0 || int(*o.To) >= len(es) {
				return errf("%s has no such effect", id)
			}
			e := es[at]
			es = slices.Insert(slices.Delete(es, at, at+1), int(*o.To), e)
		}
		c.Effects = es
		if err := c.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) keys(o *Op) error {
	if _, ok := Animatable[o.Kind]; !ok {
		return errf("%q cannot be animated; choose x, y, scale, rotation, opacity, volume or blur", o.Kind)
	}
	for _, id := range o.ids() {
		_, c, err := p.editable(id)
		if err == nil && o.Kind == "volume" {
			_, c, err = p.editable(p.soundOf(c).ID)
		}
		if err != nil {
			return err
		}
		ks := slices.Clone(c.Keys[o.Kind])
		same := func(k Key) bool { return o.At != nil && math.Abs(k.T-*o.At) < p.Frame()*0.6 }
		switch o.Op {
		case "keys.set":
			ks = slices.Clone(o.Keys)
		case "key.put":
			if o.At == nil || o.Value == nil {
				return errf("key.put needs at and value")
			}
			ease := o.Ease
			if i := slices.IndexFunc(ks, same); i >= 0 && ease == "" {
				ease = ks[i].Ease
			}
			ks = append(slices.DeleteFunc(ks, same), Key{T: p.Snap(*o.At), V: *o.Value, Ease: ease})
		case "key.remove":
			n := len(ks)
			if ks = slices.DeleteFunc(ks, same); len(ks) == n {
				return errf("there is no %s keyframe there", o.Kind)
			}
		}
		for i := range ks {
			if ks[i].Ease == "" {
				ks[i].Ease = "smooth"
			}
		}
		slices.SortFunc(ks, func(a, b Key) int { return int(math.Copysign(1, a.T-b.T)) })
		if len(ks) == 0 {
			delete(c.Keys, o.Kind)
		} else {
			c.Keys[o.Kind] = ks
		}
		if err := c.validate(); err != nil {
			return err
		}
	}
	return nil
}

// Check confirms the invariants every other part relies on.
func (p *Project) Check() error {
	ids := map[string]bool{}
	for _, t := range p.Tracks {
		t.sort()
		var prev *Clip
		for _, c := range t.Clips {
			if ids[c.ID] {
				return errf("duplicate clip id %s", c.ID)
			}
			ids[c.ID] = true
			if c.Duration <= 0 || c.Start < 0 {
				return errf("clip %s has an invalid position", c.ID)
			}
			if prev != nil && c.Start < prev.End()-eps {
				return errf("clips %s and %s overlap on %s", prev.ID, c.ID, t.ID)
			}
			if c.Kind == "media" && p.FindMedia(c.MediaID) == nil {
				return errf("clip %s refers to missing media %s", c.ID, c.MediaID)
			}
			if (c.Kind == "text") != (c.Text != nil) {
				return errf("clip %s has the wrong kind", c.ID)
			}
			if err := c.validate(); err != nil {
				return errf("clip %s: %w", c.ID, err)
			}
			prev = c
		}
	}
	return nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}
