package graphic

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"offcut/internal/fonts"
)

type attr struct{ k, v string }
type node struct {
	name string // "" = text
	text string
	at   []attr
	kids []*node
}

func (n *node) get(k string) string {
	for _, a := range n.at {
		if a.k == k {
			return a.v
		}
	}
	return ""
}
func (n *node) set(k, v string) {
	for i := range n.at {
		if n.at[i].k == k {
			n.at[i].v = v
			return
		}
	}
	n.at = append(n.at, attr{k, v})
}

// Doc is a checked drawing, ready to be sampled at any time.
type Doc struct {
	root     *node
	Animated bool
	Until    float64 // nothing moves after this, unless Loops
	Loops    bool
}

const elements = " svg g defs path rect circle ellipse line polyline polygon text tspan textPath linearGradient radialGradient stop clipPath mask pattern use symbol image filter marker title desc style animate animateTransform set " +
	"feBlend feColorMatrix feComponentTransfer feComposite feConvolveMatrix feDiffuseLighting feDisplacementMap feDistantLight feDropShadow feFlood feFuncA feFuncB feFuncG feFuncR feGaussianBlur feImage feMerge feMergeNode feMorphology feOffset fePointLight feSpecularLighting feSpotLight feTile feTurbulence "

var (
	urlRe = regexp.MustCompile(`(?i)url\(\s*['"]?\s*([^)'"]*)`)
	badCS = regexp.MustCompile(`(?i)@import|@keyframes|@font-face|animation|transition\s*:|javascript:|expression\(|\\`)
	famRe = regexp.MustCompile(`^['"]?([a-z]+)(-bold)?['"]?$`)
	famCS = regexp.MustCompile(`font-family\s*:\s*([^;}]+)`)
)

// Parse reads an SVG and refuses anything that could run code, reach outside
// the drawing, or that the renderer would not show the same way.
func Parse(src string) (*Doc, error) {
	if len(src) > 2<<20 {
		return nil, errors.New("the SVG is over 2 MB")
	}
	d := xml.NewDecoder(strings.NewReader(src))
	d.Entity = xml.HTMLEntity
	var stack []*node
	doc := &Doc{}
	count := 0
	for {
		t, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the SVG is not valid XML: %w", err)
		}
		switch t := t.(type) {
		case xml.StartElement:
			if count++; count > 20000 {
				return nil, errors.New("the SVG has too many elements")
			}
			if t.Name.Space != "" && t.Name.Space != "svg" {
				return nil, fmt.Errorf("<%s:%s> is not allowed; use plain SVG", t.Name.Space, t.Name.Local)
			}
			n := &node{name: t.Name.Local}
			if !strings.Contains(elements, " "+n.name+" ") {
				hint := ""
				switch n.name {
				case "animateMotion":
					hint = ". Use animateTransform with several translate values"
				case "foreignObject", "script":
					hint = ". Graphics cannot hold HTML or scripts"
				}
				return nil, fmt.Errorf("<%s> is not supported%s", n.name, hint)
			}
			for _, a := range t.Attr {
				k := a.Name.Local
				if a.Name.Space != "" {
					k = a.Name.Space + ":" + k
				}
				if a.Name.Space == "xmlns" || (a.Name.Space != "" && a.Name.Space != "xlink" && a.Name.Space != "xml") {
					continue
				}
				if err := checkAttr(n.name, k, a.Value); err != nil {
					return nil, err
				}
				if k == "font-family" {
					a.Value = family(a.Value)
				}
				if k == "style" {
					a.Value = familyCSS(a.Value)
				}
				n.at = append(n.at, attr{k, a.Value})
			}
			if n.name == "animate" || n.name == "animateTransform" || n.name == "set" {
				m, err := readAnim(n)
				if err != nil {
					return nil, fmt.Errorf("<%s>: %w", n.name, err)
				}
				doc.Animated = true
				if math.IsInf(m.stop(), 1) && m.dur > 0 {
					doc.Loops = true
				} else {
					doc.Until = math.Max(doc.Until, math.Max(m.begin, m.end()))
				}
			}
			if len(stack) == 0 {
				if doc.root != nil || n.name != "svg" {
					return nil, errors.New("the drawing must be a single <svg> element")
				}
				doc.root = n
			} else {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1].name != t.Name.Local {
				return nil, fmt.Errorf("the SVG is not valid XML: </%s> does not match", t.Name.Local)
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				s := string(t)
				if p.name == "style" {
					if badCS.MatchString(s) {
						return nil, errors.New("<style> can set looks only. Animate with <animate> and <animateTransform>, not CSS")
					}
					if err := checkURLs(s); err != nil {
						return nil, err
					}
					s = familyCSS(s)
				}
				p.kids = append(p.kids, &node{text: s})
			}
		}
	}
	if doc.root == nil || len(stack) > 0 {
		return nil, errors.New("the drawing must be a complete <svg> element")
	}
	if doc.root.get("viewBox") == "" {
		w, h := number(doc.root.get("width")), number(doc.root.get("height"))
		if w <= 0 || h <= 0 {
			return nil, errors.New(`the <svg> needs a viewBox, such as viewBox="0 0 {{w}} {{h}}"`)
		}
		doc.root.set("viewBox", fmt.Sprintf("0 0 %g %g", w, h))
	}
	doc.root.set("xmlns", "http://www.w3.org/2000/svg")
	doc.root.set("xmlns:xlink", "http://www.w3.org/1999/xlink")
	return doc, nil
}

func number(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 64)
	return v
}

func checkURLs(v string) error {
	for _, m := range urlRe.FindAllStringSubmatch(v, -1) {
		if !strings.HasPrefix(strings.TrimSpace(m[1]), "#") {
			return errors.New("url() can only point inside the drawing, such as url(#glow)")
		}
	}
	return nil
}

func checkAttr(el, k, v string) error {
	if strings.HasPrefix(strings.ToLower(k), "on") {
		return fmt.Errorf("%s is not allowed; graphics cannot run scripts", k)
	}
	if k == "href" || k == "xlink:href" {
		s := strings.ToLower(strings.TrimSpace(v))
		img := (el == "image" || el == "feImage") && (strings.HasPrefix(s, "data:image/png") || strings.HasPrefix(s, "data:image/jpeg") || strings.HasPrefix(s, "data:image/webp"))
		if !strings.HasPrefix(s, "#") && !img {
			return errors.New("links can only point inside the drawing (#id), and images must be embedded as data:image/png or jpeg")
		}
		return nil
	}
	if k == "style" && badCS.MatchString(v) {
		return errors.New("style can set looks only. Animate with <animate> and <animateTransform>, not CSS")
	}
	if k == "attributeName" && (strings.Contains(v, "href") || strings.HasPrefix(strings.ToLower(v), "on")) {
		return fmt.Errorf("%s cannot be animated", v)
	}
	return checkURLs(v)
}

func family(v string) string {
	f, _, _ := strings.Cut(v, ",")
	m := famRe.FindStringSubmatch(strings.TrimSpace(f))
	if m == nil || !fonts.Exists(m[1]) {
		return v
	}
	return "Offcut " + title(strings.ReplaceAll(fonts.FileFor(m[1]+m[2]), "-", " "))
}

func title(s string) string {
	w := strings.Fields(s)
	for i := range w {
		w[i] = strings.ToUpper(w[i][:1]) + w[i][1:]
	}
	return strings.Join(w, " ")
}

func familyCSS(s string) string {
	return famCS.ReplaceAllStringFunc(s, func(m string) string {
		v := strings.TrimSpace(famCS.FindStringSubmatch(m)[1])
		return "font-family:'" + strings.Trim(family(v), "'\"") + "'"
	})
}

// anim is the part of SVG animation that is supported.
type anim struct {
	attr, kind string // kind is the animateTransform type
	set, sum   bool
	begin, dur float64
	repeat     float64 // times; Inf = forever
	freeze     bool
	vals       []string
	times      []float64
	splines    [][4]float64
	discrete   bool
}

func (a *anim) stop() float64 { return a.begin + a.dur*a.repeat }
func (a *anim) end() float64 {
	if a.set && a.dur == 0 {
		return a.begin
	}
	return a.stop()
}

func seconds(s string) (float64, error) {
	s = strings.TrimSpace(s)
	k := 1.0
	switch {
	case strings.HasSuffix(s, "ms"):
		s, k = s[:len(s)-2], 0.001
	case strings.HasSuffix(s, "s"):
		s = s[:len(s)-1]
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time in seconds", s)
	}
	return v * k, nil
}

func split(s string) []string {
	var o []string
	for _, x := range strings.Split(s, ";") {
		if x = strings.TrimSpace(x); x != "" {
			o = append(o, x)
		}
	}
	return o
}

func readAnim(n *node) (*anim, error) {
	a := &anim{attr: n.get("attributeName"), set: n.name == "set", repeat: 1, freeze: n.get("fill") == "freeze", sum: n.get("additive") == "sum"}
	if n.name == "animateTransform" {
		a.attr, a.kind = "transform", n.get("type")
		if a.kind == "" {
			a.kind = "translate"
		}
		if !strings.Contains(" translate scale rotate skewX skewY ", " "+a.kind+" ") {
			return nil, fmt.Errorf("type %q is not supported", a.kind)
		}
	}
	if a.attr == "" {
		return nil, errors.New("attributeName is missing")
	}
	if n.get("href") != "" || n.get("xlink:href") != "" {
		return nil, errors.New("put the animation inside the element it animates, without href")
	}
	if n.get("by") != "" || n.get("accumulate") == "sum" || n.get("calcMode") == "paced" || n.get("repeatDur") != "" {
		return nil, errors.New("by, accumulate, paced and repeatDur are not supported; use values")
	}
	var err error
	if b := n.get("begin"); b != "" {
		if a.begin, err = seconds(b); err != nil {
			return nil, fmt.Errorf("begin must be a time such as 0.5s, not an event: %w", err)
		}
	}
	if s := n.get("dur"); s != "" && s != "indefinite" {
		if a.dur, err = seconds(s); err != nil {
			return nil, err
		}
	}
	if a.dur <= 0 && !a.set {
		return nil, errors.New("dur is missing or zero")
	}
	switch r := n.get("repeatCount"); r {
	case "":
	case "indefinite":
		a.repeat = math.Inf(1)
	default:
		if a.repeat, err = strconv.ParseFloat(r, 64); err != nil || a.repeat <= 0 {
			return nil, fmt.Errorf("repeatCount %q is not a number", r)
		}
	}
	if a.set {
		a.vals = []string{n.get("to")}
		if a.dur == 0 {
			a.freeze = true
		}
		return a, nil
	}
	if a.vals = split(n.get("values")); len(a.vals) == 0 {
		f, t := n.get("from"), n.get("to")
		if t == "" {
			return nil, errors.New("give values, or from and to")
		}
		if f == "" {
			return nil, errors.New("from is missing; give both ends")
		}
		a.vals = []string{f, t}
	}
	a.discrete = n.get("calcMode") == "discrete"
	if k := split(n.get("keyTimes")); len(k) > 0 {
		if len(k) != len(a.vals) {
			return nil, fmt.Errorf("keyTimes has %d entries for %d values", len(k), len(a.vals))
		}
		for i, x := range k {
			v, err := strconv.ParseFloat(x, 64)
			if err != nil || v < 0 || v > 1 || (i > 0 && v < a.times[i-1]) || (i == 0 && v != 0) {
				return nil, errors.New("keyTimes must rise from 0 to 1")
			}
			a.times = append(a.times, v)
		}
		if !a.discrete && a.times[len(a.times)-1] != 1 {
			return nil, errors.New("keyTimes must rise from 0 to 1")
		}
	}
	if n.get("calcMode") == "spline" {
		for _, x := range split(n.get("keySplines")) {
			f := nums(x)
			if len(f) != 4 {
				return nil, fmt.Errorf("keySplines %q needs four numbers", x)
			}
			for i, v := range f {
				if v < 0 || v > 1 {
					return nil, fmt.Errorf("keySplines numbers must be between 0 and 1, but one is %g. For an overshoot add an extra value past the target", f[i])
				}
			}
			a.splines = append(a.splines, [4]float64{f[0], f[1], f[2], f[3]})
		}
		if len(a.splines) != len(a.vals)-1 {
			return nil, fmt.Errorf("keySplines needs %d groups for %d values", len(a.vals)-1, len(a.vals))
		}
	}
	return a, nil
}

var numRe = regexp.MustCompile(`[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)

func nums(s string) []float64 {
	var o []float64
	for _, x := range numRe.FindAllString(s, -1) {
		v, _ := strconv.ParseFloat(x, 64)
		o = append(o, v)
	}
	return o
}

// at returns the value at time t, and whether the animation applies then.
func (a *anim) at(t float64) (string, bool) {
	if t < a.begin {
		return "", false
	}
	if a.set {
		return a.vals[0], a.dur == 0 || a.freeze || t < a.stop()
	}
	p := (t - a.begin) / a.dur
	if p >= a.repeat {
		if !a.freeze {
			return "", false
		}
		if p = a.repeat - math.Floor(a.repeat); p == 0 {
			p = 1
		}
	} else {
		p -= math.Floor(p)
	}
	n := len(a.vals)
	if n == 1 {
		return a.vals[0], true
	}
	ts := a.times
	if ts == nil {
		for i := range a.vals {
			if a.discrete {
				ts = append(ts, float64(i)/float64(n))
			} else {
				ts = append(ts, float64(i)/float64(n-1))
			}
		}
	}
	i := sort.Search(n, func(i int) bool { return ts[i] > p }) - 1
	if i < 0 {
		i = 0
	}
	if a.discrete || i >= n-1 {
		return a.vals[min(i, n-1)], true
	}
	q := (p - ts[i]) / (ts[i+1] - ts[i])
	if a.splines != nil {
		q = bezier(a.splines[i], q)
	}
	return mix(a.vals[i], a.vals[i+1], q), true
}

func bezier(s [4]float64, x float64) float64 {
	f := func(a, b, t float64) float64 { u := 1 - t; return 3*u*u*t*a + 3*u*t*t*b + t*t*t }
	lo, hi := 0.0, 1.0
	for i := 0; i < 40; i++ {
		m := (lo + hi) / 2
		if f(s[0], s[2], m) < x {
			lo = m
		} else {
			hi = m
		}
	}
	return f(s[1], s[3], (lo+hi)/2)
}

var hex3 = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func rgb(s string) (o [3]float64) {
	s = s[1:]
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	for i := range o {
		v, _ := strconv.ParseUint(s[i*2:i*2+2], 16, 8)
		o[i] = float64(v)
	}
	return
}

// mix blends two attribute values: colours, or any text whose numbers line up,
// such as paths with the same commands.
func mix(a, b string, p float64) string {
	if hex3.MatchString(a) && hex3.MatchString(b) {
		x, y := rgb(a), rgb(b)
		return fmt.Sprintf("rgb(%d,%d,%d)", int(math.Round(x[0]+(y[0]-x[0])*p)), int(math.Round(x[1]+(y[1]-x[1])*p)), int(math.Round(x[2]+(y[2]-x[2])*p)))
	}
	x, y := nums(a), nums(b)
	if len(x) != len(y) || len(x) == 0 || strings.HasPrefix(a, "#") {
		if p < 0.5 {
			return a
		}
		return b
	}
	i := 0
	return strings.TrimSpace(numRe.ReplaceAllStringFunc(b, func(string) string {
		v := x[i] + (y[i]-x[i])*p
		i++
		return " " + strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64)
	}))
}

// Frame writes the drawing as it stands at time t, at a pixel size.
func (d *Doc) Frame(t float64, w, h int) string {
	var b strings.Builder
	d.root.set("width", strconv.Itoa(w))
	d.root.set("height", strconv.Itoa(h))
	d.root.write(&b, t)
	return b.String()
}

func (n *node) write(b *strings.Builder, t float64) {
	if n.name == "" {
		_ = xml.EscapeText(b, []byte(n.text))
		return
	}
	over := map[string]string{}
	for _, k := range n.kids {
		if k.name != "animate" && k.name != "animateTransform" && k.name != "set" {
			continue
		}
		a, err := readAnim(k)
		if err != nil {
			continue
		}
		v, on := a.at(t)
		if !on {
			continue
		}
		if a.kind != "" {
			v = a.kind + "(" + strings.Join(strings.Fields(strings.ReplaceAll(v, ",", " ")), " ") + ")"
			if a.sum {
				cur, ok := over["transform"]
				if !ok {
					cur = n.get("transform")
				}
				v = cur + " " + v
			}
		}
		over[a.attr] = v
	}
	b.WriteString("<" + n.name)
	put := func(k, v string) {
		b.WriteString(" " + k + `="`)
		_ = xml.EscapeText(b, []byte(v))
		b.WriteString(`"`)
	}
	style := n.get("style")
	for _, a := range n.at {
		if _, ok := over[a.k]; !ok && a.k != "style" {
			put(a.k, a.v)
		}
	}
	ks := []string{}
	for k := range over {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		put(k, over[k])
		if style != "" && strings.Contains(style, k) { // style wins over attributes, so say it there too
			style += ";" + k + ":" + over[k]
		}
	}
	if style != "" {
		put("style", style)
	}
	b.WriteString(">")
	for _, k := range n.kids {
		if k.name != "animate" && k.name != "animateTransform" && k.name != "set" {
			k.write(b, t)
		}
	}
	b.WriteString("</" + n.name + ">")
}

// Footage lists the fields of a scene that take a video or picture.
func Footage(src string) []string {
	var o []string
	if IsScene(src) {
		for _, f := range Fields(src) {
			if f.Kind == "media" {
				o = append(o, f.Name)
			}
		}
	}
	return o
}

var drawRe = regexp.MustCompile(`\bdraw\b`)

// Check vets a drawing with its values filled in.
func Check(svg string, values map[string]string) error {
	if IsScene(svg) { // the sandbox is what keeps code safe; here only obvious slips are caught
		for _, f := range Fields(svg) {
			if !nameRe.MatchString(f.Name) {
				return fmt.Errorf("%q cannot be used as a field name", f.Name)
			}
		}
		if len(svg) > 1<<20 {
			return errors.New("the scene's code is over 1 MB")
		}
		if !drawRe.MatchString(svg) {
			return errors.New("a scene needs a function draw(t). A drawing needs to start with <svg")
		}
		return nil
	}
	s, err := Fill(svg, values, 1920, 1080, 4)
	if err != nil {
		return err
	}
	_, err = Parse(s)
	return err
}
