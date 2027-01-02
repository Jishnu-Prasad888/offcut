package graphic

import (
	"strings"
	"testing"
)

func TestTemplatesAreValid(t *testing.T) {
	ts := Templates()
	if len(ts) != 10+len(Scenes) {
		t.Fatal(len(ts))
	}
	for _, x := range ts {
		if IsScene(x.SVG) { // drawn for real in the render package's tests
			if err := Check(x.SVG, nil); err != nil || x.About == "" {
				t.Error(x.ID, err, "has no description or a mistake")
			}
			continue
		}
		for _, s := range [][2]float64{{1920, 1080}, {1080, 1920}} {
			f, err := Fill(x.SVG, map[string]string{"text": `a <b> & "c"`}, s[0], s[1], 4)
			if err != nil {
				t.Fatal(x.ID, err)
			}
			if _, err := Parse(f); err != nil {
				t.Fatal(x.ID, err)
			}
		}
	}
}

func TestExpressions(t *testing.T) {
	for in, want := range map[string]string{
		"{{w/2}}": "960", "{{ (h - 80) * 2 }}": "2000", "{{end-0.5}}": "3.5", "{{n|3}}{{n*2}}": "36", "{{t|a&amp;b}}": "a&amp;b", "{{-w+1}}": "-1919", "{{max(1,2,end)}}": "4", "{{t|ii}}{{width(t,1000,anton)-width(t,500,anton)*2}}": "ii0",
	} {
		if got, err := Fill(in, nil, 1920, 1080, 4); err != nil || got != want {
			t.Errorf("%s = %s, %v; want %s", in, got, err, want)
		}
	}
	for _, in := range []string{"{{nope}}", "{{w/0}}", "{{w+}}", "{{width(x,2,a)}}", "{{w|5}}", "{{2 2}}"} {
		if _, err := Fill(in, nil, 1, 1, 1); err == nil {
			t.Error(in, "should fail")
		}
	}
}

func TestUnsafeSVGIsRefused(t *testing.T) {
	wrap := func(s string) string { return `<svg viewBox="0 0 10 10">` + s + `</svg>` }
	for _, s := range []string{
		`<script>alert(1)</script>`, `<rect onclick="x()"/>`, `<image href="http://e.com/a.png"/>`, `<image href="file:///etc/passwd"/>`, `<use xlink:href="http://e.com#a"/>`,
		`<foreignObject><p/></foreignObject>`, `<rect fill="url(http://e.com/x)"/>`, `<style>@import 'x';</style>`, `<style>a{background:url(http://x)}</style>`, `<rect style="animation:x 1s"/>`,
		`<a href="javascript:x"/>`, `<animate attributeName="href" values="#a;http://x" dur="1s"/>`, `<rect><animate attributeName="x" values="1;2" dur="1s" begin="click"/></rect>`,
		`<image href="data:image/svg+xml;base64,AA"/>`, `<iframe/>`, `<rect>`,
	} {
		if _, err := Parse(wrap(s)); err == nil {
			t.Error("accepted", s)
		}
	}
	if err := Check(wrap(`<text>{{t|x}}</text>`), map[string]string{"t": `</text><script>alert(1)</script>`}); err != nil {
		t.Error("a value must be escaped, not refused:", err)
	}
	f, _ := Fill(wrap(`<text>{{t|x}}</text>`), map[string]string{"t": `<script>`}, 1, 1, 1)
	if strings.Contains(f, "<script") {
		t.Error(f)
	}
}

func TestAnimationValues(t *testing.T) {
	d, err := Parse(`<svg viewBox="0 0 10 10"><rect x="1"><animate attributeName="x" values="0;10" begin="1s" dur="2s" fill="freeze"/><animate attributeName="fill" from="#000000" to="#ffffff" dur="1s"/><animateTransform attributeName="transform" type="rotate" values="0 5 5;90 5 5" dur="1s" fill="freeze" additive="sum"/></rect></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[float64][]string{0.5: {`x="1"`, `rgb(128,128,128)`, `rotate(45 5 5)`}, 2: {`x="5"`, `rotate(90 5 5)`}, 9: {`x="10"`}} {
		f := d.Frame(at, 10, 10)
		for _, w := range want {
			if !strings.Contains(f, w) {
				t.Errorf("at %v: no %s in %s", at, w, f)
			}
		}
	}
	if !d.Animated || d.Until != 3 || d.Loops {
		t.Errorf("%+v", d)
	}
}
