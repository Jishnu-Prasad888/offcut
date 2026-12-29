package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"offcut/internal/media"
	"offcut/internal/project"
)

// captionTrack finds the track captions live on, or the steps that make one.
func captionTrack(p *project.Project) (id string, clips []*project.Clip, make []project.Op) {
	for _, t := range p.Tracks {
		if t.Name == "Captions" {
			return t.ID, t.Clips, nil
		}
	}
	for n := 1; ; n++ {
		if id = fmt.Sprintf("V%d", n); p.FindTrack(id) == nil {
			return id, nil, []project.Op{{Op: "track.add", Kind: "video"}, {Op: "track.set", ID: id, Set: map[string]any{"name": "Captions"}}}
		}
	}
}

// AddCaptions puts timed lines on the Captions track as one step. With replace,
// the captions that are there now go first.
func (s *Session) AddCaptions(who project.Actor, lines []media.Word, replace bool) (int, string, error) {
	p, _ := s.Store.Get()
	id, old, ops := captionTrack(p)
	if replace && len(old) > 0 {
		var ids []string
		for _, c := range old {
			ids = append(ids, c.ID)
		}
		ops = append(ops, project.Op{Op: "clip.delete", IDs: ids})
	}
	wide, y := 42, 0.38
	if p.Width < p.Height {
		wide, y = 24, 0.28 // clear of the buttons that phone apps draw at the bottom
	}
	prevEnd, n := 0.0, 0
	for _, w := range lines {
		a, e := math.Max(p.Snap(w.From), prevEnd), p.Snap(w.To)
		txt := wrap(w.Text, wide)
		if txt == "" || e-a < p.Frame() {
			continue
		}
		prevEnd = e
		n++
		ops = append(ops, project.Op{Op: "text.add", Text: txt, Track: id, At: project.F(a), Duration: project.F(e - a), Mode: "overwrite",
			Set: map[string]any{"y": y, "text.size": 52.0, "text.box": true, "text.shadow": false}})
	}
	if n == 0 {
		return 0, "", errors.New("there is nothing to caption")
	}
	_, err := s.Store.Apply(who, fmt.Sprintf("Add %d captions", n), ops)
	return n, id, err
}

var notSpeech = regexp.MustCompile(`^\s*([\[(*♪].*[\])*♪]|[\s.♪-]*)\s*$`) // "[Music]", "(applause)"

// Caption listens to everything that is heard in the edit and writes what is said.
func (s *Session) Caption(ctx context.Context, who project.Actor, lang string, on func(float64)) (int, error) {
	p, _ := s.Store.Get()
	type job struct {
		c *project.Clip
		m *project.Media
	}
	var jobs []job
	for _, t := range p.Tracks {
		if t.Muted || t.Hidden && t.Kind == "video" {
			continue
		}
		for _, c := range t.Clips {
			if m := p.FindMedia(c.MediaID); m != nil && m.HasAudio && !c.Muted && !c.Freeze && !c.Reverse && c.Volume > 0 {
				jobs = append(jobs, job{c, m})
			}
		}
	}
	if len(jobs) == 0 {
		return 0, errors.New("nothing on the timeline has sound yet. Add a clip where somebody speaks first")
	}
	var lines []media.Word
	for i, j := range jobs {
		if on != nil {
			on(float64(i) / float64(len(jobs)))
		}
		ws, err := media.Transcribe(ctx, j.m, "", lang)
		if err != nil {
			return 0, err
		}
		in, out := j.c.In, j.c.In+j.c.Duration*j.c.Speed
		for _, w := range ws {
			if notSpeech.MatchString(w.Text) {
				continue
			}
			for _, x := range shorter(w, 80) {
				a, b := math.Max(x.From, in), math.Min(x.To, out)
				if b-a < 0.2 || b-a < 0.4*(x.To-x.From) { // mostly cut away
					continue
				}
				lines = append(lines, media.Word{From: j.c.Start + (a-in)/j.c.Speed, To: j.c.Start + (b-in)/j.c.Speed, Text: x.Text})
			}
		}
	}
	if len(lines) == 0 {
		return 0, errors.New("no speech was found in this video")
	}
	slices.SortStableFunc(lines, func(a, b media.Word) int {
		switch {
		case a.From < b.From:
			return -1
		case a.From > b.From:
			return 1
		}
		return 0
	})
	n, _, err := s.AddCaptions(who, lines, true)
	return n, err
}

// shorter breaks up a long line, sharing its time out by length.
func shorter(w media.Word, most int) []media.Word {
	total := len([]rune(w.Text))
	if total <= most {
		return []media.Word{w}
	}
	n := (total + most - 1) / most
	var out []media.Word
	cur, at, per := "", w.From, (w.To-w.From)/float64(total)
	for _, f := range strings.Fields(w.Text) {
		cur = strings.TrimSpace(cur + " " + f)
		if len([]rune(cur)) >= total/n && len(out) < n-1 {
			end := at + per*float64(len([]rune(cur))+1)
			out = append(out, media.Word{From: at, To: end, Text: cur})
			cur, at = "", end
		}
	}
	if cur != "" {
		out = append(out, media.Word{From: at, To: w.To, Text: cur})
	}
	return out
}

func wrap(s string, wide int) string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(s) {
		if cur != "" && len([]rune(cur))+1+len([]rune(w)) > wide {
			lines = append(lines, cur)
			cur = ""
		}
		cur = strings.TrimSpace(cur + " " + w)
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}
