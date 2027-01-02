// Package project holds the edit: media, tracks, clips, and every operation
// that can change them. The app, the CLI and the agents all go through Apply.
package project

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
)

type Project struct {
	Version int      `json:"version"`
	Name    string   `json:"name"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
	FPS     float64  `json:"fps"`
	NextID  int      `json:"nextId"`
	Media   []*Media `json:"media"`
	Tracks  []*Track `json:"tracks"` // display order: top video layer first, audio last
	Markers []Marker `json:"markers"`

	tied tied
}

type Media struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Kind       string  `json:"kind"` // video, audio, image
	Duration   float64 `json:"duration"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	FPS        float64 `json:"fps,omitempty"`
	HasAudio   bool    `json:"hasAudio,omitempty"`
	Codec      string  `json:"codec,omitempty"`
	ColorSpace string  `json:"colorSpace,omitempty"`
	Note       string  `json:"note,omitempty"`
}

type Track struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"` // video, audio
	Name   string  `json:"name"`
	Muted  bool    `json:"muted"`
	Hidden bool    `json:"hidden"`
	Locked bool    `json:"locked"`
	Clips  []*Clip `json:"clips"`
}

type Clip struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"` // media, text, color, graphic, adjust
	MediaID  string    `json:"mediaId,omitempty"`
	Name     string    `json:"name"`
	Start    float64   `json:"start"`    // seconds on the timeline
	Duration float64   `json:"duration"` // seconds on the timeline
	In       float64   `json:"in"`       // seconds into the source
	Speed    float64   `json:"speed"`
	Ramp     []float64 `json:"ramp,omitempty"` // a speed curve: see ramp.go

	Volume    float64 `json:"volume"` // 1 = unchanged, max 4
	Muted     bool    `json:"muted"`
	Denoise   bool    `json:"denoise"`
	Normalize bool    `json:"normalize"`
	FadeIn    float64 `json:"fadeIn"` // picture and sound
	FadeOut   float64 `json:"fadeOut"`

	Fit      string  `json:"fit"` // contain, cover, stretch
	X        float64 `json:"x"`   // offset from centre, fraction of frame width
	Y        float64 `json:"y"`   // offset from centre, fraction of frame height
	Scale    float64 `json:"scale"`
	Rotation float64 `json:"rotation"`
	Opacity  float64 `json:"opacity"`
	FlipH    bool    `json:"flipH"`
	Motion   string  `json:"motion"` // none, zoom-in, zoom-out, pan-left, pan-right

	Color      Color      `json:"color"`
	Fill       string     `json:"fill,omitempty"` // colour clips
	Text       *Text      `json:"text,omitempty"`
	Transition Transition `json:"transition"` // how this clip enters

	Reverse bool             `json:"reverse"`
	Freeze  bool             `json:"freeze"` // hold the frame at In
	Blend   string           `json:"blend"`
	Crop    Crop             `json:"crop"`
	Mask    Mask             `json:"mask"`
	Key     ChromaKey        `json:"key"`
	Effects []Effect         `json:"effects"`
	Keys    map[string][]Key `json:"keys"` // property -> keyframes, in seconds from the clip's start
	LUT     string           `json:"lut"`  // path of a .cube file
	Graphic *Graphic         `json:"graphic,omitempty"`
	Bass    float64          `json:"bass"`            // dB
	Treble  float64          `json:"treble"`          // dB
	Pan     float64          `json:"pan"`             // -1 left .. 1 right
	Voice   bool             `json:"voice"`           // clean up and level speech
	Group   string           `json:"group,omitempty"` // clips with the same one move, split and trim together
}

type Crop struct {
	Left   float64 `json:"left"` // fractions of the clip's picture
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
}

type Mask struct {
	Shape    string  `json:"shape"` // none, rectangle, ellipse
	X        float64 `json:"x"`     // centre offset, fraction of the clip's picture
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	Radius   float64 `json:"radius"`  // 0..1, rounded corners
	Feather  float64 `json:"feather"` // 0..1
	Rotation float64 `json:"rotation"`
	Invert   bool    `json:"invert"`
}

type ChromaKey struct {
	On         bool    `json:"on"`
	Color      string  `json:"color"`
	Similarity float64 `json:"similarity"`
	Smooth     float64 `json:"smooth"`
	Spill      float64 `json:"spill"` // how much colour cast to take off the edges
}

type Effect struct {
	Type   string  `json:"type"`
	Amount float64 `json:"amount"` // 0..1
	Color  string  `json:"color,omitempty"`
	Color2 string  `json:"color2,omitempty"`
	Off    bool    `json:"off,omitempty"`
}

type Key struct {
	T    float64 `json:"t"`
	V    float64 `json:"v"`
	Ease string  `json:"ease"` // towards the next keyframe
}

// Graphic is an SVG drawing, often animated, with {{name|default}} fields.
type Graphic struct {
	SVG      string            `json:"svg"`
	Values   map[string]string `json:"values"`
	Template string            `json:"template,omitempty"`
	Length   float64           `json:"length,omitempty"` // {{end}} when it differs from the clip, as after a split
}

// Animatable lists what can be keyframed, with its limits.
var Animatable = map[string][2]float64{"x": {-3, 3}, "y": {-3, 3}, "scale": {0.02, 10}, "rotation": {-3600, 3600}, "opacity": {0, 1}, "volume": {0, 4}, "blur": {0, 100}}

// Base is a property's value when it has no keyframes.
func (c *Clip) Base(prop string) float64 {
	switch prop {
	case "x":
		return c.X
	case "y":
		return c.Y
	case "scale":
		return c.Scale
	case "rotation":
		return c.Rotation
	case "opacity":
		return c.Opacity
	case "volume":
		return c.Volume
	case "blur":
		return c.Color.Blur
	}
	return 0
}

func Ease(kind string, p float64) float64 {
	switch kind {
	case "hold":
		return 0
	case "smooth":
		return p * p * (3 - 2*p)
	case "in":
		return p * p
	case "out":
		return 1 - (1-p)*(1-p)
	case "overshoot":
		q := p - 1
		return 1 + 2.70158*q*q*q + 1.70158*q*q
	}
	return p
}

// At evaluates a property at a time in seconds from the clip's start.
func (c *Clip) At(prop string, t float64) float64 {
	ks := c.Keys[prop]
	if len(ks) == 0 {
		return c.Base(prop)
	}
	if t <= ks[0].T {
		return ks[0].V
	}
	for i := 1; i < len(ks); i++ {
		if a, b := ks[i-1], ks[i]; t < b.T {
			return a.V + (b.V-a.V)*Ease(a.Ease, (t-a.T)/(b.T-a.T))
		}
	}
	return ks[len(ks)-1].V
}

func (c *Clip) shiftKeys(d float64) {
	if d == 0 || len(c.Keys) == 0 {
		return
	}
	for p, ks := range c.Keys {
		n := make([]Key, len(ks))
		for i, k := range ks {
			k.T = math.Round((k.T+d)*1e6) / 1e6
			n[i] = k
		}
		c.Keys[p] = n
	}
}

func (c *Clip) scaleKeys(f float64) {
	for p, ks := range c.Keys {
		n := make([]Key, len(ks))
		for i, k := range ks {
			k.T = math.Round(k.T*f*1e6) / 1e6
			n[i] = k
		}
		c.Keys[p] = n
	}
}

// normalise fills in settings that older project files do not have.
func (c *Clip) normalise() {
	if c.Blend == "" {
		c.Blend = "normal"
	}
	if c.Mask.Shape == "" {
		c.Mask = Mask{Shape: "none", W: 0.6, H: 0.6}
	}
	if c.Key.Color == "" {
		c.Key = ChromaKey{Color: "#00b140", Similarity: 0.11, Smooth: 0.06, Spill: 0.8}
	}
	if c.Effects == nil {
		c.Effects = []Effect{}
	}
	if c.Keys == nil {
		c.Keys = map[string][]Key{}
	}
	if c.Color.Gamma == 0 {
		c.Color.Gamma = 1
	}
}

type Color struct {
	Brightness  float64 `json:"brightness"`  // 1 = unchanged
	Contrast    float64 `json:"contrast"`    // 1 = unchanged
	Saturation  float64 `json:"saturation"`  // 1 = unchanged, 0 = black and white
	Temperature float64 `json:"temperature"` // -1 cool .. 1 warm
	Sepia       float64 `json:"sepia"`       // 0..1
	Blur        float64 `json:"blur"`        // px on a 1080 frame
	Hue         float64 `json:"hue"`         // degrees
	Gamma       float64 `json:"gamma"`       // 1 = unchanged, higher lifts the mid tones
	Shadows     float64 `json:"shadows"`     // -1..1
	Highlights  float64 `json:"highlights"`  // -1..1
}

type Text struct {
	Content    string  `json:"content"`
	Font       string  `json:"font"`
	Size       float64 `json:"size"` // px on a 1080 frame
	Bold       bool    `json:"bold"`
	Color      string  `json:"color"`
	Align      string  `json:"align"`
	LineHeight float64 `json:"lineHeight"`
	Outline    float64 `json:"outline"`
	OutlineCol string  `json:"outlineColor"`
	Shadow     bool    `json:"shadow"`
	Box        bool    `json:"box"`
	BoxColor   string  `json:"boxColor"`
	BoxOpacity float64 `json:"boxOpacity"`
}

type Transition struct {
	Type     string  `json:"type"`
	Duration float64 `json:"duration"`
}

type Marker struct {
	ID    string  `json:"id"`
	Time  float64 `json:"time"`
	Label string  `json:"label"`
}

var (
	Transitions = []string{"none", "crossfade", "dip-black", "wipe-left", "wipe-right", "slide-left", "slide-right", "slide-up", "zoom", "slide-down", "push-left", "push-up", "circle", "flash", "blur", "spin"}
	Blends      = []string{"normal", "multiply", "screen", "overlay", "add", "darken", "lighten", "difference"}
	Eases       = []string{"linear", "smooth", "in", "out", "overshoot", "hold"}
	Effects     = []string{"sharpen", "glow", "grain", "vignette", "rgb-split", "glitch", "pixelate", "scanlines", "mirror", "posterize", "invert", "duotone", "shadow", "shake"}
	Motions     = []string{"none", "zoom-in", "zoom-out", "pan-left", "pan-right"}
	Fits        = []string{"contain", "cover", "stretch"}
)

func New(name string, w, h int, fps float64) *Project {
	p := &Project{Version: 1, Name: name, Width: w, Height: h, FPS: fps, NextID: 1, Media: []*Media{}, Markers: []Marker{}}
	for _, t := range [][2]string{{"V2", "video"}, {"V1", "video"}, {"A1", "audio"}, {"A2", "audio"}} {
		p.Tracks = append(p.Tracks, &Track{ID: t[0], Kind: t[1], Name: t[0], Clips: []*Clip{}})
	}
	return p
}

func (p *Project) Clone() *Project {
	q := *p
	q.Media = make([]*Media, len(p.Media))
	for i, m := range p.Media {
		c := *m
		q.Media[i] = &c
	}
	q.Tracks = make([]*Track, len(p.Tracks))
	for i, t := range p.Tracks {
		c := *t
		c.Clips = make([]*Clip, len(t.Clips))
		for j, k := range t.Clips {
			c.Clips[j] = k.Clone()
		}
		q.Tracks[i] = &c
	}
	q.Markers = append([]Marker{}, p.Markers...)
	return &q
}

func (c *Clip) Clone() *Clip {
	k := *c
	if c.Text != nil {
		t := *c.Text
		k.Text = &t
	}
	k.Effects = append([]Effect{}, c.Effects...)
	k.Ramp = append([]float64(nil), c.Ramp...)
	k.Keys = make(map[string][]Key, len(c.Keys))
	for p, ks := range c.Keys {
		k.Keys[p] = append([]Key{}, ks...)
	}
	if c.Graphic != nil {
		g := *c.Graphic
		g.Values = make(map[string]string, len(c.Graphic.Values))
		for a, b := range c.Graphic.Values {
			g.Values[a] = b
		}
		k.Graphic = &g
	}
	return &k
}

func (c *Clip) End() float64 { return c.Start + c.Duration }

// Snap rounds a time to the project frame grid.
func (p *Project) Snap(t float64) float64 {
	return math.Round(math.Round(t*p.FPS)/p.FPS*1e6) / 1e6
}
func (p *Project) Frame() float64 { return 1 / p.FPS }

func (p *Project) Duration() float64 {
	d := 0.0
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			d = math.Max(d, c.End())
		}
	}
	return d
}

func (p *Project) FindMedia(id string) *Media {
	for _, m := range p.Media {
		if m.ID == id {
			return m
		}
	}
	for _, m := range p.Media {
		if strings.EqualFold(m.Name, id) || m.Path == id {
			return m
		}
	}
	var hit *Media // the name without its ending, when only one file fits
	for _, m := range p.Media {
		if strings.EqualFold(strings.TrimSuffix(m.Name, filepath.Ext(m.Name)), id) {
			if hit != nil {
				return nil
			}
			hit = m
		}
	}
	return hit
}

func (p *Project) FindTrack(id string) *Track {
	for _, t := range p.Tracks {
		if strings.EqualFold(t.ID, id) {
			return t
		}
	}
	return nil
}

func (p *Project) FindClip(id string) (*Track, *Clip) {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.ID == id {
				return t, c
			}
		}
	}
	return nil, nil
}

func (p *Project) id(prefix string) string {
	s := fmt.Sprintf("%s%d", prefix, p.NextID)
	p.NextID++
	return s
}

func (t *Track) sort() {
	sort.SliceStable(t.Clips, func(i, j int) bool { return t.Clips[i].Start < t.Clips[j].Start })
}

const eps = 1e-4

func (t *Track) busy(from, to float64, except map[string]bool) *Clip {
	for _, c := range t.Clips {
		if !except[c.ID] && c.Start < to-eps && c.End() > from+eps {
			return c
		}
	}
	return nil
}

// Prev returns the clip that ends exactly where c starts, if there is one.
func (t *Track) Prev(c *Clip, frame float64) *Clip {
	for _, k := range t.Clips {
		if k != c && math.Abs(k.End()-c.Start) < frame*0.6 {
			return k
		}
	}
	return nil
}

func defaultClip(kind string) *Clip {
	c := &Clip{Kind: kind, Speed: 1, Volume: 1, Scale: 1, Opacity: 1, Fit: "contain", Motion: "none",
		Color: Color{Brightness: 1, Contrast: 1, Saturation: 1}, Transition: Transition{Type: "none"}}
	c.normalise()
	return c
}

func defaultText() *Text {
	return &Text{Content: "Title", Font: "sans", Size: 110, Bold: true, Color: "#ffffff", Align: "center",
		LineHeight: 1.15, OutlineCol: "#000000", Shadow: true, BoxColor: "#000000", BoxOpacity: 0.6}
}

func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}
