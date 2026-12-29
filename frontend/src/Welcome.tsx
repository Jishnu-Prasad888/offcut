import { useState } from 'react'
import { FolderOpen } from 'lucide-react'
import { attempt, call, conn, useS } from './store'

const SH: [string, string, number, number][] = [['Wide', 'YouTube, TV', 1920, 1080], ['Tall', 'Reels, Shorts, TikTok', 1080, 1920], ['Square', 'Feed posts', 1080, 1080]]
export function Welcome() {
  const { recents, home, ffmpeg } = useS()
  const [name, setName] = useState('My video')
  const [sh, setSh] = useState(0)
  const [fps, setFps] = useState(30)
  const [base, setBase] = useState('')
  const root = base || home
  const dir = `${root}/${name.trim().replace(/[\\/:*?"<>|]/g, '-')}`
  const folder = async (title: string) => conn.native ? (await attempt(call<{ path: string }>('/api/native', { what: 'folder', name: title })))?.path : window.prompt(title) ?? undefined
  const open = (d?: string) => { if (d) attempt(call('/api/project/open', { dir: d })) }
  const ready = name.trim() && root
  return (
    <main className="welcome">
      <div>
        <header><img src="/favicon.svg" alt="" /><h1>Offcut</h1></header>
        {!ffmpeg && <p className="warn">ffmpeg is missing, and Offcut needs it to read and export video. Install it with your package manager, then restart.</p>}
        <div className="wcols">
          <form onSubmit={(e) => { e.preventDefault(); if (ready) attempt(call('/api/project/new', { dir, name: name.trim(), width: SH[sh][2], height: SH[sh][3], fps })) }}>
            <h2>New video</h2>
            <input value={name} aria-label="Name" onChange={(e) => setName(e.target.value)} autoFocus onFocus={(e) => e.target.select()} />
            <div className="shapes" role="radiogroup" aria-label="Shape">{SH.map(([n, d, w, h], i) => <button type="button" key={n} role="radio" aria-checked={sh === i} onClick={() => setSh(i)}><i style={{ aspectRatio: `${w}/${h}` }} /><b>{n}</b><span>{d}</span></button>)}</div>
            <label className="pick"><span>Frames a second</span><select value={fps} onChange={(e) => setFps(+e.target.value)}>{[24, 25, 30, 60].map((f) => <option key={f}>{f}</option>)}</select></label>
            <p className="where">Saved in {dir} <button type="button" onClick={async () => { const d = await folder('Folder to keep the project in'); if (d) setBase(d) }}>Change</button></p>
            <button className="go big" disabled={!ready}>Create</button>
          </form>
          <section>
            <h2>Recent</h2>
            {recents.map((r) => <button key={r.dir} className="recent" onClick={() => open(r.dir)}><b>{r.name}</b><span>{r.dir}</span></button>)}
            {!recents.length && <p className="note">Projects you open will be listed here.</p>}
            <button onClick={async () => open(await folder('Open a project folder'))}><FolderOpen /> Open a project folder</button>
          </section>
        </div>
      </div>
    </main>
  )
}
