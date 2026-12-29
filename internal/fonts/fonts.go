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
	once sync.Once
	all  []Font
	dir  string
	derr error
)

func All() []Font {
	b, _ := FS.ReadFile("fonts.json")
	if all == nil {
		_ = json.Unmarshal(b, &all)
	}
	return all
}

// Resolve returns the on-disk font file plus its ascent and descent in em.
func Resolve(id string, bold bool) (path string, asc, desc float64, err error) {
	once.Do(func() {
		c, e := os.UserCacheDir()
		if e != nil {
			c = os.TempDir()
		}
		dir = filepath.Join(c, "offcut", "fonts")
		if derr = os.MkdirAll(dir, 0o755); derr != nil {
			return
		}
		es, _ := FS.ReadDir(".")
		for _, x := range es {
			b, _ := FS.ReadFile(x.Name())
			p := filepath.Join(dir, x.Name())
			if st, e := os.Stat(p); e == nil && st.Size() == int64(len(b)) {
				continue
			}
			if derr = os.WriteFile(p, b, 0o644); derr != nil {
				return
			}
		}
	})
	if derr != nil {
		return "", 0, 0, derr
	}
	f := All()[0]
	for _, x := range All() {
		if x.ID == id {
			f = x
		}
	}
	if bold && f.Bold != nil {
		return filepath.Join(dir, f.ID+"-bold.ttf"), f.Bold[0], f.Bold[1], nil
	}
	return filepath.Join(dir, f.ID+"-regular.ttf"), f.Regular[0], f.Regular[1], nil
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

func Dir() string { return dir }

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

// Config writes a fontconfig file that adds the bundled fonts to the system's,
// for tools that look fonts up by name.
func Config() string {
	if _, _, _, err := Resolve("sans", false); err != nil {
		return ""
	}
	p := filepath.Join(dir, "fonts.conf")
	c := `<?xml version="1.0"?><!DOCTYPE fontconfig SYSTEM "fonts.dtd"><fontconfig><include ignore_missing="yes">/etc/fonts/fonts.conf</include><dir>` + dir + `</dir><cachedir>` + filepath.Join(dir, "cache") + `</cachedir></fontconfig>`
	if b, err := os.ReadFile(p); err != nil || string(b) != c {
		if os.WriteFile(p, []byte(c), 0o644) != nil {
			return ""
		}
	}
	return p
}
