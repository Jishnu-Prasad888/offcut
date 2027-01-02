import { useEffect, useRef, useState } from 'react'
import { Check, Copy, X } from 'lucide-react'
import { clock } from './clock'
import { attempt, call, conn, get, length, set, short, toast, useS } from './store'
import { ToolRow } from './Start'
import type { Export, Settings } from './types'

function Dialog({ title, children }: { title: string; children: React.ReactNode }) {
  const d = useRef<HTMLDialogElement>(null)
  useEffect(() => { d.current!.showModal() }, [])
  return <dialog ref={d} onClose={() => set({ dialog: null })} onKeyDown={(e) => e.stopPropagation()} onPointerDown={(e) => { if (e.target === d.current) d.current!.close() }}><div className="dlg"><header><h2>{title}</h2><button aria-label="Close" onClick={() => d.current!.close()}><X /></button></header>{children}</div></dialog>
}

export function ExportDialog() {
  const { presets, project, range, exports } = useS()
  const [preset, setPreset] = useState('standard')
  const [part, setPart] = useState(!!range)
  const [out, setOut] = useState('')
  const [enc, setEnc] = useState('')
  const [encs, setEncs] = useState<string[]>([])
  const [id, setId] = useState('')
  const pr = presets.find((x) => x.id === preset)!
  const job = exports.find((x) => x.id === id)
  const dur = part && range ? range.to - range.from : length(project)
  useEffect(() => { attempt(call<{ path: string }>('/api/default-export', { ext: pr.ext })).then((r) => r && setOut(r.path)) }, [pr.ext])
  useEffect(() => { call<string[]>('/api/encoders').then(setEncs).catch(() => {}) }, [])
  const start = async () => { const r = await attempt(call<Export>('/api/export', { preset, out, encoder: pr.ext === 'mp4' ? enc : '', from: part && range ? range.from : 0, to: part && range ? range.to : 0 })); if (r) setId(r.id) }
  const browse = async () => { const r = await attempt(call<{ path: string }>('/api/native', { what: 'save', name: out.split('/').pop() })); if (r?.path) setOut(r.path) }
  const names: Record<string, string> = { h264_nvenc: 'NVIDIA', h264_vaapi: 'Graphics card (VAAPI)', h264_qsv: 'Intel Quick Sync', h264_videotoolbox: 'Apple' }
  return (
    <Dialog title="Export">
      {job ? <div className="exporting">
        {job.status === 'running' && <><progress value={job.progress} max={1} /><p>{job.step}, {Math.round(job.progress * 100)}%</p><p className="note">You can close this and keep editing. The export uses the edit as it was when you started.</p><button onClick={() => call('/api/export/stop', { id })}>Stop</button></>}
        {job.status === 'done' && <><h3>Your video is ready</h3><p className="path">{job.out}</p><p className="note">{short(job.stats!.seconds)} of video, {(job.stats!.bytes / 1e6).toFixed(1)} MB, made in {job.stats!.took.toFixed(1)}s{job.stats!.reused ? `. ${job.stats!.reused} of ${job.stats!.pieces} parts had not changed and were reused` : ''}.</p><button className="go" onClick={() => setId('')}>Export again</button></>}
        {(job.status === 'failed' || job.status === 'stopped') && <><h3>{job.status === 'failed' ? 'The export did not finish' : 'Export stopped'}</h3><p className="path">{job.error}</p><button className="go" onClick={() => setId('')}>Try again</button></>}
      </div> : <div className="export">
        <div className="presets" role="radiogroup" aria-label="Format">{presets.map((x) => <button key={x.id} role="radio" aria-checked={preset === x.id} onClick={() => setPreset(x.id)}><b>{x.name}</b><span>{x.about}</span></button>)}</div>
        <div className="exside">
          <img src={`${conn.url}/api/frame?t=${clock.t}&token=${conn.token}`} alt="Rendered frame at the playhead" />
          {range && <label className="check"><input type="checkbox" checked={part} onChange={(e) => setPart(e.target.checked)} />Only the selected {(range.to - range.from).toFixed(1)}s</label>}
          <label className="pick"><span>Save as</span><input value={out} onChange={(e) => setOut(e.target.value)} />{conn.native && <button onClick={browse}>Browse</button>}</label>
          {pr.ext === 'mp4' && encs.length > 0 && <label className="pick"><span>Made by</span><select value={enc} onChange={(e) => setEnc(e.target.value)}><option value="">Processor, best quality</option>{encs.map((e) => <option key={e} value={e}>{names[e] ?? e}, faster</option>)}</select></label>}
          <button className="go big" disabled={!dur || !out} onClick={start}>Export {short(dur)}</button>
        </div>
      </div>}
    </Dialog>
  )
}

/** Walks through the parts of the agent's setup that Offcut cannot do for you. */
function AgentSteps({ agent, state, check }: { agent: string; state: string; check: () => void }) {
  const win = navigator.userAgent.includes('Windows'), name = agent === 'claude' ? 'Claude Code' : 'Codex'
  const install = agent === 'codex' ? 'npm install -g @openai/codex' : win ? 'irm https://claude.ai/install.ps1 | iex' : 'curl -fsSL https://claude.ai/install.sh | bash'
  const login = agent === 'codex' ? 'codex login' : 'claude auth login'
  const Cmd = ({ c }: { c: string }) => <div className="cmd"><code>{c}</code><button onClick={() => navigator.clipboard.writeText(c).then(() => toast('Copied. Paste it in a terminal and press Enter.'), () => toast(c))}><Copy /> Copy</button></div>
  if (!state) return <p className="note">Checking {name}</p>
  if (state === 'in') return <p className="ok"><Check /> {name} is ready to help</p>
  if (state === 'unknown') return <p className="note">{name} is installed. If it does not answer, sign in with <code>{login}</code> in a terminal.</p>
  return <div className="steps">
    <p className="note">{state === 'missing' ? `${name} is a separate program, and needs an account with ${agent === 'claude' ? 'Anthropic' : 'OpenAI'}. Editing by hand and captions work without it.` : `${name} is installed but not signed in.`}</p>
    {state === 'missing' && <><b>1. Install it from a terminal{win && agent === 'claude' ? ' (PowerShell)' : ''}</b><Cmd c={install} /></>}
    <b>{state === 'missing' ? '2. Sign in' : 'Sign in from a terminal'}</b><Cmd c={login} />
    <button onClick={check}>Check again</button>
  </div>
}

export function SettingsDialog() {
  const init = useS((s) => s.settings), agents = useS((s) => s.agents)
  const [s, setS] = useState<Settings>(init)
  const [state, setState] = useState('')
  const check = async () => { setState(''); const r = await attempt(call<{ state: string }>('/api/agent/check', { agent: s.agent })); if (r) { setState(r.state); set({ agents: { ...get().agents, [s.agent]: r.state !== 'missing' } }) } }
  useEffect(() => { check() }, [s.agent])
  const T = ({ k, label, hint, type }: { k: keyof Settings; label: string; hint?: string; type?: string }) => <label className="field"><span>{label}</span><input type={type ?? 'text'} autoComplete="off" value={s[k] as string} placeholder={hint} onChange={(e) => setS({ ...s, [k]: e.target.value })} /></label>
  const save = async () => { const now = get().settings, r = await attempt(call('/api/settings', { ...s, theme: now.theme, advanced: now.advanced, started: now.started })); if (r) set({ settings: r.settings, agents: r.agents, dialog: null }) }
  return (
    <Dialog title="Settings">
      <div className="settings">
        <h3>On this computer</h3>
        <ToolRow id="ffmpeg" name="Video engine" about="ffmpeg, which reads and exports video" />
        <ToolRow id="captions" name="Captions" about="Turns speech into text. Works offline" />
        <ToolRow id="scenes" name="Scene renderer" about="Exports 3D and code-drawn scenes. Chrome and its relatives do too" />
        <h3>AI helper</h3>
        <div className="seg" role="radiogroup" aria-label="Agent">{(['claude', 'codex'] as const).map((a) => <button key={a} role="radio" aria-checked={s.agent === a} onClick={() => setS({ ...s, agent: a })}><b>{a === 'claude' ? 'Claude Code' : 'Codex'}</b><span>{agents[a] ? 'Installed' : 'Not found'}</span></button>)}</div>
        <AgentSteps agent={s.agent} state={state} check={check} />
        <details open={!!(s.proxyUrl || s.claudePath || s.codexPath || s.claudeModel || s.codexModel || s.allowShell)}><summary>More options</summary><div className="settings">
        {T({ k: s.agent === 'claude' ? 'claudePath' : 'codexPath', label: 'Program', hint: 'Found automatically' })}
        {T({ k: s.agent === 'claude' ? 'claudeModel' : 'codexModel', label: 'Model', hint: 'Its default' })}
        <label className="check"><input type="checkbox" checked={s.allowShell} onChange={(e) => setS({ ...s, allowShell: e.target.checked })} />Let Claude run any command, not only editing ones</label>
        <p className="note">Off, Claude can only edit this project and look at pictures. On, it can also download, convert and generate files on this computer. Codex always runs in its own sandbox, limited to the project folder, with network access.</p>
        <h3>Proxy</h3>
        {T({ k: 'proxyUrl', label: 'Address', hint: 'http://127.0.0.1:8317' })}
        {T({ k: 'proxyKey', label: 'Key', type: 'password' })}
        <p className="note">Leave empty to use the agent's own sign-in. Codex proxies usually need /v1 at the end.</p>
        </div></details>
        <button className="go big" onClick={save}>Save</button>
      </div>
    </Dialog>
  )
}

const KEYS: [string, string][] = [['Space', 'Play or pause'], ['Drag the bar', 'Move through the video. The picture follows'], ['/', 'Ask about the selection'], ['S', 'Split at the playhead'], ['Delete', 'Delete, leave the gap'], ['Shift Delete', 'Delete and close the gap'], ['Left, Right', 'One frame. With Shift, one second'], ['I, O', 'Start and end of a time selection'], ['V, C, T, P', 'Select, cut, select time, point at picture'], ['M', 'Add a marker'], ['Ctrl D', 'Duplicate'], ['Ctrl Z, Ctrl Shift Z', 'Undo and redo your own edits'], ['Ctrl G, Ctrl Shift G', 'Group and ungroup clips'], ['Ctrl wheel', 'Zoom the timeline where the mouse is'], ['Shift wheel', 'Move left and right along the timeline'], ['+, -', 'Zoom where the mouse is, or at the playhead'], ['Shift Z', 'Show the whole edit'], ['Ctrl E', 'Export'], ['Alt while dragging', 'Do not snap']]
export const KeysDialog = () => <Dialog title="Keyboard shortcuts"><dl className="keylist">{KEYS.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl></Dialog>
