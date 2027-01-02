import { create } from 'zustand'
import type { Pick } from './Picker'
import type { Tool, Template, Assets, Clip, Entry, Export, Font, Media, Op, Preset, Project, Region, Scope, Settings, Task, Track, Update } from './types'

declare global { interface Window { OFFCUT?: { url: string; token: string; native: boolean } } }
export const conn = window.OFFCUT ?? { url: 'http://127.0.0.1:7777', token: 'dev', native: false }

export type Toast = { id: number; text: string; kind: 'info' | 'error'; action?: { label: string; run: () => void } }
type State = {
  ready: boolean; open: boolean; dir: string; project: Project | null; rev: number; history: Entry[]
  assets: Record<string, Assets>; tasks: Task[]; exports: Export[]; settings: Settings; agents: Record<string, boolean>
  graphics: Template[]; widths: Record<string, Record<string, number>>; process: { id: string; kind: string; progress: number } | null; recording: boolean
  fonts: Font[]; presets: Preset[]; recents: { dir: string; name: string; time: string }[]; home: string; ffmpeg: boolean; online: boolean
  sel: string[]; range: { from: number; to: number } | null; region: Region | null
  live: Record<string, Partial<Clip>>
  pps: number; tool: 'select' | 'cut' | 'time' | 'point'; ripple: boolean; snap: boolean
  source: string | null; right: 'edit' | 'agent'; dialog: null | 'export' | 'settings' | 'keys'; touched: Record<string, number>; askOff: string
  toasts: Toast[]; theme: 'light' | 'dark'; tools: Tool[]; picker: Pick | null; unsaved: string
}
export const useS = create<State>(() => ({
  ready: false, open: false, dir: '', project: null, rev: 0, history: [], assets: {}, tasks: [], exports: [],
  settings: { agent: 'claude', claudePath: '', codexPath: '', claudeModel: '', codexModel: '', allowShell: false, proxyUrl: '', proxyKey: '', theme: '', advanced: false, started: false, recents: [] },
  agents: {}, graphics: [], widths: {}, process: null, recording: false, fonts: [], presets: [], recents: [], home: '', ffmpeg: true, online: true,
  sel: [], range: null, region: null, live: {}, pps: 60, tool: 'select', ripple: false, snap: true,
  source: null, right: 'edit', dialog: null, touched: {}, askOff: '', toasts: [], theme: 'dark', tools: [], picker: null, unsaved: '',
}))
export const set = useS.setState
export const get = useS.getState

const system = matchMedia('(prefers-color-scheme: light)')
/** Follows the desktop until the user picks one. */
export function applyTheme() {
  const t = get().settings.theme
  const theme = t === 'light' || t === 'dark' ? t : system.matches ? 'light' : 'dark'
  document.documentElement.dataset.theme = theme
  set({ theme })
}
system.addEventListener('change', applyTheme)
export async function flipTheme() {
  await saveSettings({ theme: get().theme === 'dark' ? 'light' : 'dark' })
}
/** Changes some settings at once, on screen first. */
export async function saveSettings(patch: Partial<Settings>) {
  const s = { ...get().settings, ...patch }
  set({ settings: s, ...(patch.advanced === false ? { ripple: false } : {}) }); applyTheme()
  const r = await attempt(call('/api/settings', s))
  if (r) set({ agents: r.agents })
}
/** Downloads ffmpeg or the captions kit. True once it can be used. */
export async function setUpTool(id: string) {
  const r = await attempt(call<{ tools: Tool[]; ffmpeg: boolean }>('/api/tools/install', { id }))
  if (r) set({ tools: r.tools, ffmpeg: r.ffmpeg })
  return !!r
}

let toastId = 0
export function toast(text: string, kind: Toast['kind'] = 'info', action?: Toast['action']) {
  const id = ++toastId
  set((s) => ({ toasts: [...s.toasts.filter((t) => t.text !== text).slice(-3), { id, text, kind, action }] }))
  setTimeout(() => dismiss(id), action ? 10000 : 5000)
}
export const dismiss = (id: number) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) }))

export async function call<T = any>(path: string, body?: unknown): Promise<T> {
  const r = await fetch(conn.url + path, { method: body === undefined ? 'GET' : 'POST', headers: { Authorization: 'Bearer ' + conn.token, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) }, body: body === undefined ? undefined : JSON.stringify(body) })
  const j = await r.json()
  if (!r.ok) throw new Error(j.error ?? 'Something went wrong')
  return j
}
/** Runs a request and shows any problem to the user. */
export async function attempt<T>(p: Promise<T>): Promise<T | undefined> {
  try { return await p } catch (e) { toast(e instanceof TypeError ? 'Lost contact with Offcut. Restart the app if this keeps happening.' : (e as Error).message, 'error') }
}

/** Applies edits as one undo step, and resolves once the new edit is on screen. */
export async function edit(ops: Op[], label = ''): Promise<string[][] | undefined> {
  const r = await attempt(call<{ rev: number; created: string[][] }>('/api/ops', { label, ops }))
  if (r) await reached(r.rev)
  return r?.created
}
const reached = (rev: number) => new Promise<void>((ok) => {
  if (get().rev >= rev) return ok()
  const un = useS.subscribe((s) => { if (s.rev >= rev) { un(); ok() } })
  setTimeout(() => { un(); ok() }, 1500)
})
export async function undo(redo = false) {
  const r = await attempt(call<{ label: string; kept: number }>('/api/undo', { redo }))
  if (r) toast(`${redo ? 'Redone' : 'Undone'}: ${r.label}${r.kept ? '. Newer changes were kept' : ''}`)
}
export async function undoTask(task: string, redo: boolean) {
  const r = await attempt(call<{ count: number; kept: number }>('/api/undo', { task, redo }))
  if (r) toast(`${redo ? 'Put back' : 'Took back'} ${r.count} ${r.count === 1 ? 'change' : 'changes'}${r.kept ? '. Your newer edits were kept' : ''}`)
}
export async function ask(prompt: string, scope: Scope, parent = '') {
  const t = await attempt(call<Task>('/api/ask', { prompt, scope, parent, agent: get().settings.agent }))
  if (t) { putTask(t); return true }
  return false
}
export const agentName = (a: string) => (a === 'codex' ? 'Codex' : a === 'claude' ? 'Claude' : a === 'cli' ? 'Command line' : a)

function putTask(t: Task) {
  const old = get().tasks.find((x) => x.id === t.id)
  set((s) => ({ tasks: old ? s.tasks.map((x) => (x.id === t.id ? t : x)) : [...s.tasks, t] }))
  if (old?.status === 'running' && t.status !== 'running') {
    const last = t.log.at(-1)
    if (t.status === 'failed') toast(`${agentName(t.agent)} could not finish. ${(last?.text ?? '').slice(-180)}`, 'error', { label: 'Open', run: () => set({ right: 'agent' }) })
    else if (t.status === 'done') toast(last?.kind === 'say' ? last.text.split('\n')[0].slice(0, 160) : `${agentName(t.agent)} finished`, 'info', get().history.some((h) => h.actor.task === t.id && !h.undone) ? { label: 'Undo', run: () => undoTask(t.id, false) } : undefined)
  }
}
function applyUpdate(u: Update) {
  const s = get()
  if (u.rev < s.rev) return
  const hist = u.history ?? []
  const ids = new Set(u.project.tracks.flatMap((t) => t.clips.map((c) => c.id)))
  const touched = { ...s.touched }
  const now = Date.now()
  for (const h of hist) if (h.rev > s.rev && s.rev > 0 && h.actor.name !== 'you') for (const c of h.clips ?? []) touched[c] = now
  for (const k in touched) if (now - touched[k] > 4000) delete touched[k]
  set({ project: u.project, rev: u.rev, history: hist, sel: s.sel.filter((x) => ids.has(x)), touched })
}
export async function load() {
  const j = await attempt(call('/api/state'))
  if (!j) { set({ online: false }); setTimeout(load, 1500); return }
  const base = { ready: true, online: true, settings: j.settings, agents: j.agents, graphics: j.graphics, widths: j.widths, fonts: j.fonts, presets: j.presets, recents: j.recents ?? [], home: j.home, ffmpeg: j.ffmpeg, tools: j.tools ?? [] }
  set({ settings: j.settings }); applyTheme()
  if (!j.open) { set({ ...base, open: false, project: null, rev: 0, dir: '', dialog: null, unsaved: '' }); return }
  const other = get().dir !== j.dir
  set({ ...base, open: true, dir: j.dir, assets: Object.fromEntries(j.assets.map((a: Assets) => [a.media, a])), tasks: j.tasks, exports: j.exports, rev: 0, ...(other ? { sel: [], range: null, source: null, live: {} } : {}) })
  applyUpdate(j.update)
}
export function connect() {
  const es = new EventSource(`${conn.url}/api/events?token=${conn.token}`)
  es.onopen = () => load() // also catches up after a dropped connection
  es.onerror = () => { set({ online: false }); if (es.readyState === 2) setTimeout(connect, 1000) }
  es.onmessage = (m) => {
    const e = JSON.parse(m.data)
    if (e.type === 'project') applyUpdate(e.data)
    else if (e.type === 'assets') set((s) => ({ assets: { ...s.assets, [e.data.media]: e.data } }))
    else if (e.type === 'task') putTask(e.data)
    else if (e.type === 'export') set((s) => ({ exports: s.exports.some((x) => x.id === e.data.id) ? s.exports.map((x) => (x.id === e.data.id ? e.data : x)) : [...s.exports, e.data] }))
    else if (e.type === 'process') set({ process: e.data.done ? null : e.data })
    else if (e.type === 'tool') set((s) => ({ tools: s.tools.map((t) => (t.id === e.data.id ? e.data : t)) }))
    else if (e.type === 'saved') {
      if (e.data.error) toast('Your latest changes could not be saved. Check that the disk is not full.', 'error')
      else if (get().unsaved) toast('Saved again')
      set({ unsaved: e.data.error })
    }
    else if (e.type === 'opened') load()
    else if (e.type === 'dropped') importPaths(e.data)
  }
}

export async function importPaths(paths: string[]) {
  if (!paths?.length) return
  if (!get().open) return toast('Open or create a project first', 'error')
  const r = await attempt(call<{ ids: string[]; skipped: string[] }>('/api/import', { paths }))
  if (r?.skipped?.length) toast('Skipped: ' + r.skipped.join('; '), 'error')
  return r?.ids
}

export const mediaUrl = (id: string, what: string) => `${conn.url}/media/${id}/${what}?token=${conn.token}&k=${get().assets[id]?.key ?? ''}`
export const findClip = (p: Project | null, id: string): { track: Track; clip: Clip } | undefined => {
  for (const track of p?.tracks ?? []) { const clip = track.clips.find((c) => c.id === id); if (clip) return { track, clip } }
}
export const findMedia = (p: Project | null, id?: string): Media | undefined => p?.media.find((m) => m.id === id)
export const length = (p: Project | null) => Math.max(0, ...(p?.tracks.flatMap((t) => t.clips.map((c) => c.start + c.duration)) ?? []))
/** A clip with any slider or drag that is still in progress applied. */
export const eff = (c: Clip, live = get().live[c.id]): Clip => live ? { ...c, ...live, color: { ...c.color, ...live.color }, text: c.text ? { ...c.text, ...live.text } : undefined, transition: { ...c.transition, ...live.transition }, crop: { ...c.crop, ...live.crop }, mask: { ...c.mask, ...live.mask }, key: { ...c.key, ...live.key }, keys: { ...c.keys, ...live.keys }, graphic: c.graphic ? { ...c.graphic, ...live.graphic, values: { ...c.graphic.values, ...live.graphic?.values } } : undefined } : c
export const setLive = (id: string, patch: Partial<Clip>) => set((s) => {
  const old: any = { ...s.live[id] }
  for (const [k, v] of Object.entries(patch)) old[k] = v && typeof v === 'object' && !Array.isArray(v) ? { ...old[k], ...(v as object) } : v
  return { live: { ...s.live, [id]: old } }
})
export const smart = (what: string, body: object = {}) => attempt(call('/api/smart', { what, ...body }))
export const clearLive = (id: string) => set((s) => { const l = { ...s.live }; delete l[id]; return { live: l } })

export const fmt = (t: number, fps = 30) => {
  const f = Math.round(t * fps), r = Math.round(fps)
  const s = Math.floor(f / r)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${s >= 3600 ? Math.floor(s / 3600) + ':' : ''}${p(Math.floor(s / 60) % 60)}:${p(s % 60)}:${p(f % r)}`
}
export const short = (t: number) => (t < 60 ? `${t.toFixed(1)}s` : `${Math.floor(t / 60)}:${String(Math.floor(t % 60)).padStart(2, '0')}`)
/** What the app is still doing to a file, in a few words, or undefined once it is ready. */
export function preparing(a?: Assets): { text: string; short: string; value?: number; bad?: boolean } | undefined {
  if (!a || a.missing) return
  const pc = `${Math.floor(a.progress * 100)}%`
  if (a.copying === 'running') return { text: `Getting ready ${pc}`, short: pc, value: a.progress }
  if (a.copying === 'waiting') return { text: 'Waiting for another file', short: 'Waiting' }
  if (a.drawing) return { text: 'Making the pictures', short: 'Pictures' }
  if (a.listening) return { text: 'Reading the sound', short: 'Sound' }
  if (a.error && !a.proxy) return /no space left/i.test(a.error) ? { text: 'No preview copy: the disk is full', short: 'Disk full', bad: true } : { text: 'Could not make a preview copy', short: 'No preview copy', bad: true }
}
export const about = (p: { text: string; bad?: boolean }) => `${p.text}. ${p.bad ? 'You can still edit it, but playing may be slow or blank. To try again, close and open the project.' : 'Offcut is making a quick copy to preview. You can already cut and move it.'}`
/** The given clips and everything grouped with them. */
export function withGroup(p: Project, ids: string[]) {
  const all = p.tracks.flatMap((t) => t.clips), gs = new Set(all.filter((c) => c.group && ids.includes(c.id)).map((c) => c.group))
  return [...ids, ...all.filter((c) => c.group && gs.has(c.group) && !ids.includes(c.id)).map((c) => c.id)]
}
/** The clip that plays the sound of a picture whose sound is on its own track. */
export const soundOf = (p: Project, c: Clip) => c.group && c.muted ? p.tracks.filter((t) => t.kind === 'audio').flatMap((t) => t.clips).find((k) => k.group === c.group && k.start === c.start) : undefined
/** Of clips just made, the ones to select: one of each group, on the same kind of track as before. */
export function fresh(ids: string[], kind: 'video' | 'audio' = 'video') {
  const seen = new Set<string>(), hits = ids.map((id) => findClip(get().project!, id)).filter((x) => !!x)
  return hits.sort((a, b) => +(b.track.kind === kind) - +(a.track.kind === kind)).filter((h) => !h.clip.group || !seen.has(h.clip.group) && seen.add(h.clip.group)).map((h) => h.clip.id)
}
