// Package fonts bundles the title fonts. The preview (CSS @font-face) and the
// renderer (ffmpeg drawtext) use the same files, so titles match.
package fonts

import (
	"embed"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed *.ttf fonts.json widths.json OFL.txt
var FS embed.FS

type Font struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Regular []float64 `json:"regular"` // ascent, descent in em
	Bold    []float64 `json:"bold,omitempty"`
}

var (
	mu  sync.Mutex
	dir string
)

// All lists the bundled fonts. Several background jobs ask for it at the same
// moment on startup, so it must only ever be seen complete.
var All = sync.OnceValue(func() []Font {
	b, _ := FS.ReadFile("fonts.json")
	var all []Font
	_ = json.Unmarshal(b, &all)
	return all
})

// put writes a file in one step, so another program never reads half of it.
func put(p string, b []byte) error {
	t, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = t.Write(b)
	if e := t.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(t.Name(), p)
	}
	if err != nil {
		_ = os.Remove(t.Name())
	}
	return err
}

// unpack puts the bundled fonts where ffmpeg can read them. It looks again each
// time, since people do clear their cache folder while an app is open.
func unpack() (string, error) {
	mu.Lock()
	defer mu.Unlock()
	c, err := os.UserCacheDir()
	if err != nil {
		c = os.TempDir()
	}
	d := filepath.Join(c, "offcut", "fonts")
	if _, err := os.Stat(filepath.Join(d, "ready")); err == nil && d == dir {
		return d, nil
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	es, _ := FS.ReadDir(".")
	for _, x := range es {
		b, _ := FS.ReadFile(x.Name())
		p := filepath.Join(d, x.Name())
		if st, e := os.Stat(p); e == nil && st.Size() == int64(len(b)) {
			continue
		}
		if err := put(p, b); err != nil {
			return "", err
		}
	}
	if err := put(filepath.Join(d, "ready"), nil); err != nil {
		return "", err
	}
	dir = d
	return d, nil
}

// Resolve returns the on-disk font file plus its ascent and descent in em.
func Resolve(id string, bold bool) (path string, asc, desc float64, err error) {
	d, err := unpack()
	if err != nil {
		return "", 0, 0, err
	}
	f := All()[0]
	for _, x := range All() {
		if x.ID == id {
			f = x
		}
	}
	if bold && f.Bold != nil {
		return filepath.Join(d, f.ID+"-bold.ttf"), f.Bold[0], f.Bold[1], nil
	}
	return filepath.Join(d, f.ID+"-regular.ttf"), f.Regular[0], f.Regular[1], nil
}

// Names lists every face, such as "sans-bold".
func Names() []string {
	var o []string
	for _, f := range All() {
		if o = append(o, f.ID+"-regular"); len(f.Bold) > 0 {
			o = append(o, f.ID+"-bold")
		}
	}
	return o
}

func Exists(id string) bool {
	for _, x := range All() {
		if x.ID == id {
			return true
		}
	}
	return false
}

// Family is the unique name inside the bundled file, so a system font with the
// same name can never be picked instead.
func Family(id string, bold bool) string {
	p, _, _, err := Resolve(id, bold)
	if err != nil {
		return "sans"
	}
	n := strings.TrimSuffix(filepath.Base(p), ".ttf")
	a, b, _ := strings.Cut(n, "-")
	return "Offcut " + strings.ToUpper(a[:1]) + a[1:] + " " + strings.ToUpper(b[:1]) + b[1:]
}

func Dir() string { d, _ := unpack(); return d }

var (
	widthOnce sync.Once
	widths    map[string]map[string]float64
)

// Widths is each glyph's advance in thousandths of an em, by font file name.
func Widths() map[string]map[string]float64 {
	widthOnce.Do(func() {
		b, _ := FS.ReadFile("widths.json")
		_ = json.Unmarshal(b, &widths)
	})
	return widths
}

// Width estimates how wide one line is in px. name is an id such as "anton" or
// "sans-bold". Kerning is ignored, so treat it as good to a few percent.
func Width(s, name string, size float64) float64 {
	t := Widths()[FileFor(name)]
	n := 0.0
	for _, r := range s {
		if (r >= 0x900 && r <= 0x902) || (r >= 0x93c && r <= 0x93c) || (r >= 0x941 && r <= 0x948) || r == 0x94d {
			continue // marks that sit on the letter before them
		}
		w, ok := t[string(r)]
		if !ok {
			w = 600
		}
		n += w
	}
	return n * size / 1000
}

// FileFor maps "anton" or "sans-bold" to a bundled file name without extension.
func FileFor(name string) string {
	id, bold := strings.CutSuffix(name, "-bold")
	for _, f := range All() {
		if f.ID == id {
			if bold && f.Bold != nil {
				return id + "-bold"
			}
			return id + "-regular"
		}
	}
	return "sans-regular"
}

var confMu sync.Mutex

// Config writes a fontconfig file that adds the bundled fonts to the system's,
// for tools that look fonts up by name.
func Config() string {
	confMu.Lock()
	defer confMu.Unlock()
	dir, err := unpack()
	if err != nil {
		return ""
	}
	p := filepath.Join(dir, "fonts.conf")
	c := `<?xml version="1.0"?><!DOCTYPE fontconfig SYSTEM "fonts.dtd"><fontconfig><include ignore_missing="yes">/etc/fonts/fonts.conf</include><dir>` + dir + `</dir><cachedir>` + filepath.Join(dir, "cache") + `</cachedir></fontconfig>`
	if b, err := os.ReadFile(p); err != nil || string(b) != c {
		if put(p, []byte(c)) != nil {
			return ""
		}
	}
	return p
}
