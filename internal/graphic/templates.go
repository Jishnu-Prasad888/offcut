package graphic

import (
	"embed"
	"regexp"
	"strings"
)

//go:embed templates/*
var files embed.FS

type Template struct {
	ID     string  `json:"id"`
	About  string  `json:"about"`
	SVG    string  `json:"svg"` // the drawing, or a scene's code
	Fields []Field `json:"fields"`
}

var descRe = regexp.MustCompile(`<desc>([^<]*)</desc>`)

var aboutRe = regexp.MustCompile(`^// (.*)`)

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
	for _, id := range Scenes {
		b, err := files.ReadFile("templates/" + id + ".js")
		if err != nil {
			continue
		}
		t := Template{ID: id, SVG: strings.TrimSpace(string(b)), Fields: Fields(string(b))}
		if m := aboutRe.FindStringSubmatch(t.SVG); m != nil {
			t.About = m[1]
		}
		o = append(o, t)
	}
	return o
}

// Scenes are the templates written in code, in the order people see them.
var Scenes = []string{"metal-title", "video-wall", "particle-title", "statement", "liquid-title", "glitch", "big-number", "light-tunnel", "split-reveal", "logo-sting"}

// Poster is a small picture of a scene template, drawn ahead of time.
func Poster(id string) []byte {
	b, _ := files.ReadFile("templates/" + id + ".jpg")
	return b
}

func Find(id string) string {
	for _, t := range Templates() {
		if t.ID == id {
			return t.SVG
		}
	}
	return ""
}
