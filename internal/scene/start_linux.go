package scene

import (
	"os"
	"os/exec"
	"syscall"
)

var gpuFlags = []string{"--use-angle=gl-egl", "--ignore-gpu-blocklist", "--enable-gpu", "--enable-gpu-rasterization"}

// startTied starts a browser that ends when this program does, even after a crash.
// The command is often a script around the real browser, so ending the command is
// not enough. The browser watches a pipe instead and quits once our end is gone.
func startTied(cmd *exec.Cmd) (stop func(), err error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{inR, outW} // numbers 3 and 4, where the browser looks
	cmd.Args = append(cmd.Args[:1:1], append([]string{"--remote-debugging-pipe"}, cmd.Args[1:]...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	inR.Close()
	outW.Close()
	stop = func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // the script and all it started
		}
		inW.Close()
		outR.Close()
	}
	if err != nil {
		stop()
		return nil, err
	}
	return stop, nil
}

// ways lists settings to try in turn: a laptop's fast card, whatever card there is, and none at all.
func ways() [][]string {
	w := [][]string{}
	const nv = "/usr/share/glvnd/egl_vendor.d/10_nvidia.json"
	if _, err := os.Stat("/proc/driver/nvidia/version"); err == nil {
		if _, err := os.Stat(nv); err == nil {
			w = append(w, []string{"__EGL_VENDOR_LIBRARY_FILENAMES=" + nv, "__NV_PRIME_RENDER_OFFLOAD=1"})
		}
	}
	return append(w, nil, nil)
}
