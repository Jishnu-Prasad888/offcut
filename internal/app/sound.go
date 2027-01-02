package app

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"

	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/sfx"
)

// Sound makes a sound effect and puts it on the timeline so that it lands at a
// time: a hit starts there, a whoosh is loudest there and a riser ends there.
func (s *Session) Sound(ctx context.Context, who project.Actor, kind string, at, long float64, set map[string]any) (string, error) {
	x := sfx.Find(kind)
	if x == nil {
		var n []string
		for _, a := range sfx.All {
			n = append(n, a.ID)
		}
		return "", fmt.Errorf("no sound called %q; choose %s", kind, strings.Join(n, ", "))
	}
	if long < 0 || long > 30 {
		return "", fmt.Errorf("a sound can last up to 30 seconds")
	}
	if long == 0 {
		long = x.Seconds
	}
	seed := rand.Uint64N(6) + 1 // a few versions of each, so repeats do not sound the same
	dir := filepath.Join(s.Dir, "sounds")
	f := filepath.Join(dir, x.Name(long, seed))
	if _, err := os.Stat(f); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(f, x.Make(long, seed), 0o644); err != nil {
			return "", err
		}
	}
	p, _ := s.Store.Get()
	var ops []project.Op
	id := ""
	for _, m := range p.Media {
		if m.Path == f {
			id = m.ID
		}
	}
	if id == "" {
		m, err := media.Probe(ctx, f)
		if err != nil {
			return "", err
		}
		m.Name = strings.ToUpper(kind[:1]) + kind[1:] + " sound"
		ops = append(ops, project.Op{Op: "media.add", NewMedia: m, As: "sound"})
		id = "$sound"
	}
	start, in := at-x.Land*long, 0.0
	if start < 0 {
		in, start = -start, 0
	}
	in = math.Min(in, long*0.9)
	if set == nil {
		set = map[string]any{}
	}
	if _, ok := set["volume"]; !ok {
		set["volume"] = 0.7
	}
	ops = append(ops, project.Op{Op: "clip.add", Media: id, At: &start, In: &in, Set: set, Mode: "free"})
	r, err := s.Store.Apply(who, "Add "+kind+" sound", ops)
	if err != nil {
		return "", err
	}
	last := r.Created[len(r.Created)-1]
	return last[0], nil
}
