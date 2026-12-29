package graphic

import (
	"embed"
	"regexp"
	"strings"
)

//go:embed templates/*.svg
var files embed.FS

type Template struct {
	ID     string  `json:"id"`
	About  string  `json:"about"`
	SVG    string  `json:"svg"`
	Fields []Field `json:"fields"`
}

var descRe = regexp.MustCompile(`<desc>([^<]*)</desc>`)

func Templates() []Template {
	var o []Template
	for _, id := range []string{"headline", "lower-third", "chapter", "quote", "callout", "marker", "follow", "news-bar", "countdown", "progress"} {
		b, err := files.ReadFile("templates/" + id + ".svg")
		if err != nil {
			continue
		}
		t := Template{ID: id, SVG: strings.TrimSpace(string(b)), Fields: Fields(string(b))}
		if m := descRe.FindStringSubmatch(t.SVG); m != nil {
			t.About = m[1]
		}
		o = append(o, t)
	}
	return o
}

func Find(id string) string {
	for _, t := range Templates() {
		if t.ID == id {
			return t.SVG
		}
	}
	return ""
}
