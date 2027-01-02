// Package tools fetches the programs Offcut relies on, so nobody has to install
// them by hand: ffmpeg, and Whisper for captions. Every download is a fixed
// version with a known checksum, kept in a folder of Offcut's own.
package tools

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ulikunitz/xz"
)

type part struct {
	url, sha string
	size     int64
	keep     func(name string) bool // files wanted from an archive
	as       string                 // for a plain file, its name
}

type pack struct {
	id, version string
	parts       map[string][]part // by GOOS/GOARCH
	try         []string          // run after unpacking, to prove it works here
}

const (
	ffURL = "https://github.com/BtbN/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/ffmpeg-n8.1.3-1018-g945159fc5b-"
	whURL = "https://github.com/ggml-org/whisper.cpp/releases/download/b5907/"
	chURL = "https://storage.googleapis.com/chrome-for-testing-public/159.0.8154.112/"
)

func ffFiles(n string) bool {
	n = strings.TrimSuffix(n, ".exe")
	return n == "ffmpeg" || n == "ffprobe" || n == "LICENSE.txt"
}
func chFiles(n string) bool { return !strings.HasSuffix(n, ".hyb") }
func whFiles(n string) bool {
	return strings.TrimSuffix(n, ".exe") == "whisper-cli" || strings.HasPrefix(n, "libggml") || strings.HasPrefix(n, "libwhisper") ||
		strings.HasPrefix(n, "ggml") && strings.HasSuffix(n, ".dll") || n == "whisper.dll" || n == "LICENSE"
}

// base understands about a hundred languages and is a good trade of size against accuracy.
var model = part{url: "https://huggingface.co/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-base.bin",
	sha: "60ed5bc3dd14eea856493d334349b405782ddcaf0028d4b5df4088345fba2efe", size: 147951465, as: "model.bin"}

var packs = map[string]pack{
	"ffmpeg": {id: "ffmpeg", version: "8.1.3", try: []string{"ffmpeg", "-version"}, parts: map[string][]part{
		"linux/amd64":   {{url: ffURL + "linux64-gpl-8.1.tar.xz", sha: "3bd3f0fbc19de29dc1ab395ca8539cd4f202d6a95be6a7ff7a8e2ddb966f92da", size: 62407624, keep: ffFiles}},
		"linux/arm64":   {{url: ffURL + "linuxarm64-gpl-8.1.tar.xz", sha: "ecc3b94e08441bbb1d1ed4e1d27c6000d8f8e7069a74661db639b8228fce6fdd", size: 52312220, keep: ffFiles}},
		"windows/amd64": {{url: ffURL + "win64-gpl-8.1.zip", sha: "69f58130894c67902d03a475cc3faec8ed621118f803b32a954d430035762264", size: 197534738, keep: ffFiles}},
	}},
	"captions": {id: "captions", version: "b5907", try: []string{"whisper-cli", "--help"}, parts: map[string][]part{
		"linux/amd64":   {{url: whURL + "whisper-bin-ubuntu-x64.tar.gz", sha: "a6199027fe5b4239c84171d2bca4c0ff44ec86a515494d5a39b237b212d429bd", size: 10413708, keep: whFiles}, model},
		"linux/arm64":   {{url: whURL + "whisper-bin-ubuntu-arm64.tar.gz", sha: "da2e86ac058e1db0281167355428665b82c0d92e4506d186a3894bec55ceefef", size: 4623550, keep: whFiles}, model},
		"windows/amd64": {{url: whURL + "whisper-bin-x64.zip", sha: "ecca07b277d943e9b9f4712856a144b857271a6b333104e511e1988e80db582b", size: 9168428, keep: whFiles}, model},
	}},
	// Draws scenes for an export when there is no Chrome or relative of it.
	"scenes": {id: "scenes", version: "159.0.8154.112", try: []string{"chrome-headless-shell", "--version"}, parts: map[string][]part{
		"linux/amd64": {{url: chURL + "linux64/chrome-headless-shell-linux64.zip", sha: "698e182d4e1144476a76e1453057a7cd8b4a5532270ff8813942df620b02a802", size: 131970436, keep: chFiles}},
		"linux/arm64": {{url: chURL + "linux-arm64/chrome-headless-shell-linux-arm64.zip", sha: "c9133d3f2ab193c266b6b5611e65d30813c8168896e15d00440df4030757bd00", size: 130065932, keep: chFiles}},
	}},
}

// Dir is where downloaded programs live. Unlike the cache, it is safe from clean-ups.
func Dir() string {
	if d := os.Getenv("OFFCUT_TOOLS"); d != "" {
		return d
	}
	if runtime.GOOS == "linux" {
		if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
			return filepath.Join(d, "offcut", "tools")
		}
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, ".local", "share", "offcut", "tools")
		}
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "offcut", "tools")
}

func (p pack) dir() string     { return filepath.Join(Dir(), p.id+"-"+p.version) }
func (p pack) mine() []part    { return p.parts[runtime.GOOS+"/"+runtime.GOARCH] }
func (p pack) installed() bool { st, err := os.Stat(p.dir()); return err == nil && st.IsDir() }

func exe(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

// Find gives the full path of a downloaded program or file, or "".
func Find(id, name string) string {
	p := filepath.Join(packs[id].dir(), name)
	for _, f := range []string{p, exe(p)} {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			return f
		}
	}
	return ""
}

type Status struct {
	ID        string  `json:"id"`
	Ready     bool    `json:"ready"`
	Source    string  `json:"source"` // system or offcut
	Available bool    `json:"available"`
	Size      int64   `json:"size"` // of the download
	Busy      bool    `json:"busy"`
	Progress  float64 `json:"progress"`
	Error     string  `json:"error,omitempty"`
}

var (
	mu   sync.Mutex
	live = map[string]*Status{} // downloads that are running, or failed last time
)

// Browser is the installed browser that can draw scenes, or "".
func Browser() string {
	for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "brave-browser", "microsoft-edge", "vivaldi"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func System(id string) bool {
	has := func(n string) bool { _, err := exec.LookPath(n); return err == nil }
	if id == "ffmpeg" {
		return has("ffmpeg") && has("ffprobe")
	}
	if id == "scenes" {
		return Browser() != ""
	}
	return has("whisper") || has("whisper-cli") && os.Getenv("OFFCUT_WHISPER_MODEL") != ""
}

func Get(id string) Status {
	p := packs[id]
	s := Status{ID: id, Available: len(p.mine()) > 0}
	for _, x := range p.mine() {
		s.Size += x.size
	}
	if p.installed() {
		s.Ready, s.Source = true, "offcut"
	} else if System(id) {
		s.Ready, s.Source = true, "system"
	}
	mu.Lock()
	defer mu.Unlock()
	if l := live[id]; l != nil {
		s.Busy, s.Progress, s.Error = l.Busy, l.Progress, l.Error
	}
	return s
}

func All() []Status { return []Status{Get("ffmpeg"), Get("captions"), Get("scenes")} }

// Install downloads and unpacks one pack. It either finishes completely or
// leaves nothing behind.
func Install(ctx context.Context, id string, on func(Status)) (err error) {
	p, ok := packs[id]
	if !ok {
		return fmt.Errorf("nothing called %q to set up; choose ffmpeg, captions or scenes", id)
	}
	if len(p.mine()) == 0 {
		if id == "ffmpeg" {
			return errors.New("there is no automatic download of ffmpeg for this system yet. On a Mac, run `brew install ffmpeg`")
		}
		if id == "scenes" {
			return errors.New("there is no automatic download for this system yet. Install Chrome, Chromium, Brave or Edge")
		}
		return errors.New("there is no automatic download for this system yet. Install Whisper with `pip install openai-whisper`")
	}
	mu.Lock()
	if l := live[id]; l != nil && l.Busy {
		mu.Unlock()
		return errors.New("this is already being downloaded")
	}
	live[id] = &Status{Busy: true}
	mu.Unlock()
	say := func(f func(*Status)) {
		mu.Lock()
		f(live[id])
		mu.Unlock()
		if on != nil {
			on(Get(id))
		}
	}
	defer func() {
		say(func(s *Status) {
			s.Busy, s.Progress = false, 0
			if err != nil {
				s.Error = err.Error()
			}
		})
	}()
	if p.installed() {
		return nil
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	es, _ := os.ReadDir(Dir())
	for _, e := range es { // left by a download that was killed
		if i, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), "getting-") && time.Since(i.ModTime()) > 6*time.Hour {
			_ = os.RemoveAll(filepath.Join(Dir(), e.Name()))
		}
	}
	tmp, err := os.MkdirTemp(Dir(), "getting-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		return err
	}
	total, done := Get(id).Size, int64(0)
	last := time.Time{}
	for i, x := range p.mine() {
		f := filepath.Join(tmp, fmt.Sprint(i))
		if x.as != "" {
			f = filepath.Join(out, x.as)
		}
		if err := fetch(ctx, x, f, func(n int64) {
			if done += n; time.Since(last) > 150*time.Millisecond {
				last = time.Now()
				say(func(s *Status) { s.Progress = 0.97 * float64(done) / float64(total) })
			}
		}); err != nil {
			return err
		}
		if x.as == "" {
			if err := unpack(f, x.url, out, x.keep); err != nil {
				return fmt.Errorf("could not unpack the download: %w", err)
			}
		}
	}
	if b, err := exec.CommandContext(ctx, filepath.Join(out, exe(p.try[0])), p.try[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("the download does not run on this computer: %w: %.200s", err, b)
	}
	return os.Rename(out, p.dir())
}

var client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second, TLSHandshakeTimeout: 15 * time.Second}}

func fetch(ctx context.Context, x part, to string, on func(int64)) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	stuck := errors.New("the download stopped moving. Check your connection and try again")
	idle := time.AfterFunc(60*time.Second, func() { stop(stuck) })
	defer idle.Stop()
	fail := func(err error) error {
		if context.Cause(ctx) == stuck {
			return stuck
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the download failed. Check your connection and try again (%w)", err)
	}
	rq, err := http.NewRequestWithContext(ctx, "GET", x.url, nil)
	if err != nil {
		return err
	}
	r, err := client.Do(rq)
	if err != nil {
		return fail(err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fail(errors.New(r.Status))
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<17)
	body := io.LimitReader(r.Body, x.size+1)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			idle.Reset(60 * time.Second)
			h.Write(buf[:n])
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			on(int64(n))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != x.sha {
		return errors.New("the download was not the file Offcut expected, so it was thrown away. Try again later")
	}
	return f.Close()
}

// unpack takes the wanted files out of an archive, flat, ignoring its folders.
func unpack(file, name, out string, keep func(string) bool) error {
	put := func(n string, r io.Reader) error {
		f, err := os.OpenFile(filepath.Join(out, n), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, r); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
	plain := func(n string) bool { return n != "" && n != "." && n != ".." && !strings.ContainsAny(n, `/\:`) }
	if strings.HasSuffix(name, ".zip") {
		z, err := zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, e := range z.File {
			n := path.Base(e.Name)
			if !e.Mode().IsRegular() || !plain(n) || !keep(n) {
				continue
			}
			r, err := e.Open()
			if err != nil {
				return err
			}
			err = put(n, r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 1<<20)
	var r io.Reader
	if strings.HasSuffix(name, ".xz") {
		r, err = xz.ReaderConfig{DictCap: 256 << 20}.NewReader(in) // what the ffmpeg builds are packed with
	} else {
		r, err = gzip.NewReader(in)
	}
	if err != nil {
		return err
	}
	t := tar.NewReader(r)
	for {
		e, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		n := path.Base(e.Name)
		if !plain(n) || !keep(n) {
			continue
		}
		switch e.Typeflag {
		case tar.TypeReg:
			err = put(n, t)
		case tar.TypeSymlink: // shared libraries point at each other within the folder
			if plain(e.Linkname) {
				err = os.Symlink(e.Linkname, filepath.Join(out, n))
			}
		}
		if err != nil {
			return err
		}
	}
}
