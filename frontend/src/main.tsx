import { Component, useEffect, useState, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { House, Moon, Sun, Keyboard, Redo2, Settings as Cog, Share, Undo2, X } from 'lucide-react'
import '@fontsource/hanken-grotesk/400.css'
import '@fontsource/hanken-grotesk/500.css'
import '@fontsource/hanken-grotesk/700.css'
import './style.css'
import { clock, seek, toggle } from './clock'
import { attempt, call, connect, conn, dismiss, edit, findClip, flipTheme, fresh, get, length, saveSettings, set, undo, useS } from './store'
import { FontFaces, Monitor } from './Monitor'
import { group, removeSel, splitHere, Timeline } from './Timeline'
import { Left } from './Left'
import { Right } from './Right'
import { ExportDialog, KeysDialog, SettingsDialog } from './Dialogs'
import { Welcome } from './Welcome'
import { Picker } from './Picker'

// The native runtime enables file drops from the desktop. It only exists in the app window.
if (conn.native) import('@wailsio/runtime')

function keys(e: KeyboardEvent) {
  const s = get(), p = s.project
  const el = e.target as HTMLElement
  if (!p || s.dialog || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName) && (el as HTMLInputElement).type !== 'range' && (el as HTMLInputElement).type !== 'checkbox') return
  const mod = e.ctrlKey || e.metaKey, k = e.key.toLowerCase(), f = 1 / p.fps
  const run: Record<string, () => void> = mod ? {
    z: () => undo(e.shiftKey), y: () => undo(true), a: () => set({ sel: p.tracks.flatMap((t) => t.clips.map((c) => c.id)), range: null, askOff: '' }),
    d: () => s.sel.length && edit([{ op: 'clip.duplicate', ids: s.sel }]).then((r) => r && set({ sel: fresh(r[0], findClip(p, s.sel[0])?.track.kind) })), g: () => group(!e.shiftKey), e: () => set({ dialog: 'export' }),
  } : {
    ' ': () => toggle(), s: splitHere, delete: () => removeSel(e.shiftKey), backspace: () => removeSel(e.shiftKey),
    arrowleft: () => seek(clock.t - (e.shiftKey ? 1 : f)), arrowright: () => seek(clock.t + (e.shiftKey ? 1 : f)), home: () => seek(0), end: () => seek(length(p)),
    i: () => set({ range: { from: clock.t, to: Math.max(clock.t + 0.5, s.range?.to ?? length(p)) }, sel: [], askOff: '' }), o: () => clock.t > 0 && set({ range: { from: Math.min(s.range?.from ?? 0, clock.t - f), to: clock.t }, sel: [], askOff: '' }),
    v: () => set({ tool: 'select' }), c: () => set({ tool: 'cut' }), t: () => set({ tool: 'time' }), p: () => set({ tool: 'point' }),
    m: () => edit([{ op: 'marker.add', at: clock.t }]), '+': () => zoom(1.4), '=': () => zoom(1.4), '-': () => zoom(1 / 1.4), z: () => e.shiftKey && zoom(0),
    escape: () => set({ sel: [], range: null, region: null, tool: 'select', source: null }),
    '/': () => { set({ askOff: '' }); setTimeout(() => { const b = document.querySelector<HTMLElement>('[data-ask]'); if (b) b.focus(); else { set({ right: 'agent' }); setTimeout(() => document.querySelector<HTMLElement>('[data-compose]')?.focus()) } }) },
  }
  if (run[k]) { e.preventDefault(); if (el.tagName === 'BUTTON') el.blur(); run[k]() }
}
const zoom = (d: number) => window.dispatchEvent(new CustomEvent('tl-zoom', { detail: d }))

function Split({ dir, onDrag }: { dir: 'x' | 'y'; onDrag: (d: number) => void }) {
  return <div className={'split ' + dir} onPointerDown={(e) => {
    e.preventDefault()
    let last = dir === 'x' ? e.clientX : e.clientY
    const mv = (ev: PointerEvent) => { const n = dir === 'x' ? ev.clientX : ev.clientY; onDrag(n - last); last = n }
    const up = () => { window.removeEventListener('pointermove', mv); window.removeEventListener('pointerup', up) }
    window.addEventListener('pointermove', mv); window.addEventListener('pointerup', up)
  }} />
}

/** Keeps a fault in one panel from taking the others down. */
class Guard extends Component<{ children: ReactNode }, { err?: string }> {
  state: { err?: string } = {}
  static getDerivedStateFromError(e: Error) { return { err: e.message } }
  render() { return this.state.err ? <div className="panel"><div className="broken"><b>This part stopped working</b><p className="note">Your edit is saved. {this.state.err}</p><button className="go" onClick={() => this.setState({ err: undefined })}>Try again</button></div></div> : this.props.children }
}

function Editor() {
  const p = useS((s) => s.project)!, dialog = useS((s) => s.dialog), online = useS((s) => s.online), unsaved = useS((s) => s.unsaved)
  const busy = useS((s) => s.exports.find((x) => x.status === 'running'))
  const [l, setL] = useState(318), [r, setR] = useState(312), [h, setH] = useState(() => Math.round(Math.min(340, window.innerHeight * 0.4)))
  const lim = (v: number, a: number, b: number) => Math.max(a, Math.min(b, v))
  useEffect(() => { window.addEventListener('keydown', keys); return () => window.removeEventListener('keydown', keys) }, [])
  return (
    <div className="editor" style={{ gridTemplateColumns: `${l}px 0 minmax(0,1fr) 0 ${r}px`, gridTemplateRows: `44px minmax(0,1fr) 0 ${h}px` }}>
      <header className="top">
        <button title="All projects" aria-label="All projects" onClick={() => { toggle(false); attempt(call('/api/project/close', {})) }}><House /></button>
        <b className="pname">{p.name}</b>
        <button title="Undo your last edit (Ctrl+Z)" aria-label="Undo" onClick={() => undo()}><Undo2 /></button>
        <button title="Redo (Ctrl+Shift+Z)" aria-label="Redo" onClick={() => undo(true)}><Redo2 /></button>
        {!online ? <span className="off">Reconnecting</span> : unsaved && <span className="off" title={unsaved}>Not saved. Trying again</span>}
        <span className="grow" />
        <ModeButton />
        <ThemeButton />
        <button title="Keyboard shortcuts" aria-label="Keyboard shortcuts" onClick={() => set({ dialog: 'keys' })}><Keyboard /></button>
        <button title="Settings" aria-label="Settings" onClick={() => set({ dialog: 'settings' })}><Cog /></button>
        <button className="go" onClick={() => { toggle(false); set({ dialog: 'export' }) }}><Share /> {busy ? `Exporting ${Math.round(busy.progress * 100)}%` : 'Export'}</button>
      </header>
      <Guard><Left /></Guard><Split dir="x" onDrag={(d) => setL((v) => lim(v + d, 250, 560))} />
      <Guard><Monitor /></Guard><Split dir="x" onDrag={(d) => setR((v) => lim(v - d, 250, 520))} />
      <Guard><Right /></Guard><Split dir="y" onDrag={(d) => setH((v) => lim(v - d, 170, window.innerHeight - 280))} />
      <Guard><Timeline /></Guard>
      {dialog === 'export' && <ExportDialog />}{dialog === 'settings' && <SettingsDialog />}{dialog === 'keys' && <KeysDialog />}
    </div>
  )
}

/** Simple hides the controls most videos never need. Nothing is lost by switching. */
function ModeButton() {
  const adv = useS((s) => s.settings.advanced)
  return <div className="seg mode" role="radiogroup" aria-label="How many controls to show">{([[false, 'Simple'], [true, 'Advanced']] as const).map(([v, n]) => <button key={n} role="radio" aria-checked={adv === v} title={v ? 'Show every control' : 'Show the everyday controls'} onClick={() => saveSettings({ advanced: v })}>{n}</button>)}</div>
}

function ThemeButton() {
  const dark = useS((s) => s.theme) === 'dark'
  return <button title={dark ? 'Light appearance' : 'Dark appearance'} aria-label={dark ? 'Light appearance' : 'Dark appearance'} onClick={flipTheme}>{dark ? <Sun /> : <Moon />}</button>
}

function Toasts() {
  const ts = useS((s) => s.toasts)
  return <div className="toasts" role="status">{ts.map((t) => <div key={t.id} className={t.kind}><span>{t.text}</span>{t.action && <button onClick={() => { t.action!.run(); dismiss(t.id) }}>{t.action.label}</button>}<button aria-label="Dismiss" onClick={() => dismiss(t.id)}><X /></button></div>)}</div>
}

function App() {
  const ready = useS((s) => s.ready), open = useS((s) => s.open)
  useEffect(() => { connect() }, [])
  return <div className="app" data-file-drop-target><FontFaces />{!ready ? null : open ? <Editor /> : <Welcome />}<Picker /><Toasts /></div>
}
createRoot(document.getElementById('root')!).render(<App />)
