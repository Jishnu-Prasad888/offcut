// Package render turns a project into ffmpeg filter graphs. A timeline is cut
// into short segments that only decode what they show; segments run side by
// side and are cached, so a re-export after a small change only redoes that part.
package render

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"offcut/internal/fonts"
	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
)

type layer struct {
	c        *project.Clip
	m        *project.Media
	from, to float64 // visible time on the timeline, including any tail under the next clip's transition
	push     string  // the next clip pushes this one out
	pushFor  float64
	flash    bool
	dip      float64 // when the next clip dips through black, fade out over this long after the end
}

func span(s *project.Track, p *project.Project) []layer {
	var ls []layer
	for i, c := range s.Clips {
		l := layer{c: c, from: c.Start, to: c.End()}
		if c.Kind == "media" {
			l.m = p.FindMedia(c.MediaID)
		}
		if i+1 < len(s.Clips) {
			n := s.Clips[i+1]
			if n.Transition.Type != "none" && n.Transition.Duration > 0 && s.Prev(n, p.Frame()) == c {
				d := math.Min(n.Transition.Duration, n.Duration)
				switch n.Transition.Type {
				case "dip-black", "flash":
					d = p.Snap(d / 2)
					l.dip, l.flash = d, n.Transition.Type == "flash"
				case "push-left", "push-up":
					l.push, l.pushFor = n.Transition.Type, d
				}
				l.to = p.Snap(n.Start + d)
			}
		}
		ls = append(ls, l)
	}
	return ls
}

// layers lists what is on screen between a and b, bottom first.
func layers(p *project.Project, a, b float64) []layer {
	var out []layer
	for i := len(p.Tracks) - 1; i >= 0; i-- {
		t := p.Tracks[i]
		if t.Kind != "video" || t.Hidden {
			continue
		}
		for _, l := range span(t, p) {
			if l.from < b-1e-4 && l.to > a+1e-4 && (l.c.Opacity > 0 || animated(l.c, "opacity")) && (l.m == nil || l.m.Kind != "audio") {
				out = append(out, l)
			}
		}
	}
	return out
}

type size struct{ W, H int }

func fpsArg(f float64) string {
	for _, n := range []int{24, 30, 60, 120} {
		if math.Abs(f-float64(n)*1000/1001) < 0.005 {
			return fmt.Sprintf("%d/1001", n*1000)
		}
	}
	return fmt.Sprintf("%g", f)
}

func ev(v float64) int       { return max(2, int(math.Round(v/2))*2) }
func hexCol(s string) string { return "0x" + strings.TrimPrefix(s, "#") }

// contentSize is the box a clip fills at scale 1.
func contentSize(l layer, out size) (w, h float64) {
	W, H := float64(out.W), float64(out.H)
	if l.m == nil || l.m.Width == 0 {
		return W, H
	}
	mw, mh := float64(l.m.Width), float64(l.m.Height)
	switch l.c.Fit {
	case "cover", "stretch":
		return W, H
	}
	k := math.Min(W/mw, H/mh)
	return mw * k, mh * k
}

type graph struct {
	p      *project.Project
	args   []string
	filt   []string
	inputs int
	n      int
	fps    float64
	out    size
}

func (g *graph) input(a ...string) int {
	g.args = append(g.args, a...)
	g.inputs++
	return g.inputs - 1
}
func (g *graph) label() string { g.n++; return fmt.Sprintf("n%d", g.n) }

func colorFilters(c project.Color, u float64) []string {
	var f []string
	if c.Gamma != 1 || c.Shadows != 0 || c.Highlights != 0 {
		v := fmt.Sprintf("pow(val/255,%.5f)", 1/c.Gamma)
		f = append(f, fmt.Sprintf("lutrgb=r='%[1]s':g='%[1]s':b='%[1]s'", fmt.Sprintf("clip(255*(%[1]s+%.4[2]f*pow(1-%[1]s,3)*pow(%[1]s,0.5)+%.4[3]f*pow(%[1]s,3)),0,255)", v, c.Shadows*1.2, c.Highlights*0.6)))
	}
	if c.Brightness != 1 || c.Contrast != 1 || c.Temperature != 0 {
		// same order as the preview: warmth, brightness, contrast
		ch := func(gain float64) string {
			return fmt.Sprintf("clip((clip(clip(val*%.5f,0,255)*%.5f,0,255)-127.5)*%.5f+127.5,0,255)", gain, c.Brightness, c.Contrast)
		}
		t := c.Temperature
		f = append(f, fmt.Sprintf("lutrgb=r='%s':g='%s':b='%s'", ch(1+0.2*t), ch(1+0.03*math.Abs(t)), ch(1-0.25*t)))
	}
	mat := func(m [9]float64) string {
		return fmt.Sprintf("colorchannelmixer=rr=%.5f:rg=%.5f:rb=%.5f:gr=%.5f:gg=%.5f:gb=%.5f:br=%.5f:bg=%.5f:bb=%.5f", m[0], m[1], m[2], m[3], m[4], m[5], m[6], m[7], m[8])
	}
	if s := c.Saturation; s != 1 { // the CSS saturate() matrix
		m := [9]float64{.213 + .787*s, .715 - .715*s, .072 - .072*s, .213 - .213*s, .715 + .285*s, .072 - .072*s, .213 - .213*s, .715 - .715*s, .072 + .928*s}
		f = append(f, clampMat(m, mat)...)
	}
	if c.Hue != 0 { // the CSS hue-rotate() matrix
		a := c.Hue * math.Pi / 180
		k, n := math.Cos(a), math.Sin(a)
		f = append(f, clampMat([9]float64{.213 + .787*k - .213*n, .715 - .715*k - .715*n, .072 - .072*k + .928*n, .213 - .213*k + .143*n, .715 + .285*k + .140*n, .072 - .072*k - .283*n, .213 - .213*k - .787*n, .715 - .715*k + .715*n, .072 + .928*k + .072*n}, mat)...)
	}
	if s := 1 - c.Sepia; c.Sepia > 0 { // the CSS sepia() matrix
		f = append(f, mat([9]float64{.393 + .607*s, .769 - .769*s, .189 - .189*s, .349 - .349*s, .686 + .314*s, .168 - .168*s, .272 - .272*s, .534 - .534*s, .131 + .869*s}))
	}
	if c.Blur > 0 {
		f = append(f, fmt.Sprintf("gblur=sigma=%.3f:steps=2", c.Blur*u))
	}
	return f
}

// colorchannelmixer only accepts -2..2, which saturation up to 3 exceeds.
func clampMat(m [9]float64, mat func([9]float64) string) []string {
	for i := range m {
		m[i] = math.Max(-2, math.Min(2, m[i]))
	}
	return []string{mat(m)}
}

// chain strings filters together and splits off branches when a step needs one.
type chain struct {
	g   *graph
	src string // current label
	f   []string
	rgb bool // full-range RGB with alpha, rather than BT.709 video
}

func (k *chain) add(f ...string) { k.f = append(k.f, f...) }
func (k *chain) flush() string {
	if len(k.f) > 0 {
		o := k.g.label()
		k.g.filt = append(k.g.filt, fmt.Sprintf("[%s]%s[%s]", k.src, strings.Join(k.f, ","), o))
		k.src, k.f = o, nil
	}
	return k.src
}
func (k *chain) split() (a, b string) {
	s := k.flush()
	a, b = k.g.label(), k.g.label()
	k.g.filt = append(k.g.filt, fmt.Sprintf("[%s]split[%s][%s]", s, a, b))
	return
}
func (k *chain) join(expr string, in ...string) {
	o := k.g.label()
	k.g.filt = append(k.g.filt, "["+strings.Join(in, "][")+"]"+expr+"["+o+"]")
	k.src = o
}
func (k *chain) toRGB() {
	if !k.rgb {
		k.add("scale=in_color_matrix=bt709:in_range=tv")
		k.rgb = true
	}
	k.add("format=gbrap")
}
func (k *chain) toYUV(alpha bool) {
	pf := "yuv420p"
	if alpha {
		pf = "yuva420p"
	}
	if k.rgb {
		k.add("scale=out_color_matrix=bt709:out_range=tv")
		k.rgb = false
	}
	k.add("format=" + pf)
}

// trueColour undoes what ffmpeg's SVG reader does: it hands over colours already
// multiplied by their transparency, which would darken soft edges and fades twice.
func (k *chain) trueColour() {
	k.add("format=gbrap")
	x, y := k.split()
	a1, a2, c := k.g.label(), k.g.label(), k.g.label()
	k.g.filt = append(k.g.filt,
		fmt.Sprintf("[%s]alphaextract,format=gray,split[%s][%s]", y, a1, a2),
		fmt.Sprintf("[%s]format=gbrp[%s]", a1, c))
	col := k.g.label()
	k.g.filt = append(k.g.filt, fmt.Sprintf("[%s]format=gbrp[%s]", x, col))
	div := "'if(y,min(255,round(x*255/y)),0)'"
	o := k.g.label()
	k.g.filt = append(k.g.filt, fmt.Sprintf("[%s][%s]lut2=c0=%[3]s:c1=%[3]s:c2=%[3]s[%[4]s]", col, c, div, o))
	k.join("alphamerge,format=gbrap", o, a2)
}

// videoBlack is written this way because the fade filter takes plain "black" to
// mean zero on clips with transparency, which is darker than black in video.
const videoBlack = "0x000001"

// command changes a filter setting over time: value(t) for each frame.
func (g *graph) command(from, dur float64, target string, value func(t float64) string) (string, error) {
	var b strings.Builder
	last := ""
	for i := 0; float64(i) <= dur*g.fps+1; i++ {
		t := from + float64(i)/g.fps
		v := value(t)
		if v != last {
			fmt.Fprintf(&b, "%.6f %s;\n", math.Max(0, t-0.4/g.fps), strings.ReplaceAll(v, "@", target))
			last = v
		}
	}
	f, err := textFile(b.String(), ".cmd")
	return "sendcmd=f='" + filtEsc(f) + "'", err
}

// keyExpr writes a property's keyframes as an ffmpeg expression of T, nested as
// a balanced tree because ffmpeg limits how deep an expression can go.
func keyExpr(c *project.Clip, prop, T string) string {
	ks := c.Keys[prop]
	var seg func(lo, hi int) string
	seg = func(lo, hi int) string { // pieces lo..hi-1; piece i runs from key i-1 to key i
		if hi-lo > 1 {
			m := (lo + hi) / 2
			return fmt.Sprintf("if(lt(%s,%.6f),%s,%s)", T, ks[m-1].T, seg(lo, m), seg(m, hi))
		}
		switch {
		case lo == 0:
			return fmt.Sprintf("%.6f", ks[0].V)
		case lo == len(ks):
			return fmt.Sprintf("%.6f", ks[lo-1].V)
		}
		a, b := ks[lo-1], ks[lo]
		p := fmt.Sprintf("((%s-%.6f)/%.6f)", T, a.T, b.T-a.T)
		switch a.Ease {
		case "hold":
			return fmt.Sprintf("%.6f", a.V)
		case "smooth":
			p = fmt.Sprintf("(%[1]s*%[1]s*(3-2*%[1]s))", p)
		case "in":
			p = fmt.Sprintf("(%[1]s*%[1]s)", p)
		case "out":
			p = fmt.Sprintf("(1-(1-%[1]s)*(1-%[1]s))", p)
		case "overshoot":
			p = fmt.Sprintf("(1+2.70158*pow(%[1]s-1,3)+1.70158*pow(%[1]s-1,2))", p)
		}
		return fmt.Sprintf("(%.6f+%.6f*%s)", a.V, b.V-a.V, p)
	}
	return seg(0, len(ks)+1)
}

func animated(c *project.Clip, prop string) bool { return len(c.Keys[prop]) > 0 }

// layer builds one clip and returns its label plus overlay x/y expressions.
func (g *graph) layer(l layer, a, b float64, bottom bool) (label, x, y, enable string, full bool, err error) {
	c := l.c
	W, H := float64(g.out.W), float64(g.out.H)
	u := math.Min(W, H) / 1080
	ls, le := math.Max(l.from, a), math.Min(l.to, b)
	local := ls - c.Start // clip-local time of the first frame we need
	dur := le - ls
	rate := fpsArg(g.fps)
	fail := func(e error) (string, string, string, string, bool, error) { return "", "", "", "", false, e }

	base := c.Scale
	if animated(c, "scale") { // draw at the largest size it reaches, then shrink
		base = 0.02
		from, to := 0.0, c.Duration
		if !sized(c) { // nothing is measured in pixels, so each piece can choose for itself
			from, to = local, math.Min(c.Duration, local+dur)
		}
		for t := from; t <= to+1e-6; t += 1 / g.fps {
			base = math.Max(base, c.At("scale", t))
		}
		base = math.Min(base, 3)
		if l.m != nil && !sized(c) { // enlarging comes last: no more pixels than the source has
			cw, ch := contentSize(l, g.out)
			base = math.Min(base, math.Max(1, math.Min(float64(l.m.Width)/cw, float64(l.m.Height)/ch)))
		}
	}
	bw, bh := contentSize(l, g.out)
	fw, fh := bw*base, bh*base
	w, h := ev(fw), ev(fh)
	trans := c.Transition.Type
	td := math.Min(c.Transition.Duration, c.Duration)
	inTrans := trans != "none" && td > 0 && local < td-1e-4
	is := func(ts ...string) bool {
		for _, t := range ts {
			if inTrans && trans == t {
				return true
			}
		}
		return false
	}

	var es []project.Effect
	shake, live := 0.0, animated(c, "blur")
	for _, e := range c.Effects {
		if e.Off || (e.Amount == 0 && e.Type != "duotone") {
			continue
		}
		if e.Type == "shake" {
			shake = e.Amount
			continue
		}
		live = live || e.Type == "grain" || e.Type == "glitch"
		es = append(es, e)
	}

	k := &chain{g: g}
	still, opaque, ramped := false, true, false
	switch {
	case c.Kind == "text":
		still, opaque = true, false
		if k.src, err = g.title(c.Text, w, h, u*base); err != nil {
			return fail(err)
		}
		k.rgb = true
	case c.Kind == "graphic":
		opaque = false
		var idx int
		var spread string
		if idx, still, spread, err = g.graphic(c, local, dur, w, h); err != nil {
			return fail(fmt.Errorf("%s: %w", c.Name, err))
		}
		k.src, k.rgb = fmt.Sprintf("%d:v:0", idx), true
		if still {
			k.add("trim=end_frame=1")
		}
		if !graphic.IsScene(c.Graphic.SVG) {
			k.trueColour()
		}
		if spread != "" {
			k.add(spread)
		}
	case c.Kind == "color":
		still = true
		idx := g.input("-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=%dx%d:r=%s:d=1,format=rgba", hexCol(c.Fill), w, h, rate))
		k.src, k.rgb = fmt.Sprintf("%d:v:0", idx), true
		k.add("trim=end_frame=1")
	case l.m.Kind == "image":
		still = true
		opaque = !strings.Contains("png webp gif apng tiff svg", l.m.Codec) || l.m.Codec == ""
		k.src, k.rgb = fmt.Sprintf("%d:v:0", g.input("-i", "file:"+l.m.Path)), true
		k.add("trim=end_frame=1")
		if l.m.Codec == "svg" {
			k.trueColour()
		}
	default:
		// a tail past the end of the source freezes on its last frame
		last := math.Max(0, l.m.Duration-1.5/math.Max(l.m.FPS, 1))
		switch {
		case c.Freeze:
			still = true
			k.src = fmt.Sprintf("%d:v:0", g.input("-ss", seekTo(math.Min(c.In, last)), "-i", "file:"+l.m.Path))
			k.add("trim=end_frame=1")
		case c.Reverse:
			n := int(math.Round(dur * g.fps))
			lo := c.In + (c.Duration-local-dur)*c.Speed
			if lo < 0 { // the tail holds the first frame of the source
				n -= int(math.Round(-lo / c.Speed * g.fps))
				lo = 0
			}
			k.src = fmt.Sprintf("%d:v:0", g.input("-ss", seekTo(math.Min(lo, last)), "-t", fmt.Sprintf("%.6f", dur*c.Speed+0.25), "-i", "file:"+l.m.Path))
			k.add(retime(c.Speed), "fps="+rate+":start_time=0", fmt.Sprintf("trim=end_frame=%d", max(1, n)), "reverse", fmt.Sprintf("setpts=N/(%s)/TB", rate))
		default:
			if len(c.Ramp) > 1 {
				src, to := c.Source(local), c.Source(local+dur)
				k.src = fmt.Sprintf("%d:v:0", g.input("-ss", seekTo(math.Min(src, last)), "-t", fmt.Sprintf("%.6f", to-src+0.25), "-i", "file:"+l.m.Path))
				ramped = true // several moments for each frame, averaged below, so rushing footage streaks as it would in a camera
				k.add(ramp(c, local, dur), fmt.Sprintf("fps=%s*%d:start_time=0", rate, shutter))
				break
			}
			src := c.In + local*c.Speed
			k.src = fmt.Sprintf("%d:v:0", g.input("-ss", seekTo(math.Min(src, last)), "-t", fmt.Sprintf("%.6f", dur*c.Speed+0.25), "-i", "file:"+l.m.Path))
			k.add(retime(c.Speed), "fps="+rate+":start_time=0")
		}
	}

	if c.FlipH {
		k.add("hflip")
	}
	if l.m != nil {
		conv := media.InMatrix(l.m) + ":out_color_matrix=bt709:out_range=tv"
		if l.m.Kind == "image" { // stays full-range RGB until the final conversion
			conv = "flags=lanczos,format=rgba"
		}
		sw, sh := w, h
		if c.Fit == "cover" {
			r := math.Max(fw/float64(l.m.Width), fh/float64(l.m.Height))
			sw, sh = max(w, ev(float64(l.m.Width)*r)), max(h, ev(float64(l.m.Height)*r))
		}
		k.add(fmt.Sprintf("scale=%d:%d:%s", sw, sh, conv), "setsar=1")
		if sw != w || sh != h {
			k.add(fmt.Sprintf("crop=%d:%d", w, h))
		}
	}
	if ramped {
		k.add(fmt.Sprintf("tmix=frames=%d", shutter), "fps="+rate+":start_time=0")
	}
	// From here on t is the clip's own time. Stills are looped as late as possible,
	// so steps that never change run on one frame only.
	timed := false
	clock := func() {
		if timed {
			return
		}
		timed = true
		if still {
			k.add("loop=loop=-1:size=1:start=0", fmt.Sprintf("setpts=N/(%s)/TB", rate), "fps="+rate)
		} else {
			k.add(fmt.Sprintf("tpad=stop_mode=clone:stop_duration=%.3f", dur+1))
		}
		k.add(fmt.Sprintf("trim=duration=%.6f", dur), fmt.Sprintf("setpts=round(PTS-STARTPTS+%.6f/TB)", local))
	}
	if !still || live {
		clock()
	}

	alpha := !opaque
	if c.Key.On && l.m != nil {
		g.chromaKey(k, c.Key)
		alpha = true
	}
	for i, e := range es {
		if e.Type == "shadow" {
			continue
		}
		k.toRGB()
		if err := g.effect(k, e, i, u, w, h, local, dur); err != nil {
			return fail(err)
		}
	}
	if c.LUT != "" {
		if _, err := os.Stat(c.LUT); err != nil {
			return fail(fmt.Errorf("the LUT %s is missing", c.LUT))
		}
		k.toRGB()
		k.add("lut3d=file='" + filtEsc(c.LUT) + "':interp=trilinear")
	}
	grade := c.Color
	if live {
		grade.Blur = 0
	}
	if cf := colorFilters(grade, u); len(cf) > 0 {
		k.toRGB()
		k.add(cf...)
	}
	if live && (c.Color.Blur > 0 || animated(c, "blur")) {
		k.toRGB()
		id := "gblur@" + g.label()
		cmd, err := g.command(local, dur, id, func(t float64) string { return fmt.Sprintf("@ sigma %.3f", c.At("blur", t)*u) })
		if err != nil {
			return fail(err)
		}
		k.add(cmd, fmt.Sprintf("%s=sigma=%.3f:steps=2", id, c.At("blur", local)*u))
	}

	if m, err := maskFile(c, w, h); err != nil {
		return fail(err)
	} else if m != "" {
		mi := g.input("-i", "file:"+m)
		ml := g.label()
		g.filt = append(g.filt, fmt.Sprintf("[%d:v:0]trim=end_frame=1,format=gray[%s]", mi, ml))
		g.multiplyAlpha(k, ml, alpha)
		alpha = true
	}
	for _, e := range es {
		if e.Type == "shadow" {
			w, h = g.shadow(k, e, u, w, h)
			alpha = true
		}
	}
	if c.Rotation != 0 && !animated(c, "rotation") && !is("spin") {
		r := c.Rotation * math.Pi / 180
		k.toYUV(true)
		sin, cos := math.Abs(math.Sin(r)), math.Abs(math.Cos(r))
		rw, rh := float64(w)*cos+float64(h)*sin, float64(w)*sin+float64(h)*cos
		w, h = int(math.Ceil(rw/2-1e-6))*2, int(math.Ceil(rh/2-1e-6))*2
		k.add(fmt.Sprintf("rotate=%.6f:ow=%d:oh=%d:c=black@0", r, w, h))
		alpha = true
	}
	if c.Opacity < 1 && !animated(c, "opacity") {
		k.toRGB()
		k.add(fmt.Sprintf("colorchannelmixer=aa=%.4f", c.Opacity))
		alpha = true
	}
	alpha = alpha || c.FadeIn > 0 || c.FadeOut > 0 || animated(c, "opacity") || animated(c, "rotation") || c.Blend != "normal" ||
		is("crossfade", "zoom", "dip-black", "flash", "wipe-left", "wipe-right", "circle", "blur", "spin")
	k.toYUV(alpha)
	clock()

	if animated(c, "opacity") {
		k.toRGB()
		id := "colorchannelmixer@" + g.label()
		cmd, err := g.command(local, dur, id, func(t float64) string {
			return fmt.Sprintf("@ aa %.4f", math.Max(0, math.Min(1, c.At("opacity", t))))
		})
		if err != nil {
			return fail(err)
		}
		k.add(cmd, fmt.Sprintf("%s=aa=%.4f", id, math.Max(0, math.Min(1, c.At("opacity", local)))))
		k.toYUV(true)
	}
	if is("blur") {
		id := "gblur@" + g.label()
		sig := func(t float64) float64 { return 40 * u * math.Pow(1-math.Min(1, math.Max(0, t/td)), 2) }
		cmd, err := g.command(local, dur, id, func(t float64) string { return fmt.Sprintf("@ sigma %.3f", sig(t)) })
		if err != nil {
			return fail(err)
		}
		k.add(cmd, fmt.Sprintf("%s=sigma=%.3f:steps=2", id, sig(local)))
	}
	if animated(c, "rotation") || is("spin") {
		r := fmt.Sprintf("%.6f", c.Rotation)
		if animated(c, "rotation") {
			r = keyExpr(c, "rotation", "t")
		}
		if is("spin") {
			r += fmt.Sprintf("-120*pow(1-clip(t/%.6f,0,1),3)", td)
		}
		w = int(math.Ceil(math.Hypot(float64(w), float64(h))/2)) * 2
		h = w
		k.add(fmt.Sprintf("rotate=a='(%s)*PI/180':ow=%d:oh=%d:c=black@0", r, w, h))
	}
	if c.FadeIn > 0 {
		k.add(fmt.Sprintf("fade=t=in:st=0:d=%.6f:alpha=1", math.Min(c.FadeIn, c.Duration)))
	}
	if c.FadeOut > 0 {
		d := math.Min(c.FadeOut, c.Duration)
		k.add(fmt.Sprintf("fade=t=out:st=%.6f:d=%.6f:alpha=1", c.Duration-d, d))
	}
	if l.dip > 0 {
		col := videoBlack
		if l.flash {
			col = "white"
		}
		k.add(fmt.Sprintf("fade=t=out:st=%.6f:d=%.6f:c=%s", c.Duration, l.dip, col))
	}
	if is("crossfade", "zoom", "blur", "spin") {
		k.add(fmt.Sprintf("fade=t=in:st=0:d=%.6f:alpha=1", td))
	}
	if is("dip-black", "flash") {
		col := videoBlack
		if trans == "flash" {
			col = "white"
		}
		k.add(fmt.Sprintf("fade=t=in:st=%.6f:d=%.6f:c=%s", td/2, td/2, col))
		enable = fmt.Sprintf("gte(t,%.6f)", td/2+c.Start-a-1e-4)
	}

	// How large and where, as expressions of the clip's own time.
	mv := motion{scale: animated(c, "scale"), x: animated(c, "x"), y: animated(c, "y"), shake: shake}
	if is("zoom") {
		mv.zoomIn = td
	}
	if is("spin") {
		mv.spin = td
	}
	moving, gliding := mv.grows(c), mv.grows(c) || mv.x || mv.y
	fits, covers := mv.extent(c, g.fps, local, dur, base, W, H, fw, float64(w), float64(h))
	start := c.Start - a
	if gliding && fits && !is("spin") { // placed between pixels: whole ones make slow moves tremble
		k.toYUV(alpha)
		if !covers {
			alpha = true
			k.toYUV(true)
		}
		cw, ch := w, h
		if !covers || w < g.out.W || h < g.out.H {
			cw, ch = max(w+4, g.out.W), max(h+4, g.out.H)
			for (cw-w)%4 != 0 { // keeps colour and brightness lined up
				cw += 2
			}
			for (ch-h)%4 != 0 {
				ch += 2
			}
			k.add(fmt.Sprintf("pad=%d:%d:%d:%d:black@0", cw, ch, (cw-w)/2, (ch-h)/2))
		}
		near := around(c, local, local+dur)
		z := mv.zoom(near, base, "ld(0)")
		px, py := mv.place(near, "ld(0)", W, H, fw)
		edge := func(size int, at float64, p string) string {
			return fmt.Sprintf("st(0,(on-1)/(%s)+%.6f);%d+(%g-(%s))/(%s)", rate, local, size/2, at, p, z)
		}
		l, r, t, b := edge(cw, 0, px), edge(cw, float64(cw), px), edge(ch, 0, py), edge(ch, float64(ch), py)
		if n := int(math.Round(dur * g.fps)); len(l)+len(t) > 40*n { // very many keys: say where it is on each frame instead
			at := func(size int, to float64, p func(float64) float64) string {
				return perFrame(0, n, func(i int) float64 {
					v := local + float64(i)/g.fps
					return float64(size/2) + (to-p(v))/mv.sizeAt(c, v, base)
				})
			}
			X := func(v float64) float64 { x, _ := mv.at(c, v, W, H, fw); return x }
			Y := func(v float64) float64 { _, y := mv.at(c, v, W, H, fw); return y }
			l, r, t, b = at(cw, 0, X), at(cw, float64(cw), X), at(ch, 0, Y), at(ch, float64(ch), Y)
		}
		k.add(fmt.Sprintf("perspective=x0='%s':y0='%s':x1='%s':y1='%s':x2='%s':y2='%s':x3='%s':y3='%s':interpolation=cubic:eval=frame", l, t, r, t, l, b, r, b))
		x, y = "0", "0"
	} else {
		if moving {
			zoom := mv.zoom(around(c, local, local+dur), base, "t")
			k.add(fmt.Sprintf("scale=w='max(2,trunc(iw*%s/2)*2)':h='max(2,trunc(ih*%s/2)*2)':eval=frame", zoom, zoom))
		}
		px, py := mv.place(around(c, local, local+dur), fmt.Sprintf("(t-%.6f)", start), W, H, fw)
		x, y = fmt.Sprintf("%s-overlay_w/2", px), fmt.Sprintf("%s-overlay_h/2", py)
	}
	k.add(fmt.Sprintf("setpts=round(PTS+(%.6f)/TB)", start))
	T := fmt.Sprintf("(t-%.6f)", start)
	if l.push != "" {
		e := fmt.Sprintf("(1-pow(1-clip((%s-%.6f)/%.6f,0,1),3))", T, c.Duration, l.pushFor)
		if l.push == "push-left" {
			x += fmt.Sprintf("-%d*%s", g.out.W, e)
		} else {
			y += fmt.Sprintf("-%d*%s", g.out.H, e)
		}
	}

	centred := c.X == 0 && c.Y == 0 && !animated(c, "x") && !animated(c, "y") && shake == 0
	contained := w <= g.out.W && h <= g.out.H && centred
	if bottom && !alpha && !moving && !inTrans && l.dip == 0 && l.push == "" && contained && ls <= a+1e-4 && le >= b-1e-4 {
		if w != g.out.W || h != g.out.H {
			k.add(fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", g.out.W, g.out.H))
		}
		return k.flush(), "", "", "", true, nil
	}
	label = k.flush()

	if inTrans {
		p := fmt.Sprintf("clip(%s/%.6f,0,1)", T, td)
		ease := fmt.Sprintf("pow(1-%s,3)", p)
		switch trans {
		case "slide-left", "push-left":
			x += fmt.Sprintf("+%d*%s", g.out.W, ease)
		case "slide-right":
			x += fmt.Sprintf("-%d*%s", g.out.W, ease)
		case "slide-up", "push-up":
			y += fmt.Sprintf("+%d*%s", g.out.H, ease)
		case "slide-down":
			y += fmt.Sprintf("-%d*%s", g.out.H, ease)
		case "wipe-left", "wipe-right":
			// Compose onto a full transparent frame, then uncover it with a moving window.
			fl := g.fullFrame(label, x, y, le-a)
			lb := g.label()
			if trans == "wipe-right" { // uncovers left to right
				g.filt = append(g.filt, fmt.Sprintf("[%s]pad=%d:%d:%d:0:black@0,crop=%d:%d:x='%d*%s':y=0[%s]", fl, g.out.W*2, g.out.H, g.out.W, g.out.W, g.out.H, g.out.W, p, lb))
				x = fmt.Sprintf("%d*(%s-1)", g.out.W, p)
			} else {
				g.filt = append(g.filt, fmt.Sprintf("[%s]pad=%d:%d:0:0:black@0,crop=%d:%d:x='%d*(1-%s)':y=0[%s]", fl, g.out.W*2, g.out.H, g.out.W, g.out.H, g.out.W, p, lb))
				x = fmt.Sprintf("%d*(1-%s)", g.out.W, p)
			}
			label, y = lb, "0"
		case "circle":
			fl := g.fullFrame(label, x, y, le-a)
			disc, err := discFile()
			if err != nil {
				return fail(err)
			}
			di := g.input("-loop", "1", "-framerate", rate, "-t", fmt.Sprintf("%.6f", le-a+0.2), "-i", "file:"+disc)
			cv, dl, ml := g.label(), g.label(), g.label()
			dia := math.Hypot(W, H) * 1.01
			g.filt = append(g.filt, fmt.Sprintf("color=c=black:s=%dx%d:r=%s:d=%.6f,format=gbrp[%s]", g.out.W, g.out.H, rate, le-a+0.2, cv),
				fmt.Sprintf("[%d:v:0]format=gbrp,scale=w='max(2,trunc(%.2f*%s/2)*2)':h='max(2,trunc(%.2f*%s/2)*2)':eval=frame[%s]", di, dia, p, dia, p, dl),
				fmt.Sprintf("[%s][%s]overlay=x='(W-w)/2':y='(H-h)/2':format=gbrp,extractplanes=g[%s]", cv, dl, ml))
			m := &chain{g: g, src: fl}
			g.multiplyAlpha(m, ml, true)
			m.toYUV(true)
			label, x, y = m.flush(), "0", "0"
		}
	}
	return label, x, y, enable, false, nil
}

// sized reports settings measured in pixels of the drawn clip, whose look
// depends on the size it is drawn at before it is zoomed.
func sized(c *project.Clip) bool {
	if c.Color.Blur > 0 || animated(c, "blur") || c.Key.On && c.Kind != "media" {
		return true
	}
	for _, e := range c.Effects {
		if !e.Off && !slices.Contains([]string{"vignette", "posterize", "invert", "duotone", "mirror", "shake"}, e.Type) {
			return true
		}
	}
	return false
}

// motion is everything that changes a clip's size or place while it plays.
type motion struct {
	scale, x, y  bool
	shake        float64
	zoomIn, spin float64 // length of an entrance that changes the size
}

func (m motion) grows(c *project.Clip) bool {
	return m.scale || m.shake > 0 || m.zoomIn > 0 || m.spin > 0 || c.Motion != "none" && c.Motion != ""
}

// zoom is the size at clip time t, compared with the size it was drawn at.
func (m motion) zoom(c *project.Clip, base float64, t string) string {
	z := "1"
	if m.scale {
		z = fmt.Sprintf("(%s/%.6f)", keyExpr(c, "scale", t), base)
	}
	prog := fmt.Sprintf("clip(%s/%.6f,0,1)", t, c.Duration)
	switch c.Motion {
	case "zoom-in":
		z += "*(1+0.15*" + prog + ")"
	case "zoom-out":
		z += "*(1.15-0.15*" + prog + ")"
	case "pan-left", "pan-right":
		z += "*1.15"
	}
	if m.shake > 0 {
		z += fmt.Sprintf("*%.5f", 1+0.06*m.shake)
	}
	if m.zoomIn > 0 {
		z += fmt.Sprintf("*(1.3-0.3*clip(%s/%.6f,0,1))", t, m.zoomIn)
	}
	if m.spin > 0 {
		z += fmt.Sprintf("*(1-0.5*pow(1-clip(%s/%.6f,0,1),3))", t, m.spin)
	}
	return z
}

// place is the middle of the clip at clip time t, in pixels of the frame.
func (m motion) place(c *project.Clip, t string, W, H, fw float64) (string, string) {
	px, py := fmt.Sprintf("%.3f", W/2+c.X*W), fmt.Sprintf("%.3f", H/2+c.Y*H)
	if m.x {
		px = fmt.Sprintf("(%.3f+%.3f*%s)", W/2, W, keyExpr(c, "x", t))
	}
	if m.y {
		py = fmt.Sprintf("(%.3f+%.3f*%s)", H/2, H, keyExpr(c, "y", t))
	}
	if c.Motion == "pan-left" || c.Motion == "pan-right" {
		sg := 1.0
		if c.Motion == "pan-right" {
			sg = -1
		}
		px = fmt.Sprintf("(%s+%.3f*(1-2*clip(%s/%.6f,0,1)))", px, sg*fw*0.075, t, c.Duration)
	}
	if m.shake > 0 {
		px += fmt.Sprintf("+%.4f*(sin(%s*17.3)+sin(%s*29.1+1.7))", 0.012*m.shake*W, t, t)
		py += fmt.Sprintf("+%.4f*(sin(%s*19.7+0.6)+sin(%s*31.3+2.9))", 0.012*m.shake*W, t, t)
	}
	return px, py
}

// sizeAt and at are zoom and place worked out here instead of in ffmpeg.
func (m motion) sizeAt(c *project.Clip, t, base float64) float64 {
	z, p := 1.0, math.Max(0, math.Min(1, t/c.Duration))
	if m.scale {
		z = c.At("scale", t) / base
	}
	switch c.Motion {
	case "zoom-in":
		z *= 1 + 0.15*p
	case "zoom-out":
		z *= 1.15 - 0.15*p
	case "pan-left", "pan-right":
		z *= 1.15
	}
	if m.zoomIn > 0 {
		z *= 1.3 - 0.3*math.Max(0, math.Min(1, t/m.zoomIn))
	}
	return z * (1 + 0.06*m.shake)
}

func (m motion) at(c *project.Clip, t, W, H, fw float64) (x, y float64) {
	x, y = c.X, c.Y
	if m.x {
		x = c.At("x", t)
	}
	if m.y {
		y = c.At("y", t)
	}
	x, y = W/2+x*W, H/2+y*H
	p := math.Max(0, math.Min(1, t/c.Duration))
	switch c.Motion {
	case "pan-left":
		x += fw * 0.075 * (1 - 2*p)
	case "pan-right":
		x -= fw * 0.075 * (1 - 2*p)
	}
	k := 0.012 * m.shake * W
	return x + k*(math.Sin(t*17.3)+math.Sin(t*29.1+1.7)), y + k*(math.Sin(t*19.7+0.6)+math.Sin(t*31.3+2.9))
}

// perFrame writes n values as an expression that picks one by frame number.
func perFrame(lo, hi int, v func(int) float64) string {
	if hi-lo <= 1 {
		return strconv.FormatFloat(math.Round(v(lo)*1000)/1000, 'f', -1, 64)
	}
	m := (lo + hi) / 2
	return fmt.Sprintf("if(lt(on,%d),%s,%s)", m+1, perFrame(lo, m, v), perFrame(m, hi, v))
}

// around is the clip with only the keyframes that matter between two times.
func around(c *project.Clip, from, to float64) *project.Clip {
	k := *c
	k.Keys = map[string][]project.Key{}
	for p, ks := range c.Keys {
		a, b := 0, len(ks)
		for a+1 < len(ks) && ks[a+1].T <= from {
			a++
		}
		for b-1 > a && ks[b-2].T >= to {
			b--
		}
		k.Keys[p] = ks[a:b]
	}
	return &k
}

// extent looks at every frame: fits means it never shrinks so far that it needs
// proper resizing, and covers that no edge of it is ever seen.
func (m motion) extent(c *project.Clip, fps, from, dur, base, W, H, fw, w, h float64) (fits, covers bool) {
	fits, covers = true, true
	for t := from; t <= from+dur+1e-6; t += 1 / fps {
		z := m.sizeAt(c, t, base)
		x, y := m.at(c, t, W, H, fw)
		const slack = -0.01
		fits = fits && z >= 0.5
		covers = covers && x+slack <= w*z/2 && x-slack >= W-w*z/2 && y+slack <= h*z/2 && y-slack >= H-h*z/2
	}
	return
}

// Footage is opened a moment early so rounding never skips the wanted frame, and
// keeps its own clock, so a cut never shifts the frames after it.
const early = 0.002

func seekTo(t float64) string { return fmt.Sprintf("%.6f", math.Max(0, t-early)) }

// shutter is how many moments make up one frame of a clip with a speed curve.
const shutter = 4

// ramp moves footage that starts at the clip's time local to when it should be
// seen. It is the curve turned round, in short straight steps.
func ramp(c *project.Clip, local, dur float64) string {
	from := c.Source(local)
	n := min(90, max(4, int(dur*20)))
	at := func(i int) (src, t float64) {
		t = (dur + 0.1) * float64(i) / float64(n)
		return c.Source(local+t) - from, t
	}
	var b strings.Builder
	fmt.Fprintf(&b, "setpts='st(0,PTS*TB-%g);(", early)
	for i := range n {
		a, t := at(i)
		z, u := at(i + 1)
		line := fmt.Sprintf("%.5f+(ld(0)-%.5f)*%.6f", t, a, (u-t)/math.Max(1e-6, z-a))
		if i < n-1 {
			fmt.Fprintf(&b, "if(lt(ld(0),%.5f),%s,", z, line)
		} else {
			b.WriteString(line + strings.Repeat(")", n-1))
		}
	}
	b.WriteString(")/TB'")
	return b.String()
}

func retime(speed float64) string {
	return fmt.Sprintf("setpts=(PTS-%g/TB)/%g", early, speed)
}

// fullFrame places a layer on a transparent frame the size of the picture.
func (g *graph) fullFrame(label, x, y string, dur float64) string {
	cv, fl := g.label(), g.label()
	g.filt = append(g.filt, fmt.Sprintf("color=c=black@0:s=%dx%d:r=%s:d=%.6f,format=yuva420p[%s]", g.out.W, g.out.H, fpsArg(g.fps), dur+0.2, cv),
		fmt.Sprintf("[%s][%s]overlay=x='%s':y='%s':format=yuv420:eof_action=pass,format=yuva420p[%s]", cv, label, x, y, fl))
	return fl
}

// adjust changes everything drawn so far while an adjustment clip is on screen.
func (g *graph) adjust(base string, l layer, a, b float64) (string, error) {
	c := l.c
	u := math.Min(float64(g.out.W), float64(g.out.H)) / 1080
	k := &chain{g: g, src: base}
	keep, work := k.split()
	k.src = work
	k.toRGB()
	k.add(fmt.Sprintf("setpts=round(PTS+(%.6f)/TB)", a-c.Start))
	local, dur := math.Max(0, a-c.Start), b-a
	grade := c.Color
	if animated(c, "blur") {
		grade.Blur = 0
	}
	k.add(colorFilters(grade, u)...)
	if animated(c, "blur") {
		id := "gblur@" + g.label()
		cmd, err := g.command(local, dur, id, func(t float64) string { return fmt.Sprintf("@ sigma %.3f", c.At("blur", t)*u) })
		if err != nil {
			return "", err
		}
		k.add(cmd, fmt.Sprintf("%s=sigma=%.3f:steps=2", id, c.At("blur", local)*u))
	}
	if m, err := maskFile(c, g.out.W, g.out.H); err != nil {
		return "", err
	} else if m != "" {
		ml := g.label()
		g.filt = append(g.filt, fmt.Sprintf("[%d:v:0]trim=end_frame=1,format=gray[%s]", g.input("-i", "file:"+m), ml))
		g.multiplyAlpha(k, ml, false)
	}
	id := "colorchannelmixer@" + g.label()
	cmd, err := g.command(local, dur, id, func(t float64) string {
		v := c.At("opacity", t)
		if c.FadeIn > 0 {
			v *= math.Min(1, math.Max(0, t/c.FadeIn))
		}
		if c.FadeOut > 0 {
			v *= math.Min(1, math.Max(0, (c.Duration-t)/c.FadeOut))
		}
		if td := c.Transition.Duration; c.Transition.Type != "none" && td > 0 {
			v *= math.Min(1, math.Max(0, t/td))
		}
		return fmt.Sprintf("@ aa %.4f", math.Max(0, math.Min(1, v)))
	})
	if err != nil {
		return "", err
	}
	k.add("format=gbrap", cmd, id+"=aa=0")
	k.toYUV(true)
	k.add(fmt.Sprintf("setpts=round(PTS-(%.6f)/TB)", a-c.Start))
	top := k.flush()
	o := g.label()
	g.filt = append(g.filt, fmt.Sprintf("[%s][%s]overlay=0:0:format=yuv420:eof_action=pass:enable='between(t,%.6f,%.6f)'[%s]", keep, top, l.from-a-1e-4, c.End()-a-1e-4, o))
	return o, nil
}

// mixIn lays a clip over the picture with a blend mode.
func (g *graph) mixIn(base, label, x, y, mode string, dur float64) string {
	fl := g.fullFrame(label, x, y, dur)
	n := func() string { return g.label() }
	b1, b2, l1, l2, al, br, lr, mx, sx, o := n(), n(), n(), n(), n(), n(), n(), n(), n(), n()
	in := "scale=in_color_matrix=bt709:in_range=tv,format=gbrp"
	m := map[string]string{"multiply": "multiply", "screen": "screen", "overlay": "overlay", "add": "addition", "darken": "darken", "lighten": "lighten", "difference": "difference"}[mode]
	g.filt = append(g.filt,
		fmt.Sprintf("[%s]split[%s][%s]", base, b1, b2), fmt.Sprintf("[%s]split[%s][%s]", fl, l1, l2), fmt.Sprintf("[%s]alphaextract[%s]", l2, al),
		fmt.Sprintf("[%s]%s[%s]", b2, in, br), fmt.Sprintf("[%s]format=yuv420p,%s[%s]", l1, in, lr),
		fmt.Sprintf("[%s][%s]blend=all_mode=%s,scale=out_color_matrix=bt709:out_range=tv,format=yuv420p[%s]", br, lr, m, mx),
		fmt.Sprintf("[%s][%s]alphamerge[%s]", mx, al, sx), fmt.Sprintf("[%s][%s]overlay=0:0:format=yuv420:eof_action=pass[%s]", b1, sx, o))
	return o
}

// video builds the picture for [a,b) and returns ffmpeg arguments up to the
// filter graph; the final pad is [vout].
func video(p *project.Project, out size, a, b float64) ([]string, error) {
	g := &graph{p: p, fps: p.FPS, out: out}
	ls := layers(p, a, b)
	for _, l := range ls {
		if l.m != nil {
			if _, err := os.Stat(l.m.Path); err != nil {
				return nil, fmt.Errorf("%s is missing: %s", l.m.Name, l.m.Path)
			}
		}
	}
	base := ""
	blank := func() {
		base = g.label()
		g.filt = append(g.filt, fmt.Sprintf("color=c=black:s=%dx%d:r=%s:d=%.6f,format=yuv420p[%s]", out.W, out.H, fpsArg(p.FPS), b-a+1, base))
	}
	for i, l := range ls {
		if l.c.Kind == "adjust" {
			if base != "" {
				var err error
				if base, err = g.adjust(base, l, a, b); err != nil {
					return nil, err
				}
			}
			continue
		}
		lab, x, y, en, full, err := g.layer(l, a, b, i == 0)
		if err != nil {
			return nil, err
		}
		if full {
			base = lab
			continue
		}
		if base == "" {
			blank()
		}
		if l.c.Blend != "normal" {
			base = g.mixIn(base, lab, x, y, l.c.Blend, b-a)
			continue
		}
		o := g.label()
		e := ""
		if en != "" {
			e = ":enable='" + en + "'"
		}
		g.filt = append(g.filt, fmt.Sprintf("[%s][%s]overlay=x='%s':y='%s':format=yuv420:eof_action=pass%s[%s]", base, lab, x, y, e, o))
		base = o
	}
	if base == "" {
		blank()
	}
	g.filt = append(g.filt, fmt.Sprintf("[%s]setsar=1,setparams=range=tv:color_primaries=bt709:color_trc=bt709:colorspace=bt709[vout]", base))
	return append(g.args, "-filter_complex", strings.Join(g.filt, ";")), nil
}

// titleScript writes the title as a libass script, one event per line, each
// centred on the same line box CSS uses, so the preview and the render line up.
func titleScript(t *project.Text, w, h int, u float64) (string, error) {
	_, asc, desc, err := fonts.Resolve(t.Font, t.Bold)
	if err != nil {
		return "", err
	}
	fam := fonts.Family(t.Font, t.Bold)
	fs := t.Size * u
	col := func(hex string, opacity float64) string { // &HAABBGGRR, alpha 0 = solid
		return fmt.Sprintf("&H%02X%s%s%s", int(math.Round((1-opacity)*255)), hex[5:7], hex[3:5], hex[1:3])
	}
	shadow := 0.0
	if t.Shadow {
		shadow = fs * 0.035
	}
	an, x := 5, float64(w)/2
	switch t.Align {
	case "left":
		an, x = 4, 0.05*float64(w)
	case "right":
		an, x = 6, 0.95*float64(w)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `[Script Info]
ScriptType: v4.00+
PlayResX: %d
PlayResY: %d
WrapStyle: 2
ScaledBorderAndShadow: yes
YCbCr Matrix: None

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: T,%s,%.4f,%s,&H00FFFFFF,%s,%s,0,0,0,0,100,100,0,0,1,%.3f,%.3f,%d,0,0,0,1
Style: B,%s,%.4f,&HFF000000,&HFF000000,%s,&HFF000000,0,0,0,0,100,100,0,0,3,%.3f,0,%d,0,0,0,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`, w, h, fam, fs*(asc+desc), col(t.Color, 1), col(t.OutlineCol, 1), col("#000000", 0.55), t.Outline*u, shadow, an,
		fam, fs*(asc+desc), col(t.BoxColor, t.BoxOpacity), fs*0.18, an)
	lines := strings.Split(strings.ReplaceAll(t.Content, "\r", ""), "\n")
	lh := fs * t.LineHeight
	top := float64(h)/2 - lh*float64(len(lines))/2
	esc := strings.NewReplacer(`\`, "\\\u2060", "{", `\{`, "}", `\}`)
	for pass, style := range []string{"B", "T"} { // boxes under every line of text
		if style == "B" && !t.Box {
			continue
		}
		for i, ln := range lines {
			if strings.TrimSpace(ln) != "" {
				clip := ""
				if style == "B" && len(lines) > 1 { // neighbouring boxes meet instead of overlapping
					a, z := 0.0, float64(h)
					if i > 0 {
						a = top + lh*float64(i)
					}
					if i < len(lines)-1 {
						z = top + lh*float64(i+1)
					}
					clip = fmt.Sprintf("\\clip(0,%d,%d,%d)", int(math.Round(a)), w, int(math.Round(z)))
				}
				fmt.Fprintf(&b, "Dialogue: %d,0:00:00.00,9:00:00.00,%s,,0,0,0,,{\\pos(%.3f,%.3f)%s}%s\n", pass, style, x, top+lh*(float64(i)+0.5), clip, esc.Replace(ln))
			}
		}
	}
	return textFile(b.String(), ".ass")
}

func filtEsc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `'\''`, `:`, `\:`).Replace(s)
}

// title draws a title with exact transparency. Drawing straight onto a clear
// frame gets translucent boxes and shadows wrong, so it is drawn over black and
// over white, and the difference between the two gives the true alpha.
func (g *graph) title(t *project.Text, w, h int, u float64) (string, error) {
	file, err := titleScript(t, w, h, u)
	if err != nil {
		return "", err
	}
	ass := fmt.Sprintf("trim=end_frame=1,format=gbrp,ass=filename='%s':fontsdir='%s'", filtEsc(file), filtEsc(fonts.Dir()))
	k, k1, k2, w1, d1, d2, al, rgb, out := g.label(), g.label(), g.label(), g.label(), g.label(), g.label(), g.label(), g.label(), g.label()
	src := func(c string) string { return fmt.Sprintf("color=c=%s:s=%dx%d:r=%s:d=1,", c, w, h, fpsArg(g.fps)) }
	g.filt = append(g.filt,
		src("black")+ass+"["+k+"]", "["+k+"]split["+k1+"]["+k2+"]", src("white")+ass+"["+w1+"]",
		"["+w1+"]["+k1+"]blend=all_mode=difference,negate,split["+d1+"]["+d2+"]", "["+d1+"]extractplanes=g["+al+"]",
		// colour divided by alpha, by hand: ffmpeg 8 changed what unpremultiply does
		"["+k2+"]["+d2+"]blend=all_expr='if(B,min(255,A*255/B),0)'["+rgb+"]",
		"["+rgb+"]["+al+"]alphamerge,format=gbrap["+out+"]")
	return out, nil
}

func textFile(s, ext string) (string, error) {
	h := sha1.Sum([]byte(s))
	dir := filepath.Join(media.CacheDir(), "text")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, hex.EncodeToString(h[:])+ext)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	tmp, err := os.CreateTemp(dir, "t")
	if err != nil {
		return "", err
	}
	_, err = tmp.WriteString(s)
	tmp.Close()
	if err != nil {
		return "", err
	}
	return p, os.Rename(tmp.Name(), p)
}

// audio builds the whole soundtrack for [a,b). Returns nil when it is silent.
func audio(p *project.Project, a, b float64) ([]string, error) {
	g := &graph{fps: p.FPS}
	var labs []string
	for _, t := range p.Tracks {
		if t.Muted || (t.Kind == "video" && t.Hidden) {
			continue
		}
		for _, l := range span(t, p) {
			c := l.c
			if l.m == nil || !l.m.HasAudio || c.Muted || c.Freeze || (c.Volume == 0 && !animated(c, "volume")) {
				continue
			}
			ls, le := math.Max(l.from, a), math.Min(l.to, b)
			if le <= ls {
				continue
			}
			if _, err := os.Stat(l.m.Path); err != nil {
				return nil, fmt.Errorf("%s is missing: %s", l.m.Name, l.m.Path)
			}
			local := ls - c.Start
			src := c.Source(local)
			if c.Reverse {
				src = math.Max(0, c.In+(c.Duration-local-(le-ls))*c.Speed)
			}
			if src >= l.m.Duration {
				continue
			}
			i := g.input("-ss", fmt.Sprintf("%.6f", src), "-t", fmt.Sprintf("%.6f", c.Source(local+le-ls)-c.Source(local)+0.05), "-vn", "-i", "file:"+l.m.Path)
			f := []string{"aresample=48000:async=1:first_pts=0", "aformat=sample_fmts=fltp:channel_layouts=stereo"}
			if c.Reverse {
				f = append(f, fmt.Sprintf("atrim=duration=%.6f", (le-ls)*c.Speed), "areverse", "asetpts=N/SR/TB")
			}
			s := c.Speed
			if len(c.Ramp) > 1 { // three stages, since one cannot go below half speed
				third := func(t float64) float64 { return math.Cbrt(math.Min(100, math.Max(0.126, c.RateAt(local+t)))) }
				var cmd []string
				for t := 0.04; t < le-ls; t += 0.04 { // told at the footage's own times, which is what the first stage sees
					v := third(t + 0.02)
					cmd = append(cmd, fmt.Sprintf("%.4f atempo@a%d tempo %.4f, atempo@b%d tempo %.4f, atempo@c%d tempo %.4f", c.Source(local+t)-c.Source(local), i, v, i, v, i, v))
				}
				if len(cmd) > 0 {
					f = append(f, "asetnsamples=n=256", "asendcmd=c='"+strings.Join(cmd, ";")+"'")
				}
				for _, n := range []string{"a", "b", "c"} {
					f = append(f, fmt.Sprintf("atempo@%s%d=%.4f", n, i, third(0)))
				}
				s = 1
			}
			for s > 2 {
				f = append(f, "atempo=2")
				s /= 2
			}
			for s < 0.5 {
				f = append(f, "atempo=0.5")
				s *= 2
			}
			if s != 1 {
				f = append(f, fmt.Sprintf("atempo=%.6f", s))
			}
			if c.Denoise {
				f = append(f, "highpass=f=80", "afftdn=nr=18:nf=-32")
			}
			if c.Voice {
				f = append(f, "highpass=f=80", "afftdn=nr=10:nf=-35", "equalizer=f=250:t=q:w=1:g=-2", "equalizer=f=3500:t=q:w=1.2:g=3", "deesser=i=0.3", "acompressor=threshold=-22dB:ratio=3:attack=8:release=160:makeup=2")
			}
			if c.Bass != 0 {
				f = append(f, fmt.Sprintf("bass=g=%.2f:f=120", c.Bass))
			}
			if c.Treble != 0 {
				f = append(f, fmt.Sprintf("treble=g=%.2f:f=4000", c.Treble))
			}
			if c.Pan != 0 {
				f = append(f, fmt.Sprintf("pan=stereo|c0=%.4f*c0|c1=%.4f*c1", math.Min(1, 1-c.Pan), math.Min(1, 1+c.Pan)))
			}
			if c.Normalize {
				f = append(f, "loudnorm=I=-16:TP=-1.5:LRA=11", "aresample=48000")
			}
			f = append(f, fmt.Sprintf("atrim=duration=%.6f", le-ls), fmt.Sprintf("asetpts=PTS-STARTPTS+%.6f/TB", local))
			if animated(c, "volume") {
				f = append(f, "asetnsamples=n=480", "volume='"+keyExpr(c, "volume", "t")+"':eval=frame")
			} else if c.Volume != 1 {
				f = append(f, fmt.Sprintf("volume=%.4f", c.Volume))
			}
			fi := c.FadeIn
			if c.Transition.Type != "none" {
				fi = math.Max(fi, math.Min(c.Transition.Duration, c.Duration))
			}
			if fi == 0 {
				fi = 0.004 // no clicks on hard cuts
			}
			f = append(f, fmt.Sprintf("afade=t=in:st=0:d=%.6f", fi))
			if c.FadeOut > 0 {
				f = append(f, fmt.Sprintf("afade=t=out:st=%.6f:d=%.6f", math.Max(0, c.Duration-c.FadeOut), c.FadeOut))
			}
			if tail := l.to - c.End(); tail > 1e-4 {
				f = append(f, fmt.Sprintf("afade=t=out:st=%.6f:d=%.6f", c.Duration, tail))
			} else if c.FadeOut == 0 {
				f = append(f, fmt.Sprintf("afade=t=out:st=%.6f:d=0.004", math.Max(0, c.Duration-0.004)))
			}
			f = append(f, "asetpts=PTS-STARTPTS", fmt.Sprintf("adelay=%dS:all=1", int(math.Round((ls-a)*48000))))
			lb := g.label()
			g.filt = append(g.filt, fmt.Sprintf("[%d:a:0]%s[%s]", i, strings.Join(f, ","), lb))
			labs = append(labs, "["+lb+"]")
		}
	}
	if len(labs) == 0 {
		return nil, nil
	}
	mix := ""
	if len(labs) > 1 {
		mix = fmt.Sprintf("amix=inputs=%d:normalize=0:dropout_transition=0:duration=longest,", len(labs))
	}
	g.filt = append(g.filt, fmt.Sprintf("%s%sapad=whole_dur=%.6f,atrim=duration=%.6f,alimiter=limit=0.84:level=0[aout]", strings.Join(labs, ""), mix, b-a, b-a)) // open-ended apad can spin forever after amix
	return append(g.args, "-filter_complex", strings.Join(g.filt, ";")), nil
}

// segments cuts [a,b) at points where the picture changes hands, aiming for
// pieces between about 2 and 10 seconds long.
func segments(p *project.Project, a, b float64) [][2]float64 {
	pts := map[float64]bool{a: true, b: true}
	for _, t := range p.Tracks {
		if t.Kind != "video" || t.Hidden {
			continue
		}
		for _, l := range span(t, p) {
			for _, v := range []float64{l.from, l.to} {
				if v > a+1e-4 && v < b-1e-4 {
					pts[p.Snap(v)] = true
				}
			}
		}
	}
	var ks []float64
	for k := range pts {
		ks = append(ks, k)
	}
	sort.Float64s(ks)
	const lo, hi = 2.0, 10.0
	var out [][2]float64
	start := a
	for i := 1; i < len(ks); i++ {
		end := ks[i]
		if end-start < lo && i < len(ks)-1 {
			continue
		}
		lim := hi
		for _, l := range layers(p, start, end) {
			if l.c.Reverse {
				lim = 2.5
			}
		}
		n := math.Max(1, math.Ceil((end-start)/lim))
		prev := start
		for j := 1.0; j <= n; j++ {
			e := p.Snap(start + (end-start)*j/n)
			if j == n {
				e = end
			}
			if e > prev {
				out = append(out, [2]float64{prev, e})
			}
			prev = e
		}
		start = end
	}
	return out
}

func labelFont() (string, error) {
	p, _, _, err := fonts.Resolve("sans", true)
	return p, err
}
