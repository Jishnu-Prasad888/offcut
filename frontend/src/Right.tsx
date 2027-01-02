import { useEffect, useRef, useState } from 'react'
import { ArrowUp, ChevronDown, ChevronLeft, ChevronRight, Eye, EyeOff, Trash2, Plus, RotateCcw, Sparkles, Square, Terminal, Undo2, X } from 'lucide-react'
import { clock, onTick, seek } from './clock'
import { at, EASES, keyed, putKey } from './anim'
import { fields, isScene, source, words } from './graphic'
import { agentName, ask, attempt, call, clearLive, edit, eff, findClip, findMedia, set, setLive, saveSettings, smart, soundOf, toast, undoTask, useS } from './store'
import { addEffect, applyLook, applyTrans, FX, LOOKS, TRANS } from './Left'
import { stopTask } from './Timeline'
import { choose } from './Picker'
import { Started } from './Start'
import type { Clip, Op, Project, Scope, Task } from './types'

export function Right() {
  const tab = useS((s) => s.right), n = useS((s) => s.tasks.filter((t) => t.status === 'running').length)
  const agent = useS((s) => s.settings.agent)
  return (
    <aside className="panel right">
      <nav className="tabs" role="tablist">
        <button role="tab" aria-selected={tab === 'edit'} onClick={() => set({ right: 'edit' })}>Settings</button>
        <button role="tab" aria-selected={tab === 'agent'} onClick={() => set({ right: 'agent' })}>{agentName(agent)}{n > 0 && <i className="count">{n}</i>}</button>
      </nav>
      {tab === 'edit' ? <Inspector /> : <Agent />}
    </aside>
  )
}

const dig = (c: any, path: string) => path.split('.').reduce((o, k) => o?.[k], c)
const nest = (path: string, v: unknown): Partial<Clip> => { const [a, b] = path.split('.'); return (b ? { [a]: { [b]: v } } : { [a]: v }) as Partial<Clip> }

function Slider({ clips, path, label, min, max, step = 0.01, reset, show = (v) => v.toFixed(2), prop }: { clips: Clip[]; path: string; label: string; min: number; max: number; step?: number; reset: number; show?: (v: number) => string; prop?: string }) {
  const adv = useS((s) => s.settings.advanced)
  if (prop && clips.length === 1 && (adv || clips[0].keys[prop]?.length)) return <KeySlider c={clips[0]} {...{ path, label, min, max, step, reset, show, prop }} />
  return <PlainSlider {...{ clips, path, label, min, max, step, reset, show }} />
}

/** A slider that can move over time. The diamond starts and removes keyframes. */
function KeySlider({ c: raw, path, label, min, max, step, reset, show, prop }: { c: Clip; path: string; label: string; min: number; max: number; step: number; reset: number; show: (v: number) => string; prop: string }) {
  const live = useS((s) => s.live[raw.id]), fps = useS((s) => s.project!.fps)
  const [t, setT] = useState(clock.t - raw.start)
  const c = eff(raw, live), on = keyed(raw, prop)
  useEffect(() => { let last = 0; return onTick((x, playing) => { if (!playing || performance.now() - last > 90) { last = performance.now(); setT(x - raw.start) } }) }, [raw.start])
  const lt = Math.round(Math.max(0, Math.min(raw.duration, t)) * fps) / fps, v = at(c, prop, lt)
  const ks = raw.keys[prop] ?? [], here = ks.find((k) => Math.abs(k.t - lt) < 0.6 / fps)
  const pending = useRef<number | null>(null)
  const commit = async () => {
    if (pending.current === null) return
    const n = pending.current; pending.current = null
    await edit([on ? { op: 'key.put', id: raw.id, kind: prop, at: lt, value: n } : { op: 'clip.set', id: raw.id, set: { [path]: n } }], label)
    if (pending.current === null) clearLive(raw.id)
  }
  const move = (n: number) => { pending.current = n; setLive(raw.id, on ? { keys: { [prop]: putKey(raw.keys[prop], lt, n, 1 / fps) } } : nest(path, n)) }
  const prev = ks.findLast((k) => k.t < lt - 0.6 / fps), next = ks.find((k) => k.t > lt + 0.6 / fps)
  const from = here ?? prev
  return <>
    <div className="slider keyed">
      <button className={'kf' + (here ? ' here' : on ? ' on' : '')} title={here ? 'Remove this keyframe' : on ? 'Add a keyframe here' : `Animate ${label.toLowerCase()} from here`} aria-label={`${label} keyframe`} onClick={() => edit([here ? { op: 'key.remove', id: raw.id, kind: prop, at: here.t } : { op: 'key.put', id: raw.id, kind: prop, at: lt, value: v }], here ? 'Remove keyframe' : 'Add keyframe')}><i /></button>
      <span onDoubleClick={() => { move(reset); commit() }} title="Double-click to reset">{label}</span>
      <input type="range" aria-label={label} min={min} max={max} step={step} value={v} style={{ '--p': `${((Math.min(max, Math.max(min, v)) - min) / (max - min)) * 100}%` } as any} onChange={(e) => move(+e.target.value)} onPointerUp={commit} onKeyUp={commit} onBlur={commit} />
      <output>{show(v)}</output>
    </div>
    {on && <div className="kfrow"><button disabled={!prev} aria-label="Previous keyframe" title="Previous keyframe" onClick={() => seek(raw.start + prev!.t)}><ChevronLeft /></button><button disabled={!next} aria-label="Next keyframe" title="Next keyframe" onClick={() => seek(raw.start + next!.t)}><ChevronRight /></button>
      {from && next && <select aria-label="How it moves to the next keyframe" value={from.ease} onChange={(e) => edit([{ op: 'key.put', id: raw.id, kind: prop, at: from.t, value: from.v, ease: e.target.value }], 'Change movement')}>{EASES.map((e) => <option key={e} value={e}>{EASE_NAMES[e]}</option>)}</select>}
      <button onClick={() => edit([{ op: 'clip.set', id: raw.id, set: { [path]: v } }, { op: 'keys.set', id: raw.id, kind: prop, keys: [] }], 'Stop animating')}>Clear</button></div>}
  </>
}
const EASE_NAMES: Record<string, string> = { smooth: 'Smooth', linear: 'Steady', in: 'Speeds up', out: 'Slows down', overshoot: 'Overshoots', hold: 'Jumps' }

function PlainSlider({ clips, path, label, min, max, step, reset, show }: { clips: Clip[]; path: string; label: string; min: number; max: number; step: number; reset: number; show: (v: number) => string }) {
  const live = useS((s) => s.live[clips[0].id])
  const v = dig(eff(clips[0], live), path) as number
  const pending = useRef<number | null>(null)
  const commit = async () => {
    if (pending.current === null) return
    const n = pending.current; pending.current = null
    await edit([{ op: 'clip.set', ids: clips.map((c) => c.id), set: { [path]: n } }], label)
    if (pending.current === null) clips.forEach((c) => clearLive(c.id))
  }
  return (
    <label className="slider">
      <span onDoubleClick={() => { pending.current = reset; commit() }} title="Double-click to reset">{label}</span>
      <input type="range" min={min} max={max} step={step} value={v} style={{ '--p': `${((Math.min(max, Math.max(min, v)) - min) / (max - min)) * 100}%` } as any}
        onChange={(e) => { const n = +e.target.value; pending.current = n; clips.forEach((c) => setLive(c.id, nest(path, n))) }} onPointerUp={commit} onKeyUp={commit} onBlur={commit} />
      <output>{show(v)}</output>
    </label>
  )
}
const Check = ({ clips, path, label }: { clips: Clip[]; path: string; label: string }) => (
  <label className="check"><input type="checkbox" checked={!!dig(clips[0], path)} onChange={(e) => edit([{ op: 'clip.set', ids: clips.map((c) => c.id), set: { [path]: e.target.checked } }], label)} />{label}</label>
)
const Pick = ({ clips, path, label, opts }: { clips: Clip[]; path: string; label: string; opts: [string, string][] }) => (
  <label className="pick"><span>{label}</span><select value={dig(clips[0], path)} onChange={(e) => edit([{ op: 'clip.set', ids: clips.map((c) => c.id), set: { [path]: e.target.value } }], label)}>{opts.map(([v, n]) => <option key={v} value={v}>{n}</option>)}</select></label>
)
function Swatch({ clips, path, label }: { clips: Clip[]; path: string; label: string }) {
  const live = useS((s) => s.live[clips[0].id])
  const v = dig(eff(clips[0], live), path)
  const timer = useRef(0)
  return <label className="pick"><span>{label}</span><input type="color" value={v} onChange={(e) => { // the picker fires constantly: show live, save when it settles
    const n = e.target.value; clips.forEach((c) => setLive(c.id, nest(path, n))); clearTimeout(timer.current)
    timer.current = window.setTimeout(async () => { await edit([{ op: 'clip.set', ids: clips.map((c) => c.id), set: { [path]: n } }], label); clips.forEach((c) => clearLive(c.id)) }, 350)
  }} /></label>
}
function Section({ title, open = true, children }: { title: string; open?: boolean; children: React.ReactNode }) {
  const [o, setO] = useState(open)
  return <section className="sec"><button className="sech" aria-expanded={o} onClick={() => setO(!o)}>{o ? <ChevronDown /> : <ChevronRight />}{title}</button>{o && <div>{children}</div>}</section>
}
const pct = (v: number) => `${Math.round(v * 100)}%`
const sec = (v: number) => `${v.toFixed(1)}s`

/** Which part of the recording the clip shows, without moving the clip. */
function Moment({ c, long }: { c: Clip; long: number }) {
  const live = useS((s) => s.live[c.id])
  const max = long - (c.freeze ? 0.04 : c.duration * c.speed), v = eff(c, live).in
  const pending = useRef<number | null>(null)
  if (max < 0.05) return null
  const commit = async () => {
    if (pending.current === null) return
    const n = pending.current; pending.current = null
    await edit([{ op: 'clip.slip', id: c.id, at: n }], 'Show another moment')
    if (pending.current === null) clearLive(c.id)
  }
  return (
    <label className="slider" title="Shows another moment of the same recording. The clip keeps its place and length">
      <span>Starts from</span>
      <input type="range" min={0} max={max} step={0.04} value={v} style={{ '--p': `${Math.min(1, v / max) * 100}%` } as any} onChange={(e) => { pending.current = +e.target.value; setLive(c.id, { in: pending.current }) }} onPointerUp={commit} onKeyUp={commit} onBlur={commit} />
      <output>{sec(v)}</output>
    </label>
  )
}

function Words({ c }: { c: Clip }) {
  const [v, setV] = useState(c.text!.content)
  const dirty = useRef(false)
  useEffect(() => { if (!dirty.current) setV(c.text!.content) }, [c.text!.content])
  const save = async () => { if (dirty.current) { dirty.current = false; await edit([{ op: 'clip.set', id: c.id, set: { 'text.content': v } }], 'Change words'); clearLive(c.id) } }
  return <textarea rows={3} value={v} aria-label="Words" onChange={(e) => { dirty.current = true; setV(e.target.value); setLive(c.id, nest('text.content', e.target.value)) }} onBlur={save} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Escape') e.currentTarget.blur() }} />
}

function Inspector() {
  const p = useS((s) => s.project)!, sel = useS((s) => s.sel), fonts = useS((s) => s.fonts), adv = useS((s) => s.settings.advanced)
  const hits = sel.map((id) => findClip(p, id)).filter((x) => !!x)
  if (!hits.length) return <ProjectPanel />
  const clips = hits.map((h) => h.clip), c = clips[0], m = findMedia(p, c.mediaId)
  const picture = hits.every((h) => h.track.kind === 'video')
  const adj = clips.some((k) => k.kind === 'adjust'), drawn = clips.some((k) => k.text || k.graphic || k.kind === 'adjust')
  const footage = clips.every((k) => k.kind === 'media') && picture
  const texts = clips.filter((k) => k.text)
  const moving = clips.every((k) => k.kind === 'media' && findMedia(p, k.mediaId)?.kind !== 'image')
  const sound = clips.every((k) => { const x = findMedia(p, k.mediaId); return x && (x.kind === 'audio' || x.hasAudio) })
  const split = clips.map((k) => soundOf(p, k)).filter((k) => !!k).map((k) => k.id)
  return (
    <div className="scroll" key={sel.join()}>
      <div className="what"><b>{clips.length > 1 ? `${clips.length} clips` : (c.graphic && words(c.graphic)) || c.name}</b>{clips.length === 1 && <span>{c.duration.toFixed(2)}s{m?.width ? `, ${m.width} by ${m.height}` : ''}</span>}</div>
      {hits.some((h) => h.track.locked) && <p className="note">This track is locked. Unlock it to make changes.</p>}
      {texts.length === clips.length && <Section title="Title">
        {clips.length === 1 && <Words key={c.id} c={c} />}
        <Pick clips={clips} path="text.font" label="Font" opts={fonts.map((f) => [f.id, f.name])} />
        <Slider clips={clips} path="text.size" label="Size" min={20} max={400} step={1} reset={110} show={(v) => String(Math.round(v))} />
        <Pick clips={clips} path="text.align" label="Align" opts={[['left', 'Left'], ['center', 'Centre'], ['right', 'Right']]} />
        <Swatch clips={clips} path="text.color" label="Colour" />
        <div className="row"><Check clips={clips} path="text.bold" label="Bold" /><Check clips={clips} path="text.shadow" label="Shadow" /><Check clips={clips} path="text.box" label="Box" /></div>
        {c.text!.box && <><Swatch clips={clips} path="text.boxColor" label="Box colour" /><Slider clips={clips} path="text.boxOpacity" label="Box strength" min={0} max={1} reset={0.6} show={pct} /></>}
        {(adv || c.text!.outline > 0) && <Slider clips={clips} path="text.outline" label="Outline" min={0} max={20} step={0.5} reset={0} show={(v) => String(v)} />}
        {c.text!.outline > 0 && <Swatch clips={clips} path="text.outlineColor" label="Outline colour" />}
        {adv && <Slider clips={clips} path="text.lineHeight" label="Line height" min={0.7} max={2} reset={1.15} />}
      </Section>}
      {c.kind === 'color' && <Section title="Colour"><Swatch clips={clips} path="fill" label="Fill" /></Section>}
      {clips.length === 1 && c.graphic && <GraphicPanel key={c.id} c={c} />}
      {picture && !adj && <Section title="Position">
        <Slider clips={clips} prop="scale" path="scale" label="Size" min={0.05} max={3} reset={1} show={pct} />
        <Slider clips={clips} prop="x" path="x" label="Left, right" min={-1} max={1} reset={0} show={pct} />
        <Slider clips={clips} prop="y" path="y" label="Up, down" min={-1} max={1} reset={0} show={pct} />
        <Slider clips={clips} prop="rotation" path="rotation" label="Turn" min={-180} max={180} step={1} reset={0} show={(v) => `${Math.round(v)}°`} />
        <Slider clips={clips} prop="opacity" path="opacity" label="Opacity" min={0} max={1} reset={1} show={pct} />
        {m && <Pick clips={clips} path="fit" label="Fit" opts={[['contain', 'Show all of it'], ['cover', 'Fill the frame'], ['stretch', 'Stretch']]} />}
        <Pick clips={clips} path="motion" label="Movement" opts={[['none', 'None'], ['zoom-in', 'Slow zoom in'], ['zoom-out', 'Slow zoom out'], ['pan-left', 'Drift left'], ['pan-right', 'Drift right']]} />
        <div className="row">{m && <Check clips={clips} path="flipH" label="Mirror" />}{moving && !c.freeze && m?.kind === 'video' && <Check clips={clips} path="reverse" label="Play backwards" />}</div>
        {c.reverse && <p className="note">Backwards clips can stutter and are silent here. The export is smooth, with sound.</p>}
      </Section>}
      {adj && <p className="note">Changes everything on the tracks below it.</p>}
      {picture && !drawn && <Effects clips={clips} />}
      {footage && <GreenScreen clips={clips} />}
      {picture && !texts.length && !clips.some((k) => k.graphic) && <Section title="Look">
        <div className="looks">{LOOKS.map((l) => <button key={l.name} title={l.name} onClick={() => applyLook(clips.map((k) => k.id), l)}><i className="lprev" style={{ filter: l.css }} /></button>)}</div>
        <Slider clips={clips} path="color.brightness" label="Brightness" min={0.2} max={2} reset={1} show={pct} />
        <Slider clips={clips} path="color.contrast" label="Contrast" min={0.2} max={2} reset={1} show={pct} />
        <Slider clips={clips} path="color.saturation" label="Colour" min={0} max={2.5} reset={1} show={pct} />
        <Slider clips={clips} path="color.temperature" label="Warmth" min={-1} max={1} reset={0} show={pct} />
        {adv && <><Slider clips={clips} path="color.hue" label="Hue" min={-180} max={180} step={1} reset={0} show={(v) => `${Math.round(v)}°`} />
        {!drawn && <><Slider clips={clips} path="color.shadows" label="Shadows" min={-1} max={1} reset={0} show={pct} />
        <Slider clips={clips} path="color.highlights" label="Highlights" min={-1} max={1} reset={0} show={pct} />
        <Slider clips={clips} path="color.gamma" label="Mid tones" min={0.4} max={2.5} reset={1} show={pct} /></>}
        <Slider clips={clips} path="color.sepia" label="Sepia" min={0} max={1} reset={0} show={pct} /></>}
        <Slider clips={clips} prop="blur" path="color.blur" label="Blur" min={0} max={60} step={1} reset={0} show={(v) => String(Math.round(v))} />
        {footage && (adv || c.lut) && <Lut clips={clips} />}
      </Section>}
      {picture && drawn && !adj && <Section title="Effects" open={false}><Stack clips={clips} only={['shadow', 'shake']} /></Section>}
      {picture && !adj && (adv || c.mask.shape !== 'none' || c.blend !== 'normal') && <Section title="Crop and mask" open={c.mask.shape !== 'none'}>
        {!drawn && <>{(['left', 'right', 'top', 'bottom'] as const).map((k) => <Slider key={k} clips={clips} path={`crop.${k}`} label={`Crop ${k}`} min={0} max={0.9} reset={0} show={pct} />)}</>}
        <Pick clips={clips} path="mask.shape" label="Mask" opts={[['none', 'None'], ['rectangle', 'Rectangle'], ['ellipse', 'Circle']]} />
        {c.mask.shape !== 'none' && <>
          <Slider clips={clips} path="mask.w" label="Width" min={0.02} max={1.5} reset={0.6} show={pct} /><Slider clips={clips} path="mask.h" label="Height" min={0.02} max={1.5} reset={0.6} show={pct} />
          <Slider clips={clips} path="mask.x" label="Left, right" min={-0.7} max={0.7} reset={0} show={pct} /><Slider clips={clips} path="mask.y" label="Up, down" min={-0.7} max={0.7} reset={0} show={pct} />
          {c.mask.shape === 'rectangle' && <Slider clips={clips} path="mask.radius" label="Round corners" min={0} max={1} reset={0} show={pct} />}
          <Slider clips={clips} path="mask.feather" label="Soft edge" min={0} max={1} reset={0} show={pct} /><Slider clips={clips} path="mask.rotation" label="Turn" min={-180} max={180} step={1} reset={0} show={(v) => `${Math.round(v)}°`} />
          <Check clips={clips} path="mask.invert" label="Hide the inside instead" /></>}
        <Pick clips={clips} path="blend" label="Blend" opts={[['normal', 'Normal'], ['multiply', 'Multiply, darker'], ['screen', 'Screen, lighter'], ['overlay', 'Overlay, contrast'], ['add', 'Add, glow'], ['darken', 'Darken'], ['lighten', 'Lighten'], ['difference', 'Difference']]} />
      </Section>}
      {split.length > 0 && <Section title="Sound"><button className="wide" onClick={() => set({ sel: split })}>{split.length > 1 ? 'Select their sound' : 'Select its sound'}</button><p className="note">The sound is a clip of its own, grouped with the picture. Ungroup them to move or cut one alone.</p></Section>}
      {sound && !split.length && <Section title="Sound">
        <Slider clips={clips} prop="volume" path="volume" label="Volume" min={0} max={2} reset={1} show={pct} />
        {c.volume > 1 && <p className="note">Over 100% is heard in the export, not in this preview.</p>}
        <div className="row"><Check clips={clips} path="muted" label="Mute" /><Check clips={clips} path="denoise" label="Reduce noise" /><Check clips={clips} path="normalize" label="Even out loudness" /><Check clips={clips} path="voice" label="Improve voice" /></div>
        {adv && <><Slider clips={clips} path="bass" label="Bass" min={-15} max={15} step={0.5} reset={0} show={(v) => `${v > 0 ? '+' : ''}${v}`} />
        <Slider clips={clips} path="treble" label="Treble" min={-15} max={15} step={0.5} reset={0} show={(v) => `${v > 0 ? '+' : ''}${v}`} />
        <Slider clips={clips} path="pan" label="Left, right" min={-1} max={1} reset={0} show={pct} /></>}
        {(c.denoise || c.normalize || c.voice || c.bass !== 0 || c.treble !== 0 || c.pan !== 0) && <p className="note">Tone, noise, loudness, voice and left or right are heard in the export, not in this preview.</p>}
      </Section>}
      <Section title="Timing">
        {moving && <Speed clips={clips} />}
        {moving && clips.length === 1 && m && <Moment c={c} long={m.duration} />}
        <Slider clips={clips} path="fadeIn" label="Fade in" min={0} max={5} step={0.1} reset={0} show={sec} />
        <Slider clips={clips} path="fadeOut" label="Fade out" min={0} max={5} step={0.1} reset={0} show={sec} />
        {(picture || c.transition.type !== 'none') && <label className="pick"><span>Enters with</span><select value={c.transition.type} onChange={(e) => applyTrans(clips.map((k) => k.id), e.target.value, c.transition.duration || 0.5)}><option value="none">A straight cut</option>{TRANS.map(([k, n]) => <option key={k} value={k}>{n}</option>)}</select></label>}
        {c.transition.type !== 'none' && <Slider clips={clips} path="transition.duration" label="For" min={0.1} max={3} step={0.1} reset={0.5} show={sec} />}
      </Section>
      {!adv && <button className="wide" title="Keyframes, masks, blending, tone and more" onClick={() => saveSettings({ advanced: true })}>Show all controls</button>}
    </div>
  )
}

function Stack({ clips, only }: { clips: Clip[]; only?: string[] }) {
  const c = clips[0], ids = clips.map((k) => k.id)
  const put = (i: number, s: object, label = 'Change effect') => edit([{ op: 'effect.set', id: c.id, index: i, kind: c.effects[i].type, set: s }], label)
  const [drag, setDrag] = useState<Record<number, number>>({})
  const name = (t: string) => FX.find((f) => f[0] === t)?.[1] ?? t
  const free = FX.filter(([k]) => !only || only.includes(k))
  return <>
    {clips.length > 1 && <p className="note">Adding applies to every selected clip. Select one clip to fine tune.</p>}
    {clips.length === 1 && c.effects.map((e, i) => <div key={i} className={'fx' + (e.off ? ' off' : '')}>
      <div className="slider"><span>{name(e.type)}</span><input type="range" aria-label={name(e.type)} min={0} max={1} step={0.01} value={drag[i] ?? e.amount} style={{ '--p': `${(drag[i] ?? e.amount) * 100}%` } as any}
        onChange={(x) => { const v = +x.target.value; setDrag({ ...drag, [i]: v }); setLive(c.id, { effects: c.effects.map((f, j) => (j === i ? { ...f, amount: v } : f)) }) }}
        onPointerUp={async () => { if (drag[i] !== undefined) { await put(i, { amount: drag[i] }); clearLive(c.id); setDrag({}) } }} onKeyUp={async () => { if (drag[i] !== undefined) { await put(i, { amount: drag[i] }); clearLive(c.id); setDrag({}) } }} /><output>{pct(drag[i] ?? e.amount)}</output></div>
      {(e.color || e.color2) && <input type="color" aria-label="Colour" value={e.color || '#000000'} onChange={(x) => put(i, { color: x.target.value })} />}{e.color2 && <input type="color" aria-label="Second colour" value={e.color2} onChange={(x) => put(i, { color2: x.target.value })} />}
      <button title={e.off ? 'Turn on' : 'Turn off'} aria-label={e.off ? 'Turn on' : 'Turn off'} onClick={() => put(i, { off: !e.off })}>{e.off ? <EyeOff /> : <Eye />}</button>
      <button title="Remove" aria-label={`Remove ${name(e.type)}`} onClick={() => edit([{ op: 'effect.remove', id: c.id, index: i }], 'Remove effect')}><Trash2 /></button></div>)}
    <label className="pick add"><Plus /><select value="" aria-label="Add an effect" onChange={(e) => e.target.value && addEffect(ids, e.target.value)}><option value="">Add an effect</option>{free.map(([k, n]) => <option key={k} value={k}>{n}</option>)}</select></label>
  </>
}
const Effects = ({ clips }: { clips: Clip[] }) => <Section title="Effects"><Stack clips={clips} /></Section>

function GreenScreen({ clips }: { clips: Clip[] }) {
  const c = clips[0], on = c.key.on
  return <Section title="Green screen" open={on}>
    {!on ? <button className="wide" onClick={async () => { for (const k of clips) await smart('greenscreen', { id: k.id }) }}>Remove the background</button> : <>
      <Swatch clips={clips} path="key.color" label="Colour" />
      <Slider clips={clips} path="key.similarity" label="Amount" min={0.02} max={0.5} step={0.005} reset={0.11} show={(v) => `${Math.round(v * 200)}%`} />
      <Slider clips={clips} path="key.smooth" label="Soft edge" min={0} max={0.4} step={0.005} reset={0.06} show={(v) => `${Math.round(v * 250)}%`} />
      <Slider clips={clips} path="key.spill" label="Remove tint" min={0} max={1} reset={0.8} show={pct} />
      <p className="note">Put the new background on a track below.</p>
      <button className="wide" onClick={() => edit([{ op: 'clip.set', ids: clips.map((k) => k.id), set: { 'key.on': false } }], 'Turn off green screen')}>Turn off</button></>}
  </Section>
}

function Lut({ clips }: { clips: Clip[] }) {
  const v = clips[0].lut
  const pick = async () => { const [p] = await choose('lut', 'Choose a .cube file'); if (p) edit([{ op: 'clip.set', ids: clips.map((c) => c.id), set: { lut: p } }], 'Apply LUT') }
  return <div className="pick"><span>LUT</span>{v ? <><b className="lutname" title={v}>{v.split('/').pop()}</b><button aria-label="Remove LUT" onClick={() => edit([{ op: 'clip.set', ids: clips.map((c) => c.id), set: { lut: '' } }], 'Remove LUT')}><X /></button></> : <button onClick={pick}>Choose a .cube file</button>}</div>
}

/** Chooses a video or picture for a scene, and where in it to start. */
function Footage({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const p = useS((s) => s.project)!, s = source(value.replace(/^media:/, '')), m = p.media.find((x) => x.id === s.id)
  const [at, setAt] = useState(s.start)
  useEffect(() => setAt(s.start), [s.start])
  const join = (id: string, t: number) => id && id + (t ? '@' + +t.toFixed(2) : '') + (s.speed !== 1 ? '*' + s.speed : '')
  return <span className="footage"><select value={m ? s.id : ''} onChange={(e) => onChange(join(e.target.value, 0))}><option value="">None</option>{p.media.filter((x) => x.kind !== 'audio').map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}</select>
    {m?.kind === 'video' && <input type="range" aria-label="Starts from" title={`Starts at ${at.toFixed(1)}s`} min={0} max={Math.max(0.1, m.duration - 0.5)} step={0.05} value={at} onChange={(e) => setAt(+e.target.value)} onPointerUp={() => onChange(join(s.id, at))} onKeyUp={() => onChange(join(s.id, at))} />}</span>
}
function GraphicPanel({ c }: { c: Clip }) {
  const g = c.graphic!, live = useS((s) => s.live[c.id]?.graphic?.values) ?? {}
  const [code, setCode] = useState<string | null>(null)
  const [v, setV] = useState('')
  const timer = useRef(0), scene = isScene(g.svg)
  const put = (name: string, value: string, now = false) => {
    setLive(c.id, { graphic: { ...g, values: { ...g.values, ...live, [name]: value } } })
    clearTimeout(timer.current)
    timer.current = window.setTimeout(async () => { await edit([{ op: 'graphic.set', id: c.id, values: { [name]: value } }], 'Change graphic'); clearLive(c.id) }, now ? 0 : 500)
  }
  const send = async () => { if (v.trim() && (await ask(v, { clips: [c.id], at: clock.t }))) setV('') }
  return <Section title={scene ? 'Scene' : 'Graphic'}>
    {fields(g.svg).map((f) => {
      const val = live[f.name] ?? g.values[f.name] ?? f.default, label = (f.name[0].toUpperCase() + f.name.slice(1)).replace(/(\d+)$/, ' $1')
      return <label key={f.name} className="pick"><span>{label}</span>{f.kind === 'media' ? <Footage value={val} onChange={(x) => put(f.name, x, true)} /> : f.max !== undefined ? <input type="range" min={f.min} max={f.max} step={(f.max - f.min!) / 200} value={+val} aria-label={label} onChange={(e) => put(f.name, e.target.value)} /> : f.kind === 'color' ? <input type="color" value={val} onChange={(e) => put(f.name, e.target.value)} /> : <input value={val} inputMode={f.kind === 'number' ? 'decimal' : undefined} onChange={(e) => put(f.name, e.target.value)} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter' || e.key === 'Escape') e.currentTarget.blur() }} />}</label>
    })}
    <div className="ask flat"><div className="askrow"><Sparkles /><input value={v} placeholder="Redesign it: say how" aria-label="Redesign this graphic" onChange={(e) => setV(e.target.value)} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter' && !e.nativeEvent.isComposing) send() }} />{v && <button className="go" aria-label="Send" onClick={send}><ArrowUp /></button>}</div></div>
    {code === null ? <button className="wide" onClick={() => setCode(g.svg)}>{scene ? 'Edit the code' : 'Edit the SVG'}</button> : <>
      <textarea className="code" rows={14} spellCheck={false} value={code} aria-label="SVG code" onChange={(e) => setCode(e.target.value)} onKeyDown={(e) => e.stopPropagation()} />
      <div className="row"><button className="go" onClick={async () => { if (await edit([{ op: 'graphic.set', id: c.id, text: code }], scene ? 'Edit scene' : 'Edit SVG')) toast('Graphic updated') }}>Apply</button><button onClick={() => setCode(null)}>Close</button></div>
      <p className="note">{scene ? <>Write {'{{name|Your text}}'} in a comment to make a field, then read it as v.name. <code>offcut guide scenes</code> lists everything the code can use.</> : <>Write {'{{name|Your text}}'} to make a field. {'{{w}}'}, {'{{h}}'} and {'{{end}}'} are the frame and the time on screen. Animate with animate and animateTransform.</>}</p></>}
  </Section>
}

const CURVES: [string, string][] = [['', 'Even'], ['hit', 'Slow in the middle'], ['speed-up', 'Speeds up'], ['slow-down', 'Slows down'], ['pulse', 'Pulse'], ['edges', 'Whip at the ends']]
/** The speed curve: drag a point up for faster, down for slower. */
function Curve({ c, ids }: { c: Clip; ids: string[] }) {
  const n = 9, from = (r?: number[]) => Array.from({ length: n }, (_, i) => { if (!r || r.length < 2) return 1; const x = (i / (n - 1)) * (r.length - 1), j = Math.min(Math.floor(x), r.length - 2); return r[j] + (r[j + 1] - r[j]) * (x - j) })
  const [pts, setPts] = useState(() => from(c.ramp)), [drag, setDrag] = useState(-1), box = useRef<SVGSVGElement>(null)
  const key = JSON.stringify(c.ramp ?? [])
  useEffect(() => setPts(from(c.ramp)), [key])
  const W = 240, H = 84, y = (v: number) => H / 2 - (Math.log2(v) / 3.2) * (H / 2 - 6), mean = pts.reduce((a, b) => a + b) / n
  const line = pts.map((v, i) => `${i ? 'L' : 'M'}${(i / (n - 1)) * W},${y(v)}`).join('')
  const move = (e: React.PointerEvent) => { if (drag < 0) return; const b = box.current!.getBoundingClientRect(), v = Math.pow(2, ((H / 2 - ((e.clientY - b.top) / b.height) * H) / (H / 2 - 6)) * 3.2); setPts(pts.map((p, i) => (i === drag ? Math.max(0.12, Math.min(9, v)) : p))) }
  const drop = () => { if (drag < 0) return; setDrag(-1); edit([{ op: 'clip.ramp', ids, curve: pts.map((v) => +v.toFixed(3)) }], 'Speed curve') }
  return <div className="curve">
    <label className="pick"><span>Speed curve</span><select value={c.ramp?.length ? 'own' : ''} onChange={(e) => edit([{ op: 'clip.ramp', ids, kind: e.target.value || 'none' }])}>{CURVES.map(([k, l]) => <option key={k} value={k}>{l}</option>)}{!!c.ramp?.length && <option value="own" hidden>Custom</option>}</select></label>
    {!!c.ramp?.length && <><svg ref={box} viewBox={`0 0 ${W} ${H}`} onPointerMove={move} onPointerUp={drop} onPointerCancel={() => { setDrag(-1); setPts(from(c.ramp)) }}>
      <line x1="0" x2={W} y1={y(mean)} y2={y(mean)} /><path d={line} />
      {pts.map((v, i) => <circle key={i} cx={Math.max(5, Math.min(W - 5, (i / (n - 1)) * W))} cy={y(v)} r={drag === i ? 7 : 5} onPointerDown={(e) => { box.current!.setPointerCapture(e.pointerId); setDrag(i) }}><title>{((v / mean) * c.speed).toFixed(2)}x</title></circle>)}
    </svg><p className="note">{drag >= 0 ? `${((pts[drag] / mean) * c.speed).toFixed(2)}x here` : 'Up is faster, down is slower. The clip keeps its length.'}</p></>}
  </div>
}
function Speed({ clips }: { clips: Clip[] }) {
  const v = clips[0].speed
  return <><label className="pick"><span>Speed</span><select value={v} onChange={(e) => edit([{ op: 'clip.speed', ids: clips.map((c) => c.id), value: +e.target.value, ripple: true }])}>{[...new Set([0.25, 0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4, 8, v])].sort((a, b) => a - b).map((s) => <option key={s} value={s}>{+s.toFixed(2)}x</option>)}</select></label>{!clips[0].reverse && <Curve c={clips[0]} ids={clips.map((c) => c.id)} />}</>
}

export const SHAPES: [string, number, number][] = [['Wide 16:9', 1920, 1080], ['Tall 9:16', 1080, 1920], ['Square 1:1', 1080, 1080], ['Portrait 4:5', 1080, 1350], ['Wide 4K', 3840, 2160]]
/** Changes the shape. Pictures that filled the old one fill the new one too, instead of shrinking to a strip. */
async function reshape(p: Project, w: number, h: number) {
  const same = (a: number, b: number) => Math.abs(a / b - 1) < 0.02
  const ids = same(w / h, p.width / p.height) ? [] : p.tracks.filter((t) => t.kind === 'video' && !t.locked).flatMap((t) => t.clips).filter((c) => {
    const m = findMedia(p, c.mediaId)
    return m?.width && m.height && c.fit === 'contain' && c.scale === 1 && !c.x && !c.y && !c.keys.scale && !c.keys.x && !c.keys.y && same(m.width / m.height, p.width / p.height)
  }).map((c) => c.id)
  const ok = await edit([{ op: 'project.set', set: { width: w, height: h } }, ...(ids.length ? [{ op: 'clip.set', ids, set: { fit: 'cover' } } as Op] : [])], 'Change shape')
  if (ok && ids.length) toast('The sides were cropped so your clips fill the new shape.', 'info', { label: 'Show all of it', run: () => edit([{ op: 'clip.set', ids, set: { fit: 'contain' } }], 'Show all of it') })
}

function ProjectPanel() {
  const p = useS((s) => s.project)!, history = useS((s) => s.history), adv = useS((s) => s.settings.advanced)
  return (
    <div className="scroll">
      <Started />
      <p className="note">Select a clip to change it.</p>
      <Section title="Project">
        <label className="pick"><span>Name</span><input defaultValue={p.name} key={p.name} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter') e.currentTarget.blur() }} onBlur={(e) => e.target.value.trim() && e.target.value !== p.name && edit([{ op: 'project.set', set: { name: e.target.value.trim() } }])} /></label>
        <label className="pick"><span>Shape</span><select value={`${p.width}x${p.height}`} onChange={(e) => { const [w, h] = e.target.value.split('x').map(Number); reshape(p, w, h) }}>
          {!SHAPES.some(([, w, h]) => w === p.width && h === p.height) && <option value={`${p.width}x${p.height}`}>{p.width} by {p.height}</option>}{SHAPES.map(([n, w, h]) => <option key={n} value={`${w}x${h}`}>{n}</option>)}</select></label>
        {adv && <label className="pick"><span>Frames a second</span><select value={p.fps} onChange={(e) => edit([{ op: 'project.set', set: { fps: +e.target.value } }], 'Change frame rate')}>{[...new Set([24, 25, 30, 50, 60, p.fps])].sort((a, b) => a - b).map((f) => <option key={f}>{f}</option>)}</select></label>}
      </Section>
      <Section title="History">
        <ol className="hist">{[...history].reverse().slice(0, 60).map((h) => <li key={h.id} className={(h.undone ? 'undone ' : '') + (h.actor.name === 'you' ? '' : 'agent')}><span>{h.actor.name === 'you' ? 'You' : agentName(h.actor.name)}</span>{h.label}</li>)}</ol>
        {!history.length && <p className="note">Your edits, and the agent's, are listed here.</p>}
      </Section>
    </div>
  )
}

function Agent() {
  const { tasks, sel, range, settings, agents, project } = useS()
  const [v, setV] = useState('')
  const [use, setUse] = useState(true)
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => { const e = list.current; if (e) e.scrollTop = e.scrollHeight }, [tasks.length])
  const picked = use && (range || sel.length > 0)
  const scope: Scope = picked ? (range ? { from: range.from, to: range.to, at: clock.t } : { clips: sel, at: clock.t }) : { at: clock.t }
  const send = async () => { if (v.trim() && (await ask(v, scope))) setV('') }
  const other = settings.agent === 'claude' ? 'codex' : 'claude'
  const swap = async () => { const r = await attempt(call('/api/settings', { ...settings, agent: other })); if (r) set({ settings: r.settings, agents: r.agents }) }
  return (
    <div className="agentpane">
      <div className="scroll" ref={list}>
        {!tasks.length && <div className="agentempty">
          <p><b>Ask for a first cut, a title, or a fix.</b> Keep editing while {agentName(settings.agent)} works. Its changes appear on the timeline as they happen, and you can take them back without losing yours.</p>
          {(project!.media.length ? ['Make a 30 second highlight from everything I imported', 'Remove the silences', 'Turn this into a vertical short'] : ['How do I start?']).map((i) => <button key={i} onClick={() => setV(i)}>{i}</button>)}
        </div>}
        {tasks.map((t) => <TaskCard key={t.id} t={t} />)}
      </div>
      <div className="compose">
        {(range || sel.length > 0) && <button className="scope" aria-pressed={!!use} onClick={() => setUse(!use)} title={use ? 'Click to ask about the whole video instead' : 'Click to ask about the selection'}>{use ? (range ? `About ${(range.to - range.from).toFixed(1)}s of the timeline` : `About ${sel.length === 1 ? findClip(project, sel[0])?.clip.name : `${sel.length} clips`}`) : 'About the whole video'}{use && <X />}</button>}
        <textarea rows={2} value={v} data-compose placeholder={`Ask ${agentName(settings.agent)} to change the video`} onChange={(e) => setV(e.target.value)} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); send() } if (e.key === 'Escape') e.currentTarget.blur() }} />
        <div><button onClick={swap} title={`Switch to ${agentName(other)}`}>{agentName(settings.agent)}{!agents[settings.agent] && ' (not installed)'} <ChevronDown /></button><button className="go" disabled={!v.trim()} onClick={send} aria-label="Send"><ArrowUp /></button></div>
      </div>
    </div>
  )
}

const SIGNIN = /log ?in|sign ?in|authenticat|unauthorized|api key|\b401\b/i
function TaskCard({ t }: { t: Task }) {
  const history = useS((s) => s.history), dir = useS((s) => s.dir), adv = useS((s) => s.settings.advanced)
  const [v, setV] = useState('')
  const [steps, setSteps] = useState(false)
  const mine = history.filter((h) => h.actor.task === t.id), on = mine.filter((h) => !h.undone).length
  const run = t.status === 'running'
  const dos = t.log.filter((l) => l.kind === 'do').length
  const copy = async () => {
    const q = `'${dir.replaceAll("'", `'\\''`)}'`
    const cmd = `cd ${q} && ${t.agent === 'claude' ? `claude --resume ${t.resume}` : `codex resume ${t.resume}`}`
    try { await navigator.clipboard.writeText(cmd); toast('Copied. Paste it in a terminal to carry on there, with this window still updating.') } catch { toast(cmd) }
  }
  return (
    <article className={'task ' + t.status}>
      {t.log.filter((l) => steps || l.kind !== 'do').map((l, i) => <p key={i} className={'l-' + l.kind}>{l.text}</p>)}
      {run && <div className="now"><i />{t.now || 'Starting'}<button onClick={() => stopTask(t.id)}><Square /> Stop</button></div>}
      <div className="tfoot">
        {dos > 0 && <button onClick={() => setSteps(!steps)}>{steps ? 'Hide steps' : `${dos} ${dos === 1 ? 'step' : 'steps'}`}</button>}
        {on > 0 && <button onClick={() => undoTask(t.id, false)} title="Take back only this request. Your own edits stay"><Undo2 /> Undo {on === 1 ? 'its change' : `its ${on} changes`}</button>}
        {!run && mine.length > 0 && on === 0 && <button onClick={() => undoTask(t.id, true)}><RotateCcw /> Put back</button>}
        {t.status === 'failed' && SIGNIN.test(t.log.at(-1)?.text ?? '') && <button onClick={() => set({ dialog: 'settings' })}>Fix the sign-in</button>}
        {!run && adv && t.resume && <button onClick={copy} title="Copy a command that continues this conversation in a terminal"><Terminal /> Terminal</button>}
      </div>
      {!run && <input value={v} placeholder="Reply to continue" aria-label="Reply" onChange={(e) => setV(e.target.value)} onKeyDown={async (e) => { e.stopPropagation(); if (e.key === 'Enter' && v.trim() && (await ask(v, { at: clock.t }, t.id))) setV('') }} />}
    </article>
  )
}
