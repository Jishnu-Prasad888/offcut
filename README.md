# Offcut

A video editor for people who have never edited a video, with an AI helper that works on the same
timeline as you. Click a clip, a stretch of time or a part of the picture, say what you want changed, and watch it
happen. Keep editing meanwhile. If you do not like what it did, one button takes back only its changes.

Everything also works by hand, without an AI helper or an account. Built with Go, React, ffmpeg and Wails 3.

<p align="center">
  <a href="https://github.com/Jishnu-Prasad888/offcut/releases/download/v0.4.0/offcut-launch.mp4"><img src="docs/launch.webp" width="300" alt="The Offcut launch film: metal letters cut apart, the editor in 3D, and eight kinds of video it can make"></a>
  <br>
  <a href="https://github.com/Jishnu-Prasad888/offcut/releases/download/v0.4.0/offcut-launch.mp4"><b>Watch it with sound</b></a> (24 seconds, 30 MB). No camera and no stock clips: every shot is an Offcut scene.
</p>

![Offcut with a first cut made by Claude](docs/editor.png)

## Status

Offcut is young. There are [downloads for 64-bit Linux](https://github.com/Jishnu-Prasad888/offcut/releases/latest); for anything else you build it yourself.

| | Browser version | App window |
|---|---|---|
| Linux | Works, tested | Builds, lightly tested |
| Windows, macOS | Builds, **not tested** | **Not tested** |

## Get it running

**Download (64-bit Linux).** From the [latest release](https://github.com/Jishnu-Prasad888/offcut/releases/latest), `offcut-linux-x64-browser` opens the editor in your browser and
needs no system packages. `offcut-linux-x64-app` has its own window, and needs the GTK and WebKit packages below.

    chmod +x offcut-linux-x64-browser
    ./offcut-linux-x64-browser

**Build the browser version.** The easiest one to build: a single program that opens the editor in your browser and needs no system
packages. With Go 1.26 and Node 22 or newer:

    make headless
    ./offcut

**Build the app window (Linux).** Needs GTK and WebKit first. Ubuntu or Debian:

    sudo apt install ffmpeg libgtk-4-dev libwebkitgtk-6.0-dev gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-libav

Arch:

    sudo pacman -S ffmpeg gtk4 webkitgtk-6.0 gst-plugins-good gst-plugins-bad gst-libav

Then `make && make install`, and start `offcut`. Without the GStreamer packages the preview stays black, though exports still work.

**The rest is set up inside the app:**

- **ffmpeg**, which reads and writes video. If it is missing, the first screen offers to download it (about 60 MB).
  On a Mac, use `brew install ffmpeg`.
- **Captions.** AI tab, Set up captions (about 160 MB, once). Speech is turned into text on your computer and never leaves it.
  On a Mac, use `pip install openai-whisper`.
- **An AI helper**, if you want one. Settings shows how to install and sign in to Claude Code or Codex. Both need their own account.

`offcut setup` shows the same in a terminal. Downloads come from fixed versions, and are refused if their checksum is wrong.

## Your first video

1. Press **Open the sample** to try things out, or **Create** and drop in your own files.
2. Press **Make a first cut** to let the helper build one, or **Put them in order** to start by hand.
3. Click a clip and type what you want, such as "make this slower and warmer".
4. Press **Export**.

Offcut starts with the everyday controls. **Advanced**, at the top right, adds keyframes, masks, blending, LUTs, tone and more.

## Working with an agent

- Prompt box: pick clips, drag across time (T, or Shift-drag the ruler), or press P and draw on the picture. `/` jumps to the box.
- Claude tab: ask about the whole video, read replies, answer to continue, or stop.
- Violet marks the agent: clips it is working on, and what it just changed.
- Light and dark appearance: it follows your desktop until you pick one with the sun or moon button at the top right.
- Several requests can run at once.
- Undo still works after you close the project and open it again.
- "Undo its changes" takes back one request only. If you changed the same setting since, your value stays.
- When you edit during a request, the agent is told what you changed at its next command.
- Terminal: copies a command that continues that conversation in your shell. The reverse works too:
  run `claude` or `codex` in a project folder and it finds `AGENTS.md` / `CLAUDE.md` there, which point to `offcut guide`.
- Lock a track to keep everyone off it, agents included.

What agents may do: by default Claude can only run `offcut` commands and read files. "Let Claude
run any command" in Settings, More options, lifts that. Codex runs in its workspace sandbox with network access,
which it needs to reach the app.

### API proxy

Settings, More options, Proxy: set an address and key to send Claude Code or Codex through a local proxy such as
CLIProxyAPI. Claude gets it as `ANTHROPIC_BASE_URL`; Codex as a custom provider that uses the Responses API.
The key is stored in `~/.config/offcut/settings.json`, readable only by you.

## Features

- **AI tab:** first cut, cut to the music, tighten talking, grade, vertical version, title design, and a review of
  your edit. These go to the agent. Quick tools beside them run locally: captions, green screen, lower music under speech, beat markers,
  match look, stabilise, smooth slow motion, clean up dark shots, freeze frame.
- **Scenes:** 3D type, shaders, particles, motion blur and your own footage flying through space. Ten are ready to use, with their
  words, colours, shots and sliders on the right. Agents write new ones in code (`offcut guide scenes`). The preview and the export run the same code.
- **Titles and SVG graphics:** ten animated templates, your own SVG files, or describe one to the agent. Words and colours are
  editable fields, and the code is one click away.
- **Effects:** glow, grain, vignette, sharpen, colour split, glitch, pixelate, old screen, two colours, poster, negative, mirror,
  drop shadow, camera shake. Stack them and set how strong each is.
- **Compositing:** green or blue screen, masks with soft edges, crop, eight blend modes, adjustment layers.
- **Animation:** keyframes for size, position, turn, opacity, volume and blur, with six kinds of movement. Click the diamond beside a slider.
- **Colour:** brightness, contrast, colour, warmth, hue, shadows, highlights, mid tones, sepia, .cube LUTs, looks.
- **Time:** speed, speed curves you can drag (slow in the middle, whip at the ends), play backwards, freeze frame. **Transitions:** fifteen.
- **Picture and sound apart:** a video lands as two clips on their own tracks, grouped so they move and cut together. Each has its own
  settings, and Ungroup (Ctrl+Shift+G) separates them.
- **Getting around:** Ctrl and the mouse wheel zooms the timeline, Shift and the wheel moves along it.
- **Sound effects:** seventeen made on your computer, so there is no licence to worry about: whooshes, hits, risers, drops, clicks, typing.
  Each lands on the moment you choose, so a riser ends there and a whoosh is loudest there.
- **Sound:** fades, volume keyframes, bass, treble, left and right, noise, loudness, voice clean-up, microphone recording (Linux and macOS).

### Writing SVG graphics

Start with `<svg viewBox="0 0 {{w}} {{h}}">`; the short side of the frame is always 1080. `{{title|Hello}}` makes a field.
`{{end-0.5}}`, `{{w/2}}` and `{{width(title,64,anton)}}` are worked out for you. Animate with `<animate>`, `<animateTransform>`
and `<set>`. Scripts, CSS animation and outside links are refused. `offcut guide` has the full rules.

### How scenes run

A scene's code runs in a sandbox with no network, no files and no view of the app, so a project from someone else can be opened safely.
Exports draw it in a hidden Chrome, Chromium, Brave or Edge. Without one, `offcut setup scenes` downloads a small renderer (Linux).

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
takes back the last edit.

`offcut captions auto` writes captions for what is said. `offcut transcribe` prints it with times. Both use the captions download,
or your own Whisper: `whisper`, or `whisper-cli` with `OFFCUT_WHISPER_MODEL` pointing at a model file.

## How it stays quick

- Each import gets a small preview copy with frequent keyframes, plus a filmstrip and waveform, cached in `~/.cache/offcut`.
- Only clips on screen are drawn, and the playhead moves outside React.
- Exports are cut into short pieces that render side by side and are cached in the project. Exporting again
  after a small change only redoes the pieces that changed.

## Limits

- Heard only in the export, not the preview: volume above 100%, tone, left and right, noise, loudness and voice clean-up.
- Backwards clips stutter and are silent in the preview. The export is smooth.
- In the Linux app window, blend modes and adjustment layers show exactly when paused; while playing they may look plain.
- Masks do not follow moving subjects by themselves.
- Effects, green screen and LUTs apply to footage, images and colour clips. Titles and graphics take shadow and shake.
- Plain titles do not wrap and cannot show emoji. HDR footage is not tone mapped.

## Layout

    internal/project   the edit, every operation, undo
    internal/render    ffmpeg graphs, effects, segments, exports
    internal/sfx       sound effects, worked out from scratch
    internal/scene     scenes: the sandbox, and the hidden browser that draws them for an export
    internal/graphic   SVG fields, safety checks, animation, templates
    internal/media     probing, preview copies, waveforms, silence, scenes, beats, stabilising, Whisper
    internal/app       open project, agent tasks, captions, the sample, guide.md (what agents read)
    internal/tools     downloads ffmpeg and the captions kit
    internal/cli       every command
    internal/server    local connection for the window, browser and command line
    frontend/src       the interface

A project is a folder: `project.offcut` is readable JSON, source files stay where they are. Every change is saved at once, and a
backup in `.offcut` is used if the file is ever damaged.
Bundled fonts are under the SIL Open Font License (`internal/fonts/OFL.txt`).
