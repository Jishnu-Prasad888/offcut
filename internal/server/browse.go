package server

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"offcut/internal/project"
)

type entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Dir     bool   `json:"dir"`
	Project bool   `json:"project,omitempty"`
	Size    int64  `json:"size,omitempty"`
}

// browse lists a folder for the file chooser that stands in for the desktop's
// own when Offcut runs in a browser tab.
func browse(dir string) (any, error) {
	home, _ := os.UserHomeDir()
	if dir == "" {
		dir = home
		if v := filepath.Join(home, "Videos"); isDir(v) {
			dir = v
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if !isDir(dir) {
		return nil, fmt.Errorf("cannot open the folder %s", dir)
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("Offcut is not allowed to look in %s", dir)
	}
	list := []entry{}
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		st, err := os.Stat(p) // follows links
		if err != nil {
			continue
		}
		x := entry{Name: e.Name(), Path: p, Dir: st.IsDir()}
		if x.Dir {
			_, err := os.Stat(filepath.Join(p, project.FileName))
			x.Project = err == nil
		} else {
			x.Size = st.Size()
		}
		list = append(list, x)
	}
	slices.SortFunc(list, func(a, b entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	places := []entry{}
	for _, n := range []string{"", "Videos", "Movies", "Downloads", "Desktop", "Pictures", "Music"} {
		if p := filepath.Join(home, n); home != "" && isDir(p) {
			if n == "" {
				n = "Home"
			}
			places = append(places, entry{Name: n, Path: p, Dir: true})
		}
	}
	if runtime.GOOS == "windows" {
		for c := 'C'; c <= 'Z'; c++ {
			if p := string(c) + `:\`; isDir(p) {
				places = append(places, entry{Name: string(c) + ":", Path: p, Dir: true})
			}
		}
	} else {
		places = append(places, entry{Name: "Computer", Path: "/", Dir: true})
	}
	up := filepath.Dir(dir)
	if up == dir {
		up = ""
	}
	return map[string]any{"dir": dir, "up": up, "entries": list, "places": places}, nil
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }
