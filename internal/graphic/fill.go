// Package graphic turns an SVG drawing with fields and animation into still
// frames. The preview animates the same drawing in the browser.
package graphic

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"

	"offcut/internal/fonts"
)

// Field is one {{name|default}} the user can fill in.
type Field struct {
	Name    string `json:"name"`
	Default string `json:"default"`
	Kind    string `json:"kind"` // text, color, number, media
	// The ends of a slider, for a number written as {{name|1|0..3}}.
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

var (
	holeRe  = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	nameRe  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	rangeRe = regexp.MustCompile(`^(-?[\d.]+)\|(-?[\d.]+)\.\.(-?[\d.]+)$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func Fields(svg string) []Field {
	out := []Field{}
	seen := map[string]bool{}
	for _, m := range holeRe.FindAllStringSubmatch(svg, -1) {
		n, d, ok := strings.Cut(html.UnescapeString(m[1]), "|")
		n = strings.TrimSpace(n)
		if !ok || seen[n] {
			continue
		}
		seen[n] = true
		f := Field{Name: n, Default: d, Kind: "text"}
		if colorRe.MatchString(d) {
			f.Kind = "color"
		} else if _, err := strconv.ParseFloat(d, 64); err == nil {
			f.Kind = "number"
		} else if m := rangeRe.FindStringSubmatch(d); m != nil {
			lo, _ := strconv.ParseFloat(m[2], 64)
			hi, _ := strconv.ParseFloat(m[3], 64)
			f.Kind, f.Default, f.Min, f.Max = "number", m[1], &lo, &hi
		} else if strings.HasPrefix(d, "media:") {
			f.Kind = "media"
		}
		out = append(out, f)
	}
	return out
}

// Small is the default of a footage field that is only ever shown small, such as
// one of many cards. It is read at less than half size, which is far quicker.
const Small = "media:small"

// IsScene tells code, drawn by package scene, from an SVG drawing.
func IsScene(src string) bool {
	s := strings.TrimSpace(src)
	return s != "" && s[0] != '<'
}

// Fill puts values into the fields and works out expressions. Besides fields,
// expressions know w and h (the frame, with its short side 1080), end (seconds
// the graphic lasts) and width(text, size, font).
func Fill(svg string, values map[string]string, w, h, end float64) (string, error) {
	vars := map[string]string{}
	for _, f := range Fields(svg) {
		if !nameRe.MatchString(f.Name) || f.Name == "w" || f.Name == "h" || f.Name == "end" || f.Name == "width" {
			return "", fmt.Errorf("%q cannot be used as a field name", f.Name)
		}
		v, ok := values[f.Name]
		if !ok || (f.Kind == "color" && !colorRe.MatchString(v)) {
			v = f.Default
		}
		if _, err := strconv.ParseFloat(v, 64); f.Kind == "number" && err != nil {
			v = f.Default
		}
		vars[f.Name] = v
	}
	nums := map[string]float64{"w": w, "h": h, "end": end}
	var bad error
	out := holeRe.ReplaceAllStringFunc(svg, func(m string) string {
		x := html.UnescapeString(m[2 : len(m)-2])
		if n, _, ok := strings.Cut(x, "|"); ok {
			return html.EscapeString(vars[strings.TrimSpace(n)])
		}
		x = strings.TrimSpace(x)
		if v, ok := vars[x]; ok {
			return html.EscapeString(v)
		}
		p := &expr{s: x, nums: nums, vars: vars}
		v := p.sum()
		if p.err == nil && p.i < len(p.s) {
			p.err = fmt.Errorf("unexpected %q", p.s[p.i:])
		}
		if p.err != nil {
			if bad == nil {
				bad = fmt.Errorf("{{%s}}: %w", x, p.err)
			}
			return "0"
		}
		return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
	})
	return out, bad
}

type expr struct {
	s    string
	i    int
	nums map[string]float64
	vars map[string]string
	err  error
}

func (p *expr) skip() {
	for p.i < len(p.s) && p.s[p.i] == ' ' {
		p.i++
	}
}
func (p *expr) take(c byte) bool {
	p.skip()
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}
func (p *expr) fail(f string, a ...any) float64 {
	if p.err == nil {
		p.err = fmt.Errorf(f, a...)
	}
	p.i = len(p.s)
	return 0
}
func (p *expr) sum() float64 {
	v := p.product()
	for {
		if p.take('+') {
			v += p.product()
		} else if p.take('-') {
			v -= p.product()
		} else {
			p.skip()
			return v
		}
	}
}
func (p *expr) product() float64 {
	v := p.atom()
	for {
		if p.take('*') {
			v *= p.atom()
		} else if p.take('/') {
			d := p.atom()
			if d == 0 {
				return p.fail("division by zero")
			}
			v /= d
		} else {
			return v
		}
	}
}
func (p *expr) word(ok func(byte) bool) string {
	p.skip()
	a := p.i
	for p.i < len(p.s) && ok(p.s[p.i]) {
		p.i++
	}
	return p.s[a:p.i]
}
func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}
func (p *expr) atom() float64 {
	if p.take('-') {
		return -p.atom()
	}
	if p.take('(') {
		v := p.sum()
		if !p.take(')') {
			return p.fail("missing )")
		}
		return v
	}
	if n := p.word(func(c byte) bool { return c >= '0' && c <= '9' || c == '.' }); n != "" {
		v, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return p.fail("%q is not a number", n)
		}
		return v
	}
	n := p.word(alnum)
	switch {
	case n == "width" || n == "max" || n == "min":
		if !p.take('(') {
			return p.fail("%s needs (", n)
		}
		if n != "width" {
			v := p.sum()
			for p.take(',') {
				if n == "max" {
					v = math.Max(v, p.sum())
				} else {
					v = math.Min(v, p.sum())
				}
			}
			if !p.take(')') {
				return p.fail("missing )")
			}
			return v
		}
		f := p.word(alnum)
		t, ok := p.vars[f]
		if !ok || !p.take(',') {
			return p.fail("use width(field, size, font)")
		}
		sz := p.sum()
		if !p.take(',') {
			return p.fail("use width(field, size, font)")
		}
		font := p.word(func(c byte) bool { return alnum(c) || c == '-' })
		if !p.take(')') {
			return p.fail("missing )")
		}
		return fonts.Width(t, font, sz)
	case n == "":
		return p.fail("something is missing")
	}
	if v, ok := p.nums[n]; ok {
		return v
	}
	if s, ok := p.vars[n]; ok {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return p.fail("%s is not a number", n)
		}
		return v
	}
	return p.fail("unknown name %q. Declare fields as {{%s|default}}", n, n)
}
