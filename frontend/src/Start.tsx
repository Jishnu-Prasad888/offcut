import { Check, Download, FolderPlus, ListVideo, Sparkles, X } from 'lucide-react'
import { agentName, ask, attempt, call, edit, length, saveSettings, set, setUpTool, useS } from './store'
import { pickFiles } from './Left'
import type { Op } from './types'

export const FIRST_CUT = 'Look at all the media, choose the best parts and build a well paced first cut on the timeline with a title, transitions where they help, and music lowered under speech if there is music.'
export const firstCut = () => ask(FIRST_CUT, { at: 0 }).then((ok) => { if (ok) set({ right: 'agent' }) })

/** Every picture one after another, with the first piece of music underneath. No agent needed. */
export function inOrder() {
  const p = useS.getState().project!
  const pics = p.media.filter((m) => m.kind !== 'audio'), music = p.media.find((m) => m.kind === 'audio')
  const ops: Op[] = pics.map((m) => ({ op: 'clip.add', media: m.id }))
  if (music) {
    const total = pics.reduce((n, m) => n + (m.kind === 'image' ? 5 : m.duration), 0)
    const long = total ? Math.min(total, music.duration) : music.duration
    ops.push({ op: 'clip.add', media: music.id, at: 0, in: 0, out: long, mode: 'free', ...(total ? { set: { fadeOut: Math.min(1.5, long / 2) } } : {}) })
  }
  return edit(ops, 'Put everything in order')
}

/** Fills the empty preview with the one thing to do next. */
export function NextStep() {
  const p = useS((s) => s.project)!, agent = useS((s) => s.settings.agent), agents = useS((s) => s.agents), busy = useS((s) => s.tasks.some((t) => t.status === 'running'))
  const name = agentName(agent), n = p.media.length
  if (busy) return <div className="next"><Sparkles className="ai" /><h3>{name} is working on it</h3><p>Clips will appear on the timeline below. You can watch, or start editing them.</p></div>
  if (!n) return <div className="next"><h3>Start with your files</h3><p>Drop videos, photos and music here, or choose them.</p><div><button className="go big" onClick={pickFiles}><FolderPlus /> Import</button></div></div>
  return <div className="next">
    <h3>{n === 1 ? 'Your file is in' : `Your ${n} files are in`}</h3>
    <p>{agents[agent] ? `${name} can watch them and make a first version for you to change.` : 'Put them on the timeline and start shaping your video.'}</p>
    <div>
      {agents[agent] && <button className="go ai big" onClick={firstCut}><Sparkles /> Make a first cut</button>}
      <button className={agents[agent] ? 'big quiet' : 'go big'} onClick={inOrder}><ListVideo /> Put them in order</button>
    </div>
    {!agents[agent] && <button className="link" onClick={() => set({ dialog: 'settings' })}>Set up an AI helper</button>}
  </div>
}

/** A short list that ticks itself off, shown until it is finished or closed. */
export function Started() {
  const s = useS(), p = s.project!
  if (s.settings.started) return null
  const steps: [string, string, boolean, () => void][] = [
    ['Import your files', 'Videos, photos and music', p.media.length > 0, pickFiles],
    ['Put them on the timeline', 'Drag them down, or let a button do it', length(p) > 0, () => { if (p.media.length) inOrder(); else pickFiles() }],
    ['Ask for a change', 'Click a clip and say what you want', s.tasks.length > 0, () => {
      const c = p.tracks.flatMap((t) => t.clips)[0]
      if (!s.agents[s.settings.agent]) set({ dialog: 'settings' })
      else if (c) { set({ sel: [c.id], range: null, askOff: '' }); setTimeout(() => document.querySelector<HTMLElement>('[data-ask]')?.focus(), 50) } else set({ right: 'agent' })
    }],
    ['Save your video', 'Export makes a file you can share', s.exports.some((x) => x.status === 'done'), () => set({ dialog: 'export' })],
  ]
  const next = steps.findIndex((x) => !x[2])
  const close = () => saveSettings({ started: true })
  return <section className="started">
    <header><b>{next < 0 ? 'That is all there is to it' : 'Getting started'}</b><button aria-label="Close" title="Close this list" onClick={close}><X /></button></header>
    <ol>{steps.map(([t, d, done, run], i) => <li key={t} className={done ? 'done' : i === next ? 'now' : ''}><button disabled={done} onClick={run}><i>{done ? <Check /> : i + 1}</i><span><b>{t}</b>{!done && <em>{d}</em>}</span></button></li>)}</ol>
  </section>
}

/** One downloadable part, with its button or progress. */
export function ToolRow({ id, name, about }: { id: string; name: string; about: string }) {
  const t = useS((s) => s.tools.find((x) => x.id === id))
  if (!t) return null
  return <div className="toolrow">
    <div><b>{name}</b><span>{t.error && !t.ready ? t.error : about}</span>{t.busy && <progress value={t.progress} max={1} aria-label={`Downloading ${name}`} />}</div>
    {t.ready ? <span className="ok"><Check /> Ready</span> : t.busy ? <span className="ok dim">{t.progress > 0.95 ? 'Unpacking' : `${Math.round(t.progress * 100)}%`}</span>
      : t.available ? <button className="go" onClick={() => setUpTool(id)}><Download /> Get it ({Math.round(t.size / 1e6)} MB)</button> : <span className="ok dim">See the README</span>}
  </div>
}
export const makeSample = (root: string) => attempt(call('/api/project/sample', { root }))
