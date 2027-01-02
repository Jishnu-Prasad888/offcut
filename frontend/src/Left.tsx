import { useEffect, useMemo, useRef, useState } from 'react'
import { ArrowUp, Blend, FileCode2, FileVideo, Film, FolderPlus, Image as Img, Layers, Music, Palette, Play, Search, Sparkles, Square, Trash2, Type, Volume2, Wand2 } from 'lucide-react'
import { clock } from './clock'
import { agentName, ask, attempt, call, conn, edit, findClip, findMedia, importPaths, length, mediaUrl, preparing, about as aboutPrep, set, setUpTool, short, smart, toast, useS } from './store'
import { fields, fill as fillSVG, isScene } from './graphic'
import { SceneView, type Timed } from './Scene'
import { dragIn } from './Timeline'
import { choose } from './Picker'
import { FIRST_CUT, inOrder } from './Start'
import type { Media, Op, Template } from './types'

export async function pickFiles() {
  importPaths(await choose('files', 'Import videos, photos and music'))
}

const TITLES: { name: string; css: React.CSSProperties; text: string; set: Record<string, unknown> }[] = [
  { name: 'Clean', text: 'Your title', css: { fontFamily: 'offcut-sans-bold' }, set: {} },
  { name: 'Loud', text: 'BIG NEWS', css: { fontFamily: 'offcut-anton-regular' }, set: { 'text.font': 'anton', 'text.size': 200, 'transition.type': 'zoom', 'transition.duration': 0.3 } },
  { name: 'Lower third', text: 'Name\nWhat they do', css: { fontFamily: 'offcut-bricolage-bold', background: '#1d1f24', padding: '2px 8px', fontSize: 13 }, set: { 'text.font': 'bricolage', 'text.size': 56, 'text.align': 'left', 'text.box': true, 'text.boxColor': '#1d1f24', 'text.boxOpacity': 0.95, 'text.shadow': false, y: 0.34, 'transition.type': 'slide-right', 'transition.duration': 0.5, fadeOut: 0.3 } },
  { name: 'Caption', text: 'What was said', css: { fontFamily: 'offcut-sans-bold', background: '#000a', padding: '2px 6px', fontSize: 13 }, set: { 'text.size': 52, 'text.box': true, 'text.shadow': false, y: 0.38 } },
  { name: 'Story', text: 'A quiet morning', css: { fontFamily: 'offcut-playfair-regular' }, set: { 'text.font': 'playfair', 'text.bold': false, 'text.size': 100, fadeIn: 0.8, fadeOut: 0.8 } },
  { name: 'Handwritten', text: 'day one', css: { fontFamily: 'offcut-caveat-bold', fontSize: 22 }, set: { 'text.font': 'caveat', 'text.size': 160, rotation: -4 } },
  { name: 'Outline', text: 'WAIT FOR IT', css: { fontFamily: 'offcut-archivo-regular', WebkitTextStroke: '3px #000', paintOrder: 'stroke fill', fontSize: 14 }, set: { 'text.font': 'archivo', 'text.outline': 8, 'text.shadow': false } },
  { name: 'Hindi', text: 'नमस्ते', css: { fontFamily: 'offcut-mukta-bold' }, set: { 'text.font': 'mukta', 'text.size': 130 } },
]
export const TRANS: [string, string][] = [['crossfade', 'Crossfade'], ['dip-black', 'Dip to black'], ['wipe-right', 'Wipe right'], ['wipe-left', 'Wipe left'], ['slide-left', 'Slide in from right'], ['slide-right', 'Slide in from left'], ['slide-up', 'Slide up'], ['slide-down', 'Slide down'], ['push-left', 'Push left'], ['push-up', 'Push up'], ['circle', 'Circle'], ['zoom', 'Zoom'], ['blur', 'Blur'], ['spin', 'Spin'], ['flash', 'Flash']]
const base = { 'color.brightness': 1, 'color.contrast': 1, 'color.saturation': 1, 'color.temperature': 0, 'color.sepia': 0, 'color.blur': 0, 'color.hue': 0 }
export const LOOKS: { name: string; css: string; set: Record<string, number> }[] = [
  { name: 'Original', css: '', set: {} },
  { name: 'Punchy', css: 'contrast(1.18) saturate(1.35)', set: { 'color.contrast': 1.18, 'color.saturation': 1.35 } },
  { name: 'Warm', css: 'sepia(.25) saturate(1.2)', set: { 'color.temperature': 0.45, 'color.saturation': 1.1 } },
  { name: 'Cool', css: 'hue-rotate(15deg) saturate(.9)', set: { 'color.temperature': -0.45, 'color.contrast': 1.05 } },
  { name: 'Faded', css: 'contrast(.8) brightness(1.1) saturate(.8)', set: { 'color.contrast': 0.8, 'color.brightness': 1.1, 'color.saturation': 0.8 } },
  { name: 'Old film', css: 'sepia(.6) contrast(1.1)', set: { 'color.sepia': 0.6, 'color.contrast': 1.1, 'color.brightness': 0.95 } },
  { name: 'Teal and orange', css: 'hue-rotate(-12deg) saturate(1.3) contrast(1.1)', set: { 'color.hue': -8, 'color.temperature': 0.25, 'color.saturation': 1.2, 'color.contrast': 1.12 } },
  { name: 'Night', css: 'brightness(.6) saturate(.7) hue-rotate(20deg)', set: { 'color.brightness': 0.62, 'color.temperature': -0.6, 'color.saturation': 0.75, 'color.contrast': 1.1 } },
  { name: 'Black and white', css: 'saturate(0) contrast(1.1)', set: { 'color.saturation': 0, 'color.contrast': 1.1 } },
  { name: 'Blur', css: 'blur(3px)', set: { 'color.blur': 18 } },
]
export const applyLook = (ids: string[], l: (typeof LOOKS)[number]) => edit([{ op: 'clip.set', ids, set: { ...base, ...l.set } }], `Look: ${l.name}`)
export const applyTrans = (ids: string[], kind: string, duration = 0.5) => edit([{ op: 'transition.set', ids, kind, duration }])

export const FX: [string, string, string][] = [['glow', 'Glow', 'brightness(1.25) saturate(1.2)'], ['grain', 'Film grain', 'contrast(1.05)'], ['vignette', 'Vignette', ''], ['sharpen', 'Sharpen', 'contrast(1.3)'], ['rgb-split', 'Colour split', ''], ['glitch', 'Glitch', ''], ['pixelate', 'Pixelate', ''], ['scanlines', 'Old screen', ''], ['duotone', 'Two colours', ''], ['posterize', 'Poster', 'contrast(3)'], ['invert', 'Negative', 'invert(1)'], ['mirror', 'Mirror', ''], ['shadow', 'Drop shadow', ''], ['shake', 'Camera shake', '']]
export const addEffect = (ids: string[], kind: string) => edit([{ op: 'effect.add', ids, kind }], `Effect: ${FX.find((f) => f[0] === kind)?.[1]}`).then((r) => r && set({ right: 'edit' }))
const addAtHead = (op: Op) => edit([{ ...op, at: clock.t }]).then((r) => r && set({ sel: r[0], right: 'edit' }))

/** One-press jobs. Local ones run straight away; the rest are requests to the agent. */
type Job = { name: string; about: string; run: () => void; off?: string }
function Smart() {
  const { sel, project, recording, process, settings, tools, agents } = useS()
  const p = project!
  const agent = agentName(settings.agent)
  const one = sel.length ? findClip(p, sel[0]) : undefined
  const m = findMedia(p, one?.clip.mediaId)
  const video = m?.kind === 'video' ? undefined : 'Select a video clip first'
  const pic = m && m.kind !== 'audio' ? undefined : 'Select a clip first'
  const sound = m && (m.kind === 'audio' || m.hasAudio) ? undefined : 'Select a clip with sound first'
  const tell = (t: string) => ask(t, sel.length ? { clips: sel, at: clock.t } : { at: clock.t }).then((ok) => ok && set({ right: 'agent' }))
  const proc = (kind: string) => () => { toast('Working on it. You can keep editing.'); set({ process: { id: sel[0], kind, progress: 0 } }); smart('process', { id: sel[0], kind }).then(() => set({ process: null })) }
  const need = p.media.length ? undefined : 'Import something first', noAgent = agents[settings.agent] ? undefined : `Set up ${agent} first`
  const kit = tools.find((t) => t.id === 'captions')
  const speech = p.tracks.some((t) => t.clips.some((c) => { const x = findMedia(p, c.mediaId); return x && (x.kind === 'audio' || x.hasAudio) }))
  const caption = () => { set({ process: { id: '', kind: 'captions', progress: 0 } }); smart('captions').then((r) => { set({ process: null }); if (r) toast(`Added ${r.count} ${r.count === 1 ? 'caption' : 'captions'}. Click one to fix its words.`) }) }
  const quick: Job[] = [
    kit && !kit.ready ? { name: kit.busy ? 'Setting up captions' : 'Set up captions', about: kit.busy ? `${Math.round(kit.progress * 100)}% downloaded` : kit.error ?? `A one-time ${Math.round(kit.size / 1e6)} MB download. Works offline after that`, off: kit.busy ? `${Math.round(kit.progress * 100)}% downloaded` : kit.available ? undefined : 'Install Whisper to use captions. See the README', run: () => setUpTool('captions').then((ok) => ok && toast('Captions are ready to use')) }
      : { name: 'Add captions', about: 'Writes what is said, replacing old captions', off: process ? 'Busy with something else' : speech ? undefined : 'Put a clip with sound on the timeline first', run: caption },
    { name: 'Put everything in order', about: 'One clip after another, music underneath', off: need ?? (length(p) ? 'For an empty timeline' : undefined), run: inOrder },
    { name: 'Remove green screen', about: 'Finds the colour by itself', off: pic, run: () => smart('greenscreen', { id: sel[0] }).then((r) => r && set({ right: 'edit' })) },
    { name: 'Lower music under speech', about: 'Select the music', off: sound, run: () => smart('duck', { id: sel[0] }).then((r) => r && toast(`Lowered in ${r.count} ${r.count === 1 ? 'place' : 'places'}`)) },
    { name: 'Mark the beat', about: 'Markers on every fourth beat, for snapping cuts', off: sound, run: () => smart('beats', { id: sel[0] }) },
    { name: 'Match look', about: 'Select two clips; the first is changed to match the second', off: sel.length === 2 ? undefined : 'Select two clips first', run: () => smart('match', { id: sel[0], ref: sel[1] }) },
    { name: 'Steady the picture', about: 'Takes a minute or two', off: process ? 'Busy with another clip' : video, run: proc('stabilize') },
    { name: 'Smooth slow motion', about: 'Adds in-between frames. Slow to make', off: process ? 'Busy with another clip' : video, run: proc('smooth-slow') },
    { name: 'Clean up a dark shot', about: 'Less picture noise', off: process ? 'Busy with another clip' : video, run: proc('denoise-video') },
    { name: 'Freeze this frame', about: 'Holds the frame at the playhead for 2 seconds', off: video, run: () => edit([{ op: 'clip.freeze', id: sel[0], at: clock.t }]) },
  ]
  const big: Job[] = [
    { name: 'Make a first cut', about: 'Watches everything you imported and builds an edit', off: need, run: () => tell(FIRST_CUT) },
    { name: 'Cut to the music', about: 'Lines cuts up with the beat', off: need, run: () => tell('Find the beat of the music on the timeline and re-time the video cuts so they land on beats. Vary the shot lengths.') },
    { name: 'Tighten the talking', about: 'Cuts silences and slow starts', off: need, run: () => tell('Cut the silences and dead time out of the talking parts, keep it natural, and hide the jump cuts with small punch-ins.') },
    { name: 'Grade the whole video', about: 'Evens out shots, then adds a look', off: need, run: () => tell('Match the look of the shots to each other, then give the whole video a tasteful cinematic grade with an adjustment.') },
    { name: 'Make it vertical', about: 'Reframes for Reels and Shorts', off: need, run: () => tell('Turn this into a 1080x1920 vertical video. Reframe every shot so the subject stays in view, and move and resize titles so they fit.') },
    { name: 'Design the titles', about: 'Animated graphics in one style', off: need, run: () => tell('Design a matching set of animated SVG graphics for this video: an opening title, and lower thirds or labels where they help. Pick fonts and colours that suit the footage, and make the words editable fields.') },
    { name: 'Check my edit', about: 'Looks for mistakes and suggests fixes', off: need, run: () => tell('Review the whole edit: flash frames, gaps, black frames, titles off screen or too short to read, uneven sound. Fix only clear mistakes and tell me what else you would improve.') },
  ]
  for (const j of big) j.off ??= noAgent
  const list = (js: Job[]) => js.map((j) => <button key={j.name} className="job" disabled={!!j.off} title={j.off} onClick={j.run}><b>{j.name}</b><span>{j.off ?? j.about}</span></button>)
  return <div className="scroll jobs">
    {process && <div className="busy"><progress value={process.progress} max={1} />{({ captions: 'Listening for speech', stabilize: 'Steadying', 'smooth-slow': 'Making in-between frames', 'denoise-video': 'Cleaning', upscale: 'Upscaling' } as any)[process.kind]}</div>}
    {recording && <p className="note">Recording. Press the microphone again to stop.</p>}
    <h4>Quick tools</h4>{list(quick.slice(0, 2))}
    <h4>{agent} does it</h4>{!agents[settings.agent] && <button className="wide" onClick={() => set({ dialog: 'settings' })}>Set up {agent}</button>}{list(big)}
    <h4>For the selected clip</h4>{list(quick.slice(2))}
  </div>
}

/** Describe it in words, on any library tab. */
function Describe({ hint, wrap }: { hint: string; wrap: (t: string) => string }) {
  const [v, setV] = useState('')
  const sel = useS((s) => s.sel)
  const send = async () => { if (v.trim() && (await ask(wrap(v.trim()), sel.length ? { clips: sel, at: clock.t } : { at: clock.t }))) { setV(''); toast('On it. It will appear on the timeline.') } }
  return <div className="ask flat"><div className="askrow"><Sparkles /><input value={v} placeholder={hint} aria-label={hint} onChange={(e) => setV(e.target.value)} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter' && !e.nativeEvent.isComposing) send() }} />{v && <button className="go" aria-label="Send" onClick={send}><ArrowUp /></button>}</div></div>
}

/** A scene template: a still picture, and the real thing while the pointer is on it. */
function SceneTile({ t }: { t: Template }) {
  const p = useS((s) => s.project)!, u = 1080 / Math.min(p.width, p.height), W = p.width * u, H = p.height * u
  const [on, setOn] = useState(false), view = useRef<Timed>(null), box = useRef<HTMLSpanElement>(null)
  const g = useMemo(() => {
    const vids = p.media.filter((m) => m.kind === 'video'), values: Record<string, string> = {}
    if (vids.length) fields(t.svg).filter((f) => f.kind === 'media').forEach((f, i) => { values[f.name] = vids[i % vids.length].id })
    return { svg: t.svg, values }
  }, [t, p.media])
  useEffect(() => {
    if (!on) return
    const t0 = performance.now(), h = setInterval(() => view.current?.time(((performance.now() - t0) / 1000) % 4), 40)
    return () => clearInterval(h)
  }, [on])
  const op: Op = { op: 'graphic.add', kind: t.id, duration: 4 }
  return <button className="tile" title={t.about} onPointerEnter={() => setOn(true)} onPointerLeave={() => setOn(false)}
    onPointerDown={(e) => dragIn(e, { op, name: t.id, kind: 'video', duration: 4 }, () => addAtHead(op))}>
    <span className="gprev scene" ref={box}><img src={`${conn.url}/scene/poster/${t.id}`} alt="" draggable={false} />{on && <SceneView ref={view} id={'tile-' + t.id} g={g} W={W} H={H} end={4} fps={30} px={260} live />}</span>
    {t.id[0].toUpperCase() + t.id.slice(1).replaceAll('-', ' ')}</button>
}
const BLANK = `// {{title|Hello}} {{color|#ff5a1f}} {{clip|media:}}
finish({ blur: 8, grain: 0.15 })
const word = type(v.title, { font: 'anton', size: 400, width: W * 0.85, fit: true })
function draw(t) {
  ctx.fillStyle = v.color; ctx.fillRect(0, 0, W, H)
  cover(footage.clip)
  word.draw((g, i) => { const p = at(t, i * 0.05, 0.7 + i * 0.05, 'expoOut'); return { y: (1 - p) * 420, mask: true } })
}`
function GraphicTile({ t }: { t: Template }) {
  const widths = useS((s) => s.widths), p = useS((s) => s.project)!
  const u = 1080 / Math.min(p.width, p.height), W = p.width * u, H = p.height * u
  const el = useRef<HTMLElement>(null)
  const html = useMemo(() => fillSVG(t.svg, {}, W, H, 3, widths), [t, W, H, widths])
  const play = useRef(0)
  const show = (at: number) => { const e = el.current?.shadowRoot?.querySelector('svg'); if (e?.setCurrentTime) { e.pauseAnimations(); e.setCurrentTime(at) } }
  useEffect(() => {
    const r = el.current!.shadowRoot ?? el.current!.attachShadow({ mode: 'open' })
    r.innerHTML = html
    const e = r.querySelector('svg')
    e?.setAttribute('width', '100%'); e?.setAttribute('height', '100%')
    show(2)
  }, [html])
  const op: Op = { op: 'graphic.add', kind: t.id, duration: t.id === 'countdown' ? 3 : 4 }
  return <button className="tile" title={t.about} onMouseEnter={() => { const t0 = performance.now(); clearInterval(play.current); play.current = window.setInterval(() => { const s = (performance.now() - t0) / 1000; show(s % 3.2) }, 40) }} onMouseLeave={() => { clearInterval(play.current); show(2) }}
    onPointerDown={(e) => dragIn(e, { op, name: t.id, kind: 'video', duration: op.duration as number }, () => addAtHead(op))}><span className="gprev" ref={el as any} />{t.id[0].toUpperCase() + t.id.slice(1).replaceAll('-', ' ')}</button>
}

/** Shown only when nothing on this computer can export a scene. */
function SceneSetup() {
  const k = useS((s) => s.tools).find((t) => t.id === 'scenes')
  if (!k || k.ready) return null
  return <p className="note">{k.busy ? `Getting ready: ${Math.round(k.progress * 100)}% downloaded` : <>Scenes play here, but exporting them needs {k.available ? <>a one-time {Math.round(k.size / 1e6)} MB download. <button className="link" onClick={() => setUpTool('scenes').then((ok) => ok && toast('Scenes are ready to export'))}>Set up</button></> : 'Chrome, Chromium, Brave or Edge.'}</>}</p>
}
const DRAW = `<svg viewBox="0 0 {{w}} {{h}}" xmlns="http://www.w3.org/2000/svg">
  <text x="{{w/2}}" y="{{h/2}}" text-anchor="middle" font-family="anton" font-size="180" fill="{{color|#ffffff}}">
    <animate attributeName="opacity" values="0;1" dur="0.5s" fill="freeze"/>{{text|Your words}}</text>
</svg>`
async function openSVG() {
  if (!conn.native) return addAtHead({ op: 'graphic.add', text: DRAW, duration: 4 })
  const r = await attempt(call<{ svg: string; path?: string }>('/api/native', { what: 'svg' }))
  if (r?.svg) addAtHead({ op: 'graphic.add', text: r.svg, duration: 4 })
}

type Sound = { id: string; about: string; seconds: number; land: number }
/** Made on this computer, free to use anywhere. */
function Sounds() {
  const [list, setList] = useState<Sound[]>([]), [on, setOn] = useState(''), el = useRef<HTMLAudioElement>(null)
  useEffect(() => { call<Sound[]>('/api/sounds', {}).then(setList).catch(() => {}) }, [])
  const hear = (id: string) => { const a = el.current!; if (on === id) { a.pause(); setOn(''); return } a.src = `${conn.url}/api/sound/${id}?token=${conn.token}`; a.play().then(() => setOn(id)).catch(() => {}) }
  return <div className="libscroll"><h4>Sound effects</h4><p className="note">Press play to hear one. Add puts it where the playhead is: a hit starts there, a whoosh is loudest there, a riser ends there.</p>
    <audio ref={el} onEnded={() => setOn('')} />
    <ul className="sounds">{list.map((s) => <li key={s.id}><button aria-label={`${on === s.id ? 'Stop' : 'Play'} ${s.id}`} onClick={() => hear(s.id)}>{on === s.id ? <Square /> : <Play />}</button><span><b>{s.id[0].toUpperCase() + s.id.slice(1)}</b><small>{s.about}</small></span><button className="add" onClick={() => smart('sound', { kind: s.id, at: clock.t }).then((r) => r && set({ sel: [(r as { id: string }).id] }))}>Add</button></li>)}</ul></div>
}

type Tab = 'media' | 'ai' | 'titles' | 'sounds' | 'effects' | 'transitions' | 'looks'
export function Left() {
  const [tab, setTab] = useState<Tab>('media')
  const graphics = useS((s) => s.graphics)
  const T = ({ k, icon, name }: { k: Tab; icon: React.ReactNode; name: string }) => <button role="tab" aria-selected={tab === k} onClick={() => setTab(k)}>{icon}{name}</button>
  return (
    <aside className="panel left">
      <nav className="rail" role="tablist" aria-orientation="vertical">
        <T k="media" icon={<Film />} name="Media" /><T k="ai" icon={<Sparkles />} name="AI" /><T k="titles" icon={<Type />} name="Titles" /><T k="sounds" icon={<Volume2 />} name="Sounds" /><T k="effects" icon={<Wand2 />} name="Effects" /><T k="transitions" icon={<Blend />} name="Transitions" /><T k="looks" icon={<Palette />} name="Looks" />
      </nav>
      <div className="lib">
        {tab === 'media' && <Bin />}
        {tab === 'ai' && <Smart />}
        {tab === 'titles' && <><Describe hint="Describe a title or graphic" wrap={(t) => `Make this at the playhead: ${t}. Use an SVG graphic for something flat and simple, and a scene (run "offcut guide scenes" first) for 3D, shaders, particles or footage in motion. Make its words, main colours and shots editable fields, and check how it looks at several moments.`} />
          <div className="libscroll"><h4>Scenes</h4><SceneSetup /><div className="tiles">{graphics.filter((t) => isScene(t.svg)).map((t) => <SceneTile key={t.id} t={t} />)}
            <button className="tile" title="Start from a few lines of code" onClick={() => addAtHead({ op: 'graphic.add', text: BLANK, duration: 4 })}><i className="tprev plus"><FileCode2 /></i>Blank scene</button></div>
          <h4>Animated</h4><div className="tiles">{graphics.filter((t) => !isScene(t.svg)).map((t) => <GraphicTile key={t.id} t={t} />)}
            <button className="tile" title={conn.native ? 'Use an SVG file' : 'Start from a simple SVG and edit its code'} onClick={openSVG}><i className="tprev plus"><FileCode2 /></i>{conn.native ? 'Open an SVG' : 'Blank SVG'}</button></div>
            <h4>Plain</h4><div className="tiles">{TITLES.map((t) => {
              const op: Op = { op: 'text.add', text: t.text, set: t.set, duration: 4 }
              return <button key={t.name} className="tile" title="Click to add at the playhead, or drag to the timeline" onPointerDown={(e) => dragIn(e, { op, name: t.name, kind: 'video', duration: 4 }, () => addAtHead(op))}><i className="tprev"><span style={t.css}>{t.text.split('\n')[0]}</span></i>{t.name}</button>
            })}</div></div></>}
        {tab === 'sounds' && <Sounds />}
        {tab === 'effects' && <><Describe hint="Describe an effect" wrap={(t) => `Create this effect using the effects, keyframes, blend modes and masks available: ${t}. Check a few frames.`} />
          <ClipTiles note="Drag onto a clip, or select clips and click." items={FX.map(([k, n, f]) => ({ key: k, name: n, prev: <i className={'lprev fx-' + k} style={{ filter: f }} />, run: (ids) => addEffect(ids, k) }))} /></>}
        {tab === 'transitions' && <ClipTiles note="Drag onto the clip that should come in this way, or select clips and click." items={TRANS.map(([k, n]) => ({ key: k, name: n, prev: <i className={'xprev x-' + k}><b /><b /></i>, run: (ids) => applyTrans(ids, k) }))} />}
        {tab === 'looks' && <><Describe hint="Describe a look" wrap={(t) => `Grade the selected clips, or the whole video if none are selected, to look like this: ${t}. Compare frames before and after.`} />
          <ClipTiles note="Drag onto a clip, or select clips and click." items={LOOKS.map((l) => ({ key: l.name, name: l.name, prev: <i className="lprev" style={{ filter: l.css }} />, run: (ids) => applyLook(ids, l) }))} />
          <button className="wide" title="Changes everything on the tracks below it" onClick={() => addAtHead({ op: 'adjust.add', duration: 5 })}><Layers /> Add an adjustment layer</button></>}
      </div>
    </aside>
  )
}

function ClipTiles({ items, note }: { note: string; items: { key: string; name: string; prev: React.ReactNode; run: (ids: string[]) => void }[] }) {
  const sel = useS((s) => s.sel)
  return <>
    <p className="note">{note}</p>
    <div className="tiles">{items.map((i) => <button key={i.key} className="tile" onPointerDown={(e) => dragIn(e, { op: { op: '' }, name: i.name, kind: 'clip', duration: 0, on: (c) => i.run([c]) }, () => sel.length && i.run(sel))}>{i.prev}{i.name}</button>)}</div>
  </>
}

function Bin() {
  const p = useS((s) => s.project)!, assets = useS((s) => s.assets)
  const [q, setQ] = useState('')
  const used = new Set(p.tracks.flatMap((t) => t.clips.map((c) => c.mediaId)))
  const list = p.media.filter((m) => m.name.toLowerCase().includes(q.toLowerCase()))
  const op = (m: Media): Op => ({ op: 'clip.add', media: m.id })
  return <>
    <div className="binbar">
      <button className="go" onClick={pickFiles}><FolderPlus /> Import</button>
      <label className="search"><Search /><input value={q} placeholder="Find" onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.stopPropagation()} /></label>
    </div>
    <div className="bin">
      {list.map((m) => {
        const a = assets[m.id], s = a?.strip, prep = preparing(a)
        return (
          <div key={m.id} className="media" tabIndex={0} title={`${m.name}\nDrag to the timeline, or double-click to choose a part`} onDoubleClick={() => m.kind !== 'audio' ? set({ source: m.id }) : edit([op(m)])} onKeyDown={(e) => { if (e.key === 'Enter') { e.stopPropagation(); set({ source: m.id }) } }}
            onPointerDown={(e) => { if (!(e.target as HTMLElement).closest('button')) dragIn(e, { op: op(m), name: m.name, kind: m.kind === 'audio' ? 'audio' : 'video', duration: m.kind === 'image' ? 5 : m.duration }) }}>
            <div className="thumb" style={s ? { backgroundImage: `url("${mediaUrl(m.id, 'strip')}")`, backgroundSize: m.kind === 'image' ? 'contain' : `${s.cols * 100}% auto`, backgroundPosition: m.kind === 'image' ? 'center' : `${((Math.min(2, s.count - 1) % s.cols) / Math.max(1, s.cols - 1)) * 100}% 0`, aspectRatio: '16/9' } : undefined}>
              {!s && (m.kind === 'audio' ? <Music /> : m.kind === 'image' ? <Img /> : <FileVideo />)}
              {m.kind !== 'image' && <span>{short(m.duration)}</span>}
              {prep && <small className={`prepping${prep.bad ? ' bad' : ''}`} title={aboutPrep(prep)}>{prep.short}</small>}
              {prep?.value !== undefined && <progress value={prep.value} max={1} aria-label={`Getting ${m.name} ready`} />}
            </div>
            <div className="mname">{m.name}</div>
            {a?.missing && <em>File is missing</em>}
            {used.has(m.id) && <i className="used" title="In the edit" />}
            <button className="del" title={used.has(m.id) ? 'Remove from the project, and its clips from the timeline' : 'Remove from the project'} onClick={() => edit([{ op: 'media.remove', id: m.id }])}><Trash2 /></button>
          </div>
        )
      })}
      {!p.media.length && <div className="binempty"><Film /><p>Drop videos, photos and music anywhere in this window, or press Import.</p></div>}
    </div>
  </>
}
