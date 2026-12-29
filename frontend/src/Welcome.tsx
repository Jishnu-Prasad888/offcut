import { useState } from 'react'
import { FolderOpen, Play } from 'lucide-react'
import { attempt, call, useS } from './store'
import { choose } from './Picker'
import { makeSample, ToolRow } from './Start'

const SH: [string, string, number, number][] = [['Wide', 'YouTube, TV', 1920, 1080], ['Tall', 'Reels, Shorts, TikTok', 1080, 1920], ['Square', 'Feed posts', 1080, 1080]]
export function Welcome() {
  const { recents, home, ffmpeg, tools, settings } = useS()
  const [making, setMaking] = useState(false)
  const [name, setName] = useState('My video')
  const [sh, setSh] = useState(0)
  const [fps, setFps] = useState(30)
  const [base, setBase] = useState('')
  const root = base || home
  const dir = `${root}/${name.trim().replace(/[\\/:*?"<>|]/g, '-')}`
  const sample = async () => { setMaking(true); await makeSample(root); setMaking(false) }
  const canGet = tools.some((t) => t.id === 'ffmpeg' && t.available)
  const open = (d?: string) => { if (d) attempt(call('/api/project/open', { dir: d })) }
  const ready = name.trim() && root
  return (
    <main className="welcome">
      <div>
        <header><img src="/favicon.svg" alt="" /><h1>Offcut</h1></header>
        {!ffmpeg && (canGet ? <div className="need"><b>One thing to get first</b><ToolRow id="ffmpeg" name="Video engine" about="ffmpeg, a free program that reads and exports video. You only do this once." /></div> : <p className="warn">ffmpeg is missing, and Offcut needs it to read and export video. On a Mac, run <code>brew install ffmpeg</code>, then restart.</p>)}
        <div className="wcols">
          <form onSubmit={(e) => { e.preventDefault(); if (ready) attempt(call('/api/project/new', { dir, name: name.trim(), width: SH[sh][2], height: SH[sh][3], fps })) }}>
            <h2>New video</h2>
            <input value={name} aria-label="Name" onChange={(e) => setName(e.target.value)} autoFocus onFocus={(e) => e.target.select()} />
            <div className="shapes" role="radiogroup" aria-label="Shape">{SH.map(([n, d, w, h], i) => <button type="button" key={n} role="radio" aria-checked={sh === i} onClick={() => setSh(i)}><i style={{ aspectRatio: `${w}/${h}` }} /><b>{n}</b><span>{d}</span></button>)}</div>
            {settings.advanced && <label className="pick"><span>Frames a second</span><select value={fps} onChange={(e) => setFps(+e.target.value)}>{[24, 25, 30, 60].map((f) => <option key={f}>{f}</option>)}</select></label>}
            <p className="where">Saved in {dir} <button type="button" onClick={async () => { const [d] = await choose('folder', 'Where to keep the project'); if (d) setBase(d) }}>Change</button></p>
            <button className="go big" disabled={!ready || !ffmpeg}>Create</button>
          </form>
          <section>
            {!recents.length && <div className="trysample"><h2>New here?</h2><p>Try a small video with pictures and music ready to edit.</p><button className="wide" disabled={making || !ffmpeg || !root} onClick={sample}><Play /> {making ? 'Making it' : 'Open the sample'}</button></div>}
            <h2>Recent</h2>
            {recents.map((r) => <button key={r.dir} className="recent" onClick={() => open(r.dir)}><b>{r.name}</b><span>{r.dir}</span></button>)}
            {!recents.length && <p className="note">Projects you open will be listed here.</p>}
            <button onClick={async () => open((await choose('project', 'Open a project'))[0])}><FolderOpen /> Open a project folder</button>
            {recents.length > 0 && <button disabled={making || !ffmpeg} onClick={sample}><Play /> {making ? 'Making the sample' : 'Open the sample'}</button>}
          </section>
        </div>
      </div>
    </main>
  )
}
