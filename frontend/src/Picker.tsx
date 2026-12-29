import { useEffect, useRef, useState } from 'react'
import { ArrowUp, FileVideo, Film, Folder, X } from 'lucide-react'
import { attempt, call, conn, set, useS } from './store'

type Entry = { name: string; path: string; dir: boolean; project?: boolean; size?: number }
type List = { dir: string; up: string; entries: Entry[]; places: Entry[] }
export type Pick = { title: string; kind: 'files' | 'folder' | 'project' | 'lut'; done: (paths: string[]) => void }

const USABLE = /\.(mp4|mov|mkv|webm|avi|m4v|mts|mpg|3gp|mp3|wav|m4a|aac|flac|ogg|opus|png|jpe?g|webp|gif|bmp|tiff)$/i

/** Asks for files or a folder: the desktop's own chooser in the app window, ours in a browser. */
export async function choose(kind: Pick['kind'], title: string): Promise<string[]> {
  if (conn.native) {
    if (kind === 'files') return (await attempt(call<{ paths: string[] }>('/api/native', { what: 'files' })))?.paths ?? []
    const r = await attempt(call<{ path: string }>('/api/native', kind === 'lut' ? { what: 'lut' } : { what: 'folder', name: title }))
    return r?.path ? [r.path] : []
  }
  return new Promise((done) => set({ picker: { kind, title, done } }))
}

let last = '' // open where the user was before
export function Picker() {
  const pick = useS((s) => s.picker)
  return pick ? <Chooser key={pick.title} pick={pick} /> : null
}

function Chooser({ pick }: { pick: Pick }) {
  const d = useRef<HTMLDialogElement>(null)
  const [at, setAt] = useState<List | null>(null)
  const [sel, setSel] = useState<string[]>([])
  const sent = useRef(false)
  const go = async (dir: string) => { const r = await attempt(call<List>('/api/browse', { dir })); if (r) { last = r.dir; setAt(r); setSel([]) } else if (!at && dir) go('') }
  useEffect(() => { d.current!.showModal(); go(last) }, [])
  const finish = (paths: string[]) => { if (sent.current) return; sent.current = true; set({ picker: null }); pick.done(paths) }
  const wanted = (e: Entry) => e.dir || (pick.kind === 'files' ? USABLE.test(e.name) : pick.kind === 'lut' ? /\.cube$/i.test(e.name) : false)
  const list = at?.entries.filter(wanted) ?? []
  const many = pick.kind === 'files'
  const folder = pick.kind === 'folder' || pick.kind === 'project'
  const press = (e: Entry, ev: React.MouseEvent) => {
    if (e.dir) return e.project && pick.kind === 'project' ? finish([e.path]) : go(e.path)
    if (!many) return finish([e.path])
    if (ev.shiftKey && sel.length) { // everything in between
      const fs = list.filter((x) => !x.dir).map((x) => x.path), a = fs.indexOf(sel.at(-1)!), b = fs.indexOf(e.path)
      return setSel([...new Set([...sel, ...fs.slice(Math.min(a, b), Math.max(a, b) + 1)])])
    }
    setSel(sel.includes(e.path) ? sel.filter((x) => x !== e.path) : [...sel, e.path])
  }
  const files = list.filter((e) => !e.dir)
  return (
    <dialog ref={d} className="picker" onClose={() => finish([])} onKeyDown={(e) => e.stopPropagation()}>
      <div className="dlg">
        <header><h2>{pick.title}</h2><button aria-label="Close" onClick={() => d.current!.close()}><X /></button></header>
        <div className="pickbody">
          <nav aria-label="Places">{at?.places.map((p) => <button key={p.path} aria-current={at.dir === p.path} onClick={() => go(p.path)}><Folder />{p.name}</button>)}</nav>
          <div className="picklist">
            <div className="pickpath"><button disabled={!at?.up} title="Up one folder" aria-label="Up one folder" onClick={() => go(at!.up)}><ArrowUp /></button><span>{at?.dir}</span></div>
            <ul>{list.map((e) => <li key={e.path}><button aria-pressed={sel.includes(e.path)} onClick={(ev) => press(e, ev)}>{e.project ? <Film /> : e.dir ? <Folder /> : <FileVideo />}<span>{e.name}</span>{!!e.size && <i>{e.size > 1e9 ? `${(e.size / 1e9).toFixed(1)} GB` : `${Math.max(0.1, e.size / 1e6).toFixed(1)} MB`}</i>}</button></li>)}
              {at && !list.length && <p className="note">{many ? 'No videos, photos or music in this folder.' : 'Nothing to choose in this folder.'}</p>}</ul>
          </div>
        </div>
        <footer>
          {many && files.length > 1 && <button onClick={() => setSel(sel.length === files.length ? [] : files.map((f) => f.path))}>{sel.length === files.length ? 'Select none' : 'Select all'}</button>}
          <span className="grow" />
          <button onClick={() => d.current!.close()}>Cancel</button>
          {many && <button className="go" disabled={!sel.length} onClick={() => finish(sel)}>Import{sel.length ? ` ${sel.length} ${sel.length === 1 ? 'file' : 'files'}` : ''}</button>}
          {folder && <button className="go" disabled={!at} onClick={() => finish([at!.dir])}>{pick.kind === 'project' ? 'Open this folder' : 'Use this folder'}</button>}
        </footer>
      </div>
    </dialog>
  )
}
