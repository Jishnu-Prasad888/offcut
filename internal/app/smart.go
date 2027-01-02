package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"offcut/internal/media"
	"offcut/internal/project"
)

// These are one-step helpers. The buttons in the app and the commands agents use
// both end up here.

func (s *Session) clip(id string) (*project.Project, *project.Track, *project.Clip, *project.Media, error) {
	p, _ := s.Store.Get()
	t, c := p.FindClip(id)
	if c == nil {
		return nil, nil, nil, nil, fmt.Errorf("no clip %q", id)
	}
	return p, t, c, p.FindMedia(c.MediaID), nil
}

// GreenScreen finds the screen colour by itself and turns keying on.
func (s *Session) GreenScreen(ctx context.Context, who project.Actor, id string) (string, error) {
	_, _, c, m, err := s.clip(id)
	if err != nil {
		return "", err
	}
	if m == nil || m.Kind == "audio" {
		return "", errors.New("green screen needs footage or an image")
	}
	col, sim, err := media.KeyColor(ctx, m, c.In+c.Duration*c.Speed/2)
	if err != nil {
		return "", err
	}
	_, err = s.Store.Apply(who, "Remove "+col+" background", []project.Op{{Op: "clip.set", ID: id, Set: map[string]any{"key.on": true, "key.color": col, "key.similarity": sim, "key.smooth": 0.06}}})
	return col, err
}

// Duck lowers a music clip wherever other clips make sound, by writing volume
// keyframes, so the result can be heard at once and adjusted by hand.
func (s *Session) Duck(ctx context.Context, who project.Actor, id string, to float64) (int, error) {
	p, _, c, m, err := s.clip(id)
	if err != nil {
		return 0, err
	}
	if m == nil || !m.HasAudio {
		return 0, fmt.Errorf("%s has no sound", id)
	}
	var loud [][2]float64
	for _, t := range p.Tracks {
		if t.Muted || t.Hidden && t.Kind == "video" {
			continue
		}
		for _, k := range t.Clips {
			km := p.FindMedia(k.MediaID)
			if k.ID == id || k.MediaID == c.MediaID || km == nil || !km.HasAudio || k.Muted || k.Freeze || k.Volume == 0 || k.Start >= c.End() || k.End() <= c.Start {
				continue
			}
			rs, err := media.Silences(ctx, km, -35, 0.6)
			if err != nil {
				return 0, err
			}
			at := k.In
			end := k.In + k.Duration*k.Speed
			add := func(a, b float64) {
				a, b = math.Max(a, k.In), math.Min(b, end)
				if b-a > 0.08 {
					x, y := k.Start+(a-k.In)/k.Speed, k.Start+(b-k.In)/k.Speed
					if k.Reverse {
						x, y = k.Start+(end-b)/k.Speed, k.Start+(end-a)/k.Speed
					}
					loud = append(loud, [2]float64{x, y})
				}
			}
			for _, r := range rs {
				add(at, r.From)
				at = math.Max(at, r.To)
			}
			add(at, end)
		}
	}
	if len(loud) == 0 {
		return 0, errors.New("nothing else makes sound under this clip")
	}
	sort.Slice(loud, func(i, j int) bool { return loud[i][0] < loud[j][0] })
	var spans [][2]float64
	for _, l := range loud { // short pauses stay low, or the music would pump
		if n := len(spans); n > 0 && l[0]-spans[n-1][1] < 1.2 {
			spans[n-1][1] = math.Max(spans[n-1][1], l[1])
		} else {
			spans = append(spans, l)
		}
	}
	full := c.Volume
	var ks []project.Key
	put := func(t, v float64, ease string) {
		t = p.Snap(t - c.Start)
		if n := len(ks); n > 0 && t <= ks[n-1].T {
			return
		}
		ks = append(ks, project.Key{T: t, V: v, Ease: ease})
	}
	for _, x := range spans {
		put(x[0]-0.35, full, "smooth")
		put(x[0], full*to, "hold")
		put(x[1]+0.1, full*to, "smooth")
		put(x[1]+0.7, full, "hold")
	}
	_, err = s.Store.Apply(who, "Lower music under speech", []project.Op{{Op: "keys.set", ID: id, Kind: "volume", Keys: ks}})
	return len(spans), err
}

// MatchLook nudges brightness, contrast and warmth so one clip sits with another.
func (s *Session) MatchLook(ctx context.Context, who project.Actor, id, ref string) error {
	p, _, c, m, err := s.clip(id)
	if err != nil {
		return err
	}
	_, r := p.FindClip(ref)
	if r == nil || m == nil || p.FindMedia(r.MediaID) == nil {
		return errors.New("matching needs two footage clips")
	}
	a, sa, err := media.Average(ctx, m, c.In+c.Duration*c.Speed/2)
	if err != nil {
		return err
	}
	b, sb, err := media.Average(ctx, p.FindMedia(r.MediaID), r.In+r.Duration*r.Speed/2)
	if err != nil {
		return err
	}
	lum := func(v [3]float64) float64 { return math.Max(4, 0.2126*v[0]+0.7152*v[1]+0.0722*v[2]) }
	warm := func(v [3]float64) float64 { return (v[0] - v[2]) / lum(v) }
	cl := func(v, lo, hi float64) float64 { return math.Round(math.Max(lo, math.Min(hi, v))*100) / 100 }
	k := cl(math.Max(sb, 4)/math.Max(sa, 4), 0.7, 1.5)
	// contrast pivots on mid grey, so work out the brightness that lands on the target after it
	br := cl(((lum(b)-127.5)/k+127.5)/lum(a), 0.5, 1.8)
	set := map[string]any{"color.contrast": cl(k*r.Color.Contrast, 0.3, 2), "color.brightness": cl(br*r.Color.Brightness, 0.3, 2),
		"color.temperature": cl((warm(b)-warm(a))/0.45+r.Color.Temperature, -1, 1), "color.saturation": r.Color.Saturation}
	_, err = s.Store.Apply(who, "Match look", []project.Op{{Op: "clip.set", ID: id, Set: set}})
	return err
}

// Process makes an improved copy of a clip's source and swaps it in.
func (s *Session) Process(ctx context.Context, who project.Actor, id, kind string, on func(float64)) error {
	p, _, c, m, err := s.clip(id)
	if err != nil {
		return err
	}
	if m == nil {
		return errors.New("this works on footage")
	}
	was := c.MediaID
	used := c.Duration * c.Speed // only what the clip shows, and a second on each side to trim into
	part := media.Part{From: math.Max(0, c.In-1), To: math.Min(m.Duration, c.In+used+1), W: p.Width, H: p.Height}
	if kind == "smooth-slow" { // one drawn picture for every frame of the edit, and the first lands on the clip's start
		part.Rate = p.FPS / math.Min(c.Speed, 1)
		if c.Speed >= 1 {
			part.Rate = math.Max(p.FPS, m.FPS) * 2 // not slowed yet: ready for half speed
		}
		part.From = c.In - math.Floor(math.Min(c.In, 0.5)*part.Rate)/part.Rate
		part.To = math.Min(m.Duration, c.In+used+0.5)
	}
	f, from, err := media.Process(ctx, m, kind, filepath.Join(s.Dir, "processed"), part, on)
	if err != nil {
		return err
	}
	n, err := media.Probe(ctx, f)
	if err != nil {
		return err
	}
	n.Name = strings.TrimSuffix(m.Name, filepath.Ext(m.Name)) + map[string]string{"stabilize": " steadied", "smooth-slow": " slow motion", "denoise-video": " cleaned", "upscale": " upscaled"}[kind] + filepath.Ext(n.Name)
	if _, _, c, _, err = s.clip(id); err != nil || c.MediaID != was { // it took a while: look again
		return errors.New("the clip changed while this was running, so it was left alone")
	}
	p, _ = s.Store.Get()
	_, err = s.Store.Apply(who, map[string]string{"stabilize": "Stabilise", "smooth-slow": "Smooth slow motion", "denoise-video": "Reduce picture noise", "upscale": "Upscale"}[kind],
		[]project.Op{{Op: "media.add", NewMedia: n}, {Op: "clip.source", ID: id, Media: mediaID(p, n), In: project.F(math.Max(0, c.In-from))}})
	return err
}

// mediaID predicts the id media.add will give a file.
func mediaID(p *project.Project, n *project.Media) string {
	for _, m := range p.Media {
		if m.Path == n.Path {
			return m.ID
		}
	}
	return fmt.Sprintf("m%d", p.NextID)
}

type recording struct {
	cmd  *exec.Cmd
	file string
	at   float64
	from time.Time
	done chan error
}

// Record starts recording the microphone; StopRecording puts it on the timeline.
func (s *Session) Record(at float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec != nil {
		return errors.New("already recording")
	}
	var in []string
	switch runtime.GOOS {
	case "linux":
		in = []string{"-f", "pulse", "-i", "default"}
	case "darwin":
		in = []string{"-f", "avfoundation", "-i", ":default"}
	default:
		return errors.New("recording is not available on this system yet. Record elsewhere and import the file")
	}
	f := filepath.Join(s.Dir, "recordings", "Voice "+time.Now().Format("2006-01-02 15-04-05")+".wav")
	if err := mkdirFor(f); err != nil {
		return err
	}
	cmd := exec.Command(media.Tool("ffmpeg"), append(append([]string{"-v", "error", "-y"}, in...), "-ac", "1", "-ar", "48000", f)...)
	ownGroup(cmd)
	cmd.Cancel = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	r := &recording{cmd: cmd, file: f, at: at, from: time.Now(), done: make(chan error, 1)}
	go func() { r.done <- cmd.Wait() }()
	select {
	case <-r.done:
		return errors.New("could not open the microphone. Check that one is connected and that PulseAudio or PipeWire is running")
	case <-time.After(400 * time.Millisecond):
	}
	s.rec = r
	return nil
}

func (s *Session) StopRecording(who project.Actor) (string, error) {
	s.mu.Lock()
	r := s.rec
	s.rec = nil
	s.mu.Unlock()
	if r == nil {
		return "", errors.New("nothing is being recorded")
	}
	_ = r.cmd.Process.Signal(syscall.SIGINT) // lets ffmpeg finish the file properly
	select {
	case <-r.done:
	case <-time.After(4 * time.Second):
		_ = r.cmd.Process.Kill()
		<-r.done
	}
	m, err := media.Probe(context.Background(), r.file)
	if err != nil {
		return "", errors.New("nothing was recorded")
	}
	p, _ := s.Store.Get()
	res, err := s.Store.Apply(who, "Record voice", []project.Op{{Op: "media.add", NewMedia: m}, {Op: "clip.add", Media: mediaID(p, m), Track: "A1", At: &r.at, Mode: "free", Set: map[string]any{"voice": true}}})
	if err != nil {
		return "", err
	}
	return res.Created[1][0], nil
}
