# Offcut

A video editor you share with Claude Code or Codex. Select a clip, a stretch of time or a
part of the picture, and a small prompt box appears above it. The agent edits the same
timeline you are looking at while you keep working. Built with Wails 3, Go, React and ffmpeg.

## Install (Linux)

Ubuntu or Debian:

    sudo apt install ffmpeg libgtk-4-dev libwebkitgtk-6.0-dev gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-libav

Arch:

    sudo pacman -S ffmpeg gtk4 webkitgtk-6.0 gst-plugins-good gst-plugins-bad gst-libav

Then, with Go 1.26 and Node 22 or newer:

    make && make install
    offcut

The GStreamer packages matter: without them the preview stays black, though exports still work.
On macOS or Windows run `go mod tidy` before `make`; those two are untested.

For the agents, install at least one and sign in once in a terminal:

    npm install -g @anthropic-ai/claude-code
    npm install -g @openai/codex

## Working with an agent

- Prompt box: pick clips, drag across time (T, or Shift-drag the ruler), or press P and draw on the picture. `/` jumps to the box.
- Claude tab: ask about the whole video, read replies, answer to continue, or stop.
- Violet marks the agent: clips it is working on, and what it just changed.
- Light and dark appearance: it follows your desktop until you pick one with the sun or moon button at the top right.
- Several requests can run at once.
- "Undo its changes" takes back one request only. If you changed the same setting since, your value stays.
- When you edit during a request, the agent is told what you changed at its next command.
- Terminal: copies a command that continues that conversation in your shell. The reverse works too:
  run `claude` or `codex` in a project folder and it finds `AGENTS.md` / `CLAUDE.md` there, which point to `offcut guide`.
- Lock a track to keep everyone off it, agents included.

What agents may do: by default Claude can only run `offcut` commands and read files. "Let Claude
run any command" in the agent settings lifts that. Codex runs in its workspace sandbox with network access,
which it needs to reach the app.

### API proxy

Agent settings, Proxy: set an address and key to send Claude Code or Codex through a local proxy such as
CLIProxyAPI. Claude gets it as `ANTHROPIC_BASE_URL`; Codex as a custom provider that uses the Responses API.
The key is stored in `~/.config/offcut/settings.json`, readable only by you.

## Features

- **AI tab:** first cut, cut to the music, captions, tighten talking, grade, vertical version, title design, and a review of
  your edit. These go to the agent. Quick tools beside them run locally: green screen, lower music under speech, beat markers,
  match look, stabilise, smooth slow motion, clean up dark shots, freeze frame.
- **Titles and SVG graphics:** ten animated templates, your own SVG files, or describe one to the agent. Words and colours are
  editable fields, and the code is one click away.
- **Effects:** glow, grain, vignette, sharpen, colour split, glitch, pixelate, old screen, two colours, poster, negative, mirror,
  drop shadow, camera shake. Stack them and set how strong each is.
- **Compositing:** green or blue screen, masks with soft edges, crop, eight blend modes, adjustment layers.
- **Animation:** keyframes for size, position, turn, opacity, volume and blur, with six kinds of movement. Click the diamond beside a slider.
- **Colour:** brightness, contrast, colour, warmth, hue, shadows, highlights, mid tones, sepia, .cube LUTs, looks.
- **Time:** speed, play backwards, freeze frame. **Transitions:** fifteen.
- **Sound:** fades, volume keyframes, bass, treble, left and right, noise, loudness, voice clean-up, microphone recording (Linux and macOS).

### Writing SVG graphics

Start with `<svg viewBox="0 0 {{w}} {{h}}">`; the short side of the frame is always 1080. `{{title|Hello}}` makes a field.
`{{end-0.5}}`, `{{w/2}}` and `{{width(title,64,anton)}}` are worked out for you. Animate with `<animate>`, `<animateTransform>`
and `<set>`. Scripts, CSS animation and outside links are refused. `offcut guide` has the full rules.

## Command line

`offcut` is one program. With a project open in the app, commands go to it and show up live. Without the
app they edit the project in the current folder, so everything from import to export can be scripted:

    offcut new trip && cd trip
    offcut import ~/footage
    offcut add m1 --in 2 --out 9
    offcut text "Day one" --at 0.5 --for 3 text.font=anton
    offcut ask "cut the silences and add crossfades"
    offcut export -o trip.mp4

`offcut guide` has every command. `offcut serve trip` gives the full editor in a browser. `offcut undo`
needs the app or `serve` running, because history is kept in memory.

Transcription (`offcut transcribe`) uses Whisper if it is installed: `pip install openai-whisper`, or
whisper.cpp with `OFFCUT_WHISPER_MODEL` pointing at a model file.

## How it stays quick

- Each import gets a small preview copy with frequent keyframes, plus a filmstrip and waveform, cached in `~/.cache/offcut`.
- Only clips on screen are drawn, and the playhead moves outside React.
- Exports are cut into short pieces that render side by side and are cached in the project. Exporting again
  after a small change only redoes the pieces that changed.

## Limits

- Heard only in the export, not the preview: volume above 100%, tone, left and right, noise, loudness and voice clean-up.
- Backwards clips stutter and are silent in the preview. The export is smooth.
- In the Linux app window, blend modes and adjustment layers show exactly when paused; while playing they may look plain.
- Speed is constant per clip; there are no speed ramps. Masks do not follow moving subjects by themselves.
- Effects, green screen and LUTs apply to footage, images and colour clips. Titles and graphics take shadow and shake.
- Plain titles do not wrap and cannot show emoji. HDR footage is not tone mapped.

## Layout

    internal/project   the edit, every operation, undo
    internal/render    ffmpeg graphs, effects, segments, exports
    internal/graphic   SVG fields, safety checks, animation, templates
    internal/media     probing, preview copies, waveforms, silence, scenes, beats, stabilising, Whisper
    internal/app       open project, agent tasks, guide.md (what agents read)
    internal/cli       every command
    internal/server    local connection for the window, browser and command line
    frontend/src       the interface

A project is a folder: `project.offcut` is readable JSON, source files stay where they are.
Bundled fonts are under the SIL Open Font License (`internal/fonts/OFL.txt`).
