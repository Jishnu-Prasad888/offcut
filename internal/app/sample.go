package app

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"offcut/internal/media"
	"offcut/internal/project"
)

//go:embed sample/*.svg
var scenes embed.FS

// Sample makes a small project to play with: three moving pictures and a tune,
// drawn and synthesised here, so it works offline and nobody's footage is needed.
func Sample(ctx context.Context, root string) (*project.Store, error) {
	dir := filepath.Join(root, "Offcut sample")
	for i := 2; ; i++ {
		if _, err := os.Stat(dir); err != nil {
			break
		}
		dir = filepath.Join(root, fmt.Sprintf("Offcut sample %d", i))
	}
	files := filepath.Join(dir, "media")
	if err := os.MkdirAll(files, 0o755); err != nil {
		return nil, err
	}
	st, err := sample(ctx, dir, files)
	if err != nil {
		_ = os.RemoveAll(dir) // made just now, by us
	}
	return st, err
}

func sample(ctx context.Context, dir, files string) (*project.Store, error) {
	// each picture is larger than the frame, and drifts across it
	moves := []string{"x='(iw-ow)*t/7':y='(ih-oh)/2'", "x='(iw-ow)*(1-t/7)':y='(ih-oh)*t/7'", "x='(iw-ow)/2':y='(ih-oh)*(1-t/7)'"}
	es, err := scenes.ReadDir("sample")
	if err != nil {
		return nil, err
	}
	out := make([]string, len(es)+1)
	errs := make([]error, len(es)+1)
	var wg sync.WaitGroup
	for i, e := range es {
		wg.Go(func() {
			b, _ := scenes.ReadFile("sample/" + e.Name())
			svg := filepath.Join(files, "."+e.Name())
			defer os.Remove(svg)
			if errs[i] = os.WriteFile(svg, b, 0o644); errs[i] != nil {
				return
			}
			n := strings.TrimSuffix(e.Name(), ".svg")[2:]
			out[i] = filepath.Join(files, strings.ToUpper(n[:1])+n[1:]+".mp4")
			_, errs[i] = media.Run(ctx, "ffmpeg", "-v", "error", "-y", "-loop", "1", "-framerate", "30", "-t", "7", "-i", "file:"+svg,
				"-vf", "crop=1280:720:"+moves[i%len(moves)]+",format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "18", "-movflags", "+faststart", out[i])
		})
	}
	wg.Go(func() { // four soft chords, a plucked line over them, and a beat
		root := "220*pow(2,(if(lt(mod(t,8),2),0,if(lt(mod(t,8),4),-4,if(lt(mod(t,8),6),3,-2))))/12)"
		third := "if(lt(mod(t,8),2),3,4)"
		tone := func(vol float64, f, env string) string {
			return fmt.Sprintf("%g*sin(2*PI*mod(t,2)*%s)*%s", vol, f, env)
		}
		pad := "min(1,mod(t,2)*6)*min(1,(2-mod(t,2))*6)"
		x := strings.Join([]string{tone(0.09, root, pad), tone(0.07, root+"*pow(2,("+third+")/12)", pad), tone(0.07, root+"*1.4983", pad),
			"0.12*sin(2*PI*mod(t,0.5)*" + root + "*if(lt(mod(t,1),0.5),2,2.9966))*exp(-7*mod(t,0.5))", "0.4*sin(2*PI*(52*mod(t,0.5)+3*(1-exp(-30*mod(t,0.5)))))*exp(-14*mod(t,0.5))"}, "+")
		i := len(es)
		out[i] = filepath.Join(files, "Tune.m4a")
		_, errs[i] = media.Run(ctx, "ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "aevalsrc=exprs='"+x+"':s=44100:d=24", "-af", "afade=t=out:st=22:d=2", "-c:a", "aac", "-b:a", "160k", out[i])
	})
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("could not make the sample: %w", err)
	}
	st, err := project.Create(dir, "Offcut sample", 1920, 1080, 30)
	if err != nil {
		return nil, err
	}
	var ops []project.Op
	for _, f := range out {
		m, err := media.Probe(ctx, f)
		if err != nil {
			return nil, err
		}
		ops = append(ops, project.Op{Op: "media.add", NewMedia: m})
	}
	_, err = st.Apply(project.Actor{Name: "you"}, "Add the sample files", ops)
	return st, err
}
