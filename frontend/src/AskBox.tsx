import { useEffect, useRef, useState } from 'react'
import { ArrowUp, Sparkles, X } from 'lucide-react'
import { agentName, ask, set, useS } from './store'
import type { Scope } from './types'

/** The small prompt that sits above whatever the user picked. */
export function AskBox({ scope, hint, auto, onClose, ideas }: { scope: Scope; hint: string; auto?: boolean; onClose: () => void; ideas?: string[] }) {
  const [v, setV] = useState('')
  const [focus, setFocus] = useState(false)
  const [busy, setBusy] = useState(false)
  const agent = useS((s) => s.settings.agent), agents = useS((s) => s.agents)
  const el = useRef<HTMLInputElement>(null)
  useEffect(() => { if (auto) el.current?.focus() }, [auto])
  const send = async (t = v) => {
    if (!t.trim() || busy) return
    setBusy(true)
    const ok = await ask(t, scope)
    setBusy(false)
    if (ok) { setV(''); el.current?.blur(); if (auto) onClose() }
    else if (!agents[agent]) set({ dialog: 'settings' })
  }
  return (
    <div className={'ask' + (focus ? ' open' : '')} onPointerDown={(e) => e.stopPropagation()} onFocus={() => setFocus(true)} onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget)) setFocus(false) }}>
      <div className="askrow">
        <Sparkles />
        <input ref={el} data-ask value={v} placeholder={hint} aria-label={`Ask ${agentName(agent)}: ${hint}`} onChange={(e) => setV(e.target.value)}
          onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter' && !e.nativeEvent.isComposing) send(); if (e.key === 'Escape') { el.current?.blur(); if (!v) onClose() } }} />
        {v ? <button className="go" disabled={busy} title={`Send to ${agentName(agent)} (Enter)`} onClick={() => send()}><ArrowUp /></button>
          : <button title="Hide" onClick={onClose}><X /></button>}
      </div>
      {focus && !v && ideas && <div className="ideas">{ideas.map((i) => <button key={i} onMouseDown={(e) => e.preventDefault()} onClick={() => send(i)}>{i}</button>)}</div>}
    </div>
  )
}
