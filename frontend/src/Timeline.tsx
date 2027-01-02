import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { AudioLines, Eye, EyeOff, Flag, Lock, LockOpen, Magnet, MousePointer2, Plus, Scissors, Square, Trash2, Type, Group, Ungroup, Unlink, Volume2, VolumeX, ZoomIn, ZoomOut, SquareDashedMousePointer, FoldHorizontal } from 'lucide-react'
import { words } from './graphic'
import { clock, onTick, seek, toggle } from './clock'
import { agentName, call, attempt, edit, findMedia, fmt, get, length, mediaUrl, preparing, about, fresh, set, useS, withGroup } from './store'
import type { Assets, Clip, Media, Op, Project, Task, Track } from './types'
import { AskBox } from './AskBox'
import { at as volAt, played } from './anim'
import { onPanesDone, panes } from './panes'

const HEAD = 128, RULER = 26, VH = 60, AH = 44, GAP = 3
const heightOf = (t: Track) => (t.kind === 'video' ? VH : AH)
type Ghost = Record<string, { start: number; duration: number; in: number; track: string; bad?: boolean }>
type DragItem = { op: Op; name: string; kind: 'video' | 'audio' | 'clip'; duration: number; on?: (clip: string) => void }

// Items dragged in from the left panel. Pointer events, not HTML drag and drop,
// so it behaves the same in every webview.
let dropper: ((x: number, y: number, item: DragItem, done: boolean) => boolean) | null = null
export function dragIn(e: React.PointerEvent, item: DragItem, click?: () => void) {
  if (e.button !== 0) return
  const x0 = e.clientX, y0 = e.clientY
  let g: HTMLDivElement | null = null
  const mv = (ev: PointerEvent) => {
    if (!g && Math.hypot(ev.clientX - x0, ev.clientY - y0) > 5) {
      g = document.createElement('div'); g.className = 'dragghost'; g.textContent = item.name; document.body.append(g)
    }
    if (g) { g.style.transform = `translate(${ev.clientX + 10}px,${ev.clientY + 8}px)`; dropper?.(ev.clientX, ev.clientY, item, false) }
  }
  const up = (ev: PointerEvent) => {
    window.removeEventListener('pointermove', mv); window.removeEventListener('pointerup', up)
    if (g) { g.remove(); dropper?.(ev.clientX, ev.clientY, item, true) } else click?.()
  }
  window.addEventListener('pointermove', mv); window.addEventListener('pointerup', up)
}

const strips = new Map<string, HTMLImageElement>(), peaks = new Map<string, Uint8Array | null>()
const waiting = new Set<() => void>()
const redraw = () => { colours.clear(); waiting.forEach((f) => f()) }
const colours = new Map<string, string>() // asking the page for these at every drawing is slow
const colour = (el: Element, k: string) => { let v = colours.get(k); if (!v) colours.set(k, v = getComputedStyle(el).getPropertyValue(k)); return v }
function strip(id: string, a?: Assets) {
  if (!a?.strip) return
  const k = id + a.key
  let i = strips.get(k)
  if (!i) { i = new Image(); i.onload = redraw; i.src = mediaUrl(id, 'strip'); strips.set(k, i) }
  return i.complete && i.naturalWidth ? i : undefined
}
function peak(id: string, a?: Assets) {
  if (!a?.peaks) return
  const k = id + a.key
  if (!peaks.has(k)) { peaks.set(k, null); fetch(mediaUrl(id, 'peaks')).then((r) => r.arrayBuffer()).then((b) => { peaks.set(k, new Uint8Array(b)); redraw() }).catch(() => peaks.delete(k)) }
  return peaks.get(k) ?? undefined
}

// How wide the timeline is: with room after the end, so a zoom on the last clip can hold it still.
const wide = (len: number, pps: number, view: number) => len * pps + Math.max(20 * pps, view / 2)
const OVER = 200 // drawn beyond each side of the view, so scrolling does not show gaps
// How far zooming has moved the view so far. Clips use it to keep the pictures
// in them still on screen while they grow: only the clip's edges spread out.
const slid = { by: 0, fit: 0 }
type CV = { c: Clip; t: Track; m?: Media; a?: Assets; pps: number; x0: number; x1: number; sel: boolean; mate: boolean; task?: Task; hot: boolean; dragging: boolean }
const ClipView = memo(function ClipView({ c, t, m, a, pps, x0, x1, sel, mate, task, hot, dragging }: CV) {
  const cv = useRef<HTMLCanvasElement>(null)
  const h = heightOf(t) - 2
  const left = c.start * pps, w = Math.max(3, c.duration * pps)
  const vx0 = Math.max(0, x0 - left), vx1 = Math.min(w, x1 - left) // only draw what is on screen
  const cw = Math.max(1, Math.round(vx1 - vx0))
  const lay = useRef({ pps, by: slid.by, fit: slid.fit, x: 0 }) // x: where a picture starts, from the clip's left edge
  const [, bump] = useState(0)
  useEffect(() => { const f = () => bump((n) => n + 1); waiting.add(f); return () => { waiting.delete(f) } }, [])
  useLayoutEffect(() => {
    const el = cv.current
    if (!el || !m) return
    const d = window.devicePixelRatio || 1, W = Math.round(cw * d), H = Math.round(h * d)
    if (el.width !== W || el.height !== H) { el.width = W; el.height = H }
    const g = el.getContext('2d', { willReadFrequently: true })! // drawn by the processor: a graphics card may show it one drawing late
    g.setTransform(d, 0, 0, d, 0, 0); g.clearRect(0, 0, cw, h)
    const sound = !!m.hasAudio && !c.muted && !c.freeze
    const ph = t.kind === 'audio' ? 0 : sound ? h - 16 : h
    const im = t.kind === 'video' && ph ? strip(m.id, a) : undefined
    if (im && a?.strip) {
      const s = a.strip, tw = (s.w / s.h) * ph
      const l = lay.current
      const g2 = s.interval * Math.pow(2, Math.max(0, Math.floor(Math.log2((tw / pps) * c.speed / s.interval)))) // pictures keep to steps of about one picture's length, so a zoom does not make them all flicker
      if (l.fit !== slid.fit) l.x = 0
      else if (l.pps !== pps) l.x = (l.x + slid.by - l.by - c.start * (pps - l.pps)) % tw
      l.pps = pps; l.by = slid.by; l.fit = slid.fit
      for (let i = Math.floor((vx0 - l.x) / tw); i * tw + l.x < vx1; i++) {
        const x = i * tw + l.x, lt = Math.max(0, Math.min(c.duration, (x + tw / 2) / pps)), src = m.kind === 'image' ? 0 : c.freeze ? c.in : c.reverse ? c.in + (c.duration - lt) * c.speed : c.in + played(c, lt)
        const n = Math.max(0, Math.min(s.count - 1, Math.round(src / g2) * g2 / s.interval | 0))
        g.drawImage(im, (n % s.cols) * s.w, Math.floor(n / s.cols) * s.h, s.w, s.h, x - vx0, 0, tw, ph)
      }
    }
    const pk = sound ? peak(m.id, a) : undefined
    if (pk) {
      const base = h, full = h - ph - 2
      g.fillStyle = colour(el, t.kind === 'audio' ? '--wave' : '--wave-v')
      const per = (c.speed / pps) * 50
      for (let x = 0; x < cw; x++) {
        const lt = (x + vx0) / pps
        let q = 0
        const i0 = Math.floor((c.reverse ? c.in + (c.duration - lt) * c.speed : c.in + played(c, lt)) * 50)
        for (let i = i0; i <= i0 + per; i++) q = Math.max(q, pk[i] ?? 0)
        let v = Math.pow(q / 255, 0.6) * Math.min(2, volAt(c, 'volume', lt))
        if (c.fadeIn) v *= Math.min(1, lt / c.fadeIn)
        if (c.fadeOut) v *= Math.min(1, (c.duration - lt) / c.fadeOut)
        const y = Math.max(0.5, Math.min(1, v) * full)
        g.fillRect(x, base - y, 1, y)
      }
    }
  })
  const td = c.transition.type !== 'none' ? Math.min(c.transition.duration, c.duration) * pps : 0
  const kind = c.kind === 'media' ? (t.kind === 'audio' ? 'audio' : m?.kind ?? 'video') : c.kind
  const prep = m && preparing(a)
  const sx = Math.max(0, x0 + OVER - left), sw = Math.min(w, x1 - OVER - left) - sx // the part really in view, so it still shows on a clip hours long
  const blank = !!a && (t.kind === 'audio' ? a.listening : a.drawing)
  return (
    <div className={`clip k-${kind}${sel ? ' sel' : mate ? ' mate' : ''}${task ? ' working' : ''}${hot ? ' hot' : ''}${dragging ? ' dragging' : ''}`} data-clip={c.id} style={{ transform: `translateX(${left}px)`, width: w, height: h }} title={prep ? `${c.name}\n${about(prep)}` : c.name}>
      {prep && blank && sw > 0 && <i className="wait" style={{ left: sx, width: sw }} />}
      {m && <canvas ref={cv} style={{ left: vx0, width: cw, height: h }} />}
      {Object.keys(c.keys).length > 0 && [...new Set(Object.values(c.keys).flat().map((k) => k.t))].filter((t) => t >= -1e-6 && t <= c.duration + 1e-6 && t * pps > vx0 - 10 && t * pps < vx1 + 10).map((t) => <i key={t} className="kd" style={{ left: t * pps }} />)}
      {c.fill && c.kind === 'color' && <span className="swatch" style={{ background: c.fill }} />}
      <span className="cname" style={{ left: Math.max(6, vx0 + 6) }}>{a?.missing ? 'Missing: ' : ''}{c.kind === 'text' ? c.text!.content.replaceAll('\n', ' ') : (c.graphic && words(c.graphic)) || c.name}{c.speed !== 1 ? `  ${c.speed}x` : ''}{c.reverse ? '  backwards' : ''}{c.freeze ? '  frozen' : ''}</span>
      {td > 0 && <span className="trans" style={{ width: Math.min(td, w) }} title={`Enters with ${c.transition.type}`} />}
      {c.fadeIn > 0 && <svg className="fade" width={Math.min(w, c.fadeIn * pps)} height={h} preserveAspectRatio="none" viewBox="0 0 1 1"><path d="M0 0H1L0 1z" /></svg>}
      {c.fadeOut > 0 && <svg className="fade out" width={Math.min(w, c.fadeOut * pps)} height={h} preserveAspectRatio="none" viewBox="0 0 1 1"><path d="M0 0H1V1z" /></svg>}
      {!t.locked && w > 18 && <><b className="edge l" data-edge="l" /><b className="edge r" data-edge="r" /></>}
      {prep && sw > 0 && <div className={`prep${prep.bad ? ' bad' : ''}`} style={{ left: sx, width: sw }}>
        {!task && sw > 34 && <span>{sw > 150 ? prep.text : prep.short}</span>}
        {prep.value !== undefined && <i style={{ transform: `scaleX(${prep.value})` }} />}
      </div>}
      {task && <span className="chip" style={{ left: Math.max(4, vx0 + 4) }}>{agentName(task.agent)}: {task.now || 'starting'}</span>}
    </div>
  )
}, (a, b) => (Object.keys(b) as (keyof CV)[]).every((k) => k === 'c' ? a.c === b.c || JSON.stringify(a.c) === JSON.stringify(b.c) : k === 'x0' || k === 'x1' ? a[k] === b[k] || inside(a) && inside(b) && !preparing(b.a) : k === 't' ? a.t.kind === b.t.kind && a.t.locked === b.t.locked : a[k] === b[k]))
const inside = (v: CV) => v.c.start * v.pps >= v.x0 && (v.c.start + v.c.duration) * v.pps <= v.x1

export function Timeline() {
  const p = useS((s) => s.project)!
  const { sel, range, pps, tool, ripple, assets, tasks, touched, askOff } = useS()
  const box = useRef<HTMLDivElement>(null), head = useRef<HTMLDivElement>(null), ruler = useRef<HTMLCanvasElement>(null), snapLine = useRef<HTMLDivElement>(null)
  const [view, setView] = useState({ x: 0, y: 0, w: 1000, h: 300 })
  const [ghost, setGhost] = useState<Ghost>({})
  const [drop, setDrop] = useState<{ track: string; at: number; dur: number } | null>(null)
  const [marq, setMarq] = useState<{ x0: number; y0: number; x1: number; y1: number } | null>(null)
  const [face, setFace] = useState(false)
  useEffect(() => { document.fonts.load('11px "Hanken Grotesk"').then(() => setFace(true)) }, [])
  const theme = useS((s) => s.theme)
  useEffect(() => { redraw() }, [theme])
  const old = useRef(p)
  useLayoutEffect(() => { // clips slide to their new places after an edit, but never lag behind a drag or a zoom
    if (old.current === p) return
    old.current = p
    const e = box.current!
    e.classList.add('glide')
    const t = setTimeout(() => e.classList.remove('glide'), 260)
    return () => clearTimeout(t)
  }, [p])
  const len = length(p)
  const total = wide(len, pps, view.w)

  const tops = useMemo(() => {
    let y = RULER + 4
    return p.tracks.map((t, i) => { if (i && t.kind !== p.tracks[i - 1].kind) y += 7; const r = y; y += heightOf(t) + GAP; return r })
  }, [p.tracks])
  const bottom = (tops.at(-1) ?? 0) + AH + 24

  const measure = useCallback(() => { const e = box.current; if (!e) return
    const n = { x: e.scrollLeft, y: e.scrollTop, w: e.clientWidth, h: e.clientHeight }
    setView((v) => (v.x === n.x && v.y === n.y && v.w === n.w && (v.h === n.h || panes.moving) ? v : n)) // a new height alone can wait for the end of a drag
  }, [])
  useLayoutEffect(() => { measure(); const o = new ResizeObserver(measure); o.observe(box.current!); const off = onPanesDone(measure); return () => { o.disconnect(); off() } }, [measure])

  // playhead, and keeping it in view while playing, unless a zoom at the mouse has just left it behind
  const away = useRef(false)
  const want = useRef<number | null>(null) // where the view will be once the last zoom is drawn; a fast wheel sends several before that
  const exact = useRef(0) // the same place before the browser rounds it, so that many small zooms do not add up to a drift
  useEffect(() => onTick((t, playing) => {
    const e = box.current
    if (!e || !head.current) return
    const x = t * get().pps
    head.current.style.transform = `translateX(${x}px)`
    const out = x > e.scrollLeft + e.clientWidth - 60 || x < e.scrollLeft
    if (want.current !== null) return // a zoom is about to move the view
    if (!playing || !out) away.current = false
    else if (!away.current) e.scrollLeft = x - 80
  }), [pps])

  const run = useRef(0), body = useRef<HTMLDivElement>(null)
  const hit = useRef<{ t: number; head: number } | null>(null) // the last place clicked, until the playhead moves
  const hold = useRef<{ at: number; t: number; left: number } | null>(null)
  const togo = useRef(1) // how much of the zoom from keys and buttons is still to be drawn
  const mouse = useRef<number | null>(null) // where the mouse is across the page, while it is over the timeline
  const zoom = useCallback((f: number, cx?: number) => { // around the mouse; else the last place clicked; else the playhead; else the middle
    const e = box.current!, old = get().pps, left = want.current ?? (Math.abs(exact.current - e.scrollLeft) < 1 ? exact.current : e.scrollLeft)
    // out until the whole edit takes up about a third of the view
    const n = Math.max(Math.min(2, e.clientWidth / 3 / Math.max(1, length(get().project))), Math.min(600, old * f))
    const ph = clock.t * old - left, seen = (x: number) => x >= 0 && x <= e.clientWidth
    const s = hit.current, sx = s && s.head === clock.t ? s.t * old - left : -1
    const at = cx ?? (seen(sx) ? sx : seen(ph) ? ph : e.clientWidth / 2)
    away.current = cx !== undefined
    if (n === old) return
    // the moment under the mouse is kept until the mouse or the view moves: near the
    // widest view there is no room to scroll, and working it out again would lose the place
    const h = hold.current, t = h && h.at === at && (want.current !== null || h.left === e.scrollLeft) ? h.t : (left + at) / old
    hold.current = { at, t, left: -1 }
    want.current = Math.max(0, Math.min(wide(length(get().project), n, e.clientWidth) - e.clientWidth, t * n - at))
    slid.by += want.current - left
    set({ pps: n })
  }, [])
  useLayoutEffect(() => { // in the same drawing as the new size, so nothing is ever seen out of place
    if (want.current === null) return
    box.current!.scrollLeft = exact.current = want.current
    if (hold.current) hold.current.left = box.current!.scrollLeft
    want.current = null
    measure()
  }, [pps, measure])
  useEffect(() => {
    const e = box.current!, all = body.current!
    const across = (x: number) => Math.max(0, x - e.getBoundingClientRect().left - e.clientLeft)
    const ease = (d: number, cx?: number) => { // spread over a few drawings, so a click of the wheel glides and does not jump
      cancelAnimationFrame(run.current)
      togo.current *= d
      const go = () => {
        const f = Math.abs(Math.log(togo.current)) < 0.004 ? togo.current : Math.pow(togo.current, 0.3), was = get().pps
        togo.current /= f
        zoom(f, cx)
        if (get().pps === was) togo.current = 1 // as far as it goes
        if (togo.current !== 1) run.current = requestAnimationFrame(go)
      }
      run.current = requestAnimationFrame(go)
    }
    let last = -1e9
    const wheel = (ev: WheelEvent) => { // over the track names too
      const by = (ev.deltaY || ev.deltaX) * [1, 33, e.clientWidth][ev.deltaMode] // some systems turn Shift and wheel sideways themselves
      const glide = ev.timeStamp - last < 120 // a touchpad keeps sending after the fingers lift; that must not move the view
      if (ev.ctrlKey || ev.metaKey || glide) last = ev.timeStamp
      if (glide && !ev.ctrlKey && !ev.metaKey) return ev.preventDefault()
      if (ev.ctrlKey || ev.metaKey) { ev.preventDefault(); ease(Math.exp(-Math.max(-150, Math.min(150, by)) * 0.003), across(ev.clientX)) }
      else if (ev.shiftKey) { ev.preventDefault(); e.scrollLeft += by }
      else if (!e.contains(ev.target as Node) && !(ev.target as HTMLElement).closest('.askspot')) e.scrollTop += by
    }
    all.addEventListener('wheel', wheel, { passive: false })
    const z = (ev: Event) => { const d = (ev as CustomEvent).detail; if (d === 0) { cancelAnimationFrame(run.current); togo.current = 1; slid.fit++; const n = Math.max(0.005, Math.min(600, (e.clientWidth - 40) / Math.max(1, length(get().project)))); set({ pps: n }); e.scrollLeft = 0; measure() } else ease(d, mouse.current === null ? undefined : across(mouse.current)) }
    window.addEventListener('tl-zoom', z)
    return () => { all.removeEventListener('wheel', wheel); window.removeEventListener('tl-zoom', z) }
  }, [zoom, measure])
  const first = useRef('')
  const dir = useS((s) => s.dir)
  useEffect(() => { if (first.current !== dir && len > 0) { 
    first.current = dir
    window.dispatchEvent(new CustomEvent('tl-zoom', { detail: 0 }))
    const main = p.tracks.findLastIndex((t) => t.kind === 'video') // the main video is the lowest picture track: open on it, with a sound track below
    if (main >= 0) box.current!.scrollTop = Math.max(0, tops[main] + heightOf(p.tracks[main]) + AH + 24 - box.current!.clientHeight)
   } }, [dir, len])

  useLayoutEffect(() => {
    const el = ruler.current!, d = window.devicePixelRatio || 1
    el.width = view.w * d; el.height = RULER * d
    const g = el.getContext('2d', { willReadFrequently: true })!
    g.scale(d, d); g.clearRect(0, 0, view.w, RULER)
    const step = [1 / p.fps, 5 / p.fps, 0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 1200, 1800, 3600, 7200, 14400].find((s) => s * pps >= 74) ?? 36000
    const css = getComputedStyle(document.documentElement)
    g.font = '11px "Hanken Grotesk", sans-serif'
    for (let i = Math.floor(view.x / pps / step); i * step * pps < view.x + view.w; i++) {
      const x = Math.round(i * step * pps - view.x) + 0.5
      g.fillStyle = css.getPropertyValue('--dim'); g.fillText(step < 1 ? fmt(i * step, p.fps) : fmt(i * step, p.fps).slice(0, -3), x + 4, 12)
      g.fillStyle = css.getPropertyValue('--line'); g.fillRect(x, RULER - 9, 1, 9)
      for (let k = 1; k < 5; k++) g.fillRect(x + (k * step * pps) / 5, RULER - 4, 1, 4)
    }
  }, [view.x, view.w, pps, p.fps, face, theme])

  const pos = (cx: number, cy: number) => {
    const r = box.current!.getBoundingClientRect()
    const x = cx - r.left - box.current!.clientLeft + box.current!.scrollLeft, y = cy - r.top + box.current!.scrollTop
    let i = tops.findIndex((t, j) => y >= t - GAP && y < t + heightOf(p.tracks[j]) + GAP)
    if (i < 0) i = y < tops[0] ? 0 : p.tracks.length - 1
    return { x, y, t: x / get().pps, track: p.tracks[i], i }
  }
  const points = (skip: string[]) => {
    const o = [0, clock.t, ...p.markers.map((m) => m.time)]
    if (range) o.push(range.from, range.to)
    for (const t of p.tracks) for (const c of t.clips) if (!skip.includes(c.id)) o.push(c.start, c.start + c.duration)
    return o
  }
  const magnet = (ts: number[], pts: number[], off = false) => { // smallest shift that lines one of ts up with a point
    let best = 0, d = 9 / get().pps, at = -1
    if (get().snap && !off) for (const a of ts) for (const b of pts) if (Math.abs(b - a) < d) { d = Math.abs(b - a); best = b - a; at = b }
    if (snapLine.current) { snapLine.current.style.display = at >= 0 ? 'block' : 'none'; snapLine.current.style.transform = `translateX(${at * get().pps}px)` }
    return best
  }
  const unsnap = () => { if (snapLine.current) snapLine.current.style.display = 'none' }

  /** Where a drop lands. Overlapping something means "put it in between". */
  const busy = (track: Track, a: number, b: number, skip: string[]) => track.clips.some((c) => !skip.includes(c.id) && c.start < b - 1e-3 && c.start + c.duration > a + 1e-3)

  const down = (e: React.PointerEvent) => {
    if (e.button !== 0 && e.button !== 1) return
    const tgt = e.target as HTMLElement
    const at = pos(e.clientX, e.clientY)
    const el = box.current!
    ;(document.activeElement as HTMLElement)?.blur?.()
    e.preventDefault()
    const track = (mv: (ev: PointerEvent) => void, up?: (ev: PointerEvent) => void) => {
      let ox = 0
      const edge = window.setInterval(() => { // scroll when dragging near a side
        const r = el.getBoundingClientRect()
        if (ox && ox > r.right - 30) el.scrollLeft += 12
        else if (ox && ox < r.left + 20) el.scrollLeft -= 12
      }, 16)
      const m = (ev: PointerEvent) => { ox = ev.clientX; mv(ev) }
      const u = (ev: PointerEvent) => { clearInterval(edge); window.removeEventListener('pointermove', m); window.removeEventListener('pointerup', u); window.removeEventListener('pointercancel', u); unsnap(); up?.(ev) }
      window.addEventListener('pointermove', m); window.addEventListener('pointerup', u); window.addEventListener('pointercancel', u)
    }
    if (e.button === 1) { const sx = el.scrollLeft, sy = el.scrollTop; return track((ev) => { el.scrollLeft = sx - ev.clientX + e.clientX; el.scrollTop = sy - ev.clientY + e.clientY }) }

    const pickTime = () => {
      const a = at.t + magnet([at.t], points([]))
      track((ev) => { let b = Math.max(0, pos(ev.clientX, ev.clientY).t); b += magnet([b], points([])); if (Math.abs(b - a) * pps > 4) set({ range: { from: Math.max(0, Math.min(a, b)), to: Math.max(a, b) }, sel: [], askOff: '' }) },
        () => { if (get().tool === 'time') set({ tool: 'select' }) })
    }
    if (at.y - el.scrollTop < RULER) {
      if (e.shiftKey || tool === 'time') return pickTime()
      toggle(false)
      const go = (x: number, y: number) => { const t = pos(x, y).t; seek(t + magnet([t], points([]).filter((v) => v !== clock.t))) }
      go(e.clientX, e.clientY)
      return track((ev) => go(ev.clientX, ev.clientY))
    }
    if (tool === 'time') return pickTime()

    const cid = tgt.closest<HTMLElement>('[data-clip]')?.dataset.clip
    const hit = cid ? p.tracks.flatMap((t) => t.clips.map((c) => ({ c, t }))).find((x) => x.c.id === cid) : undefined
    if (hit && tool === 'cut') { edit([{ op: 'clip.split', id: hit.c.id, at: at.t + magnet([at.t], [clock.t]) }]); return unsnap() }

    if (!hit) { // empty space: draw a box around clips
      if (!e.shiftKey) set({ sel: [], range: null })
      const x0 = at.x, y0 = at.y
      let moved = false
      return track((ev) => {
        const q = pos(ev.clientX, ev.clientY)
        moved ||= Math.hypot(q.x - x0, q.y - y0) > 5
        if (!moved) return
        const r = { x0: Math.min(x0, q.x), x1: Math.max(x0, q.x), y0: Math.min(y0, q.y), y1: Math.max(y0, q.y) }
        setMarq(r)
        const ids: string[] = []
        p.tracks.forEach((t, i) => { if (tops[i] < r.y1 && tops[i] + heightOf(t) > r.y0) for (const c of t.clips) if (c.start * pps < r.x1 && (c.start + c.duration) * pps > r.x0) ids.push(c.id) })
        set({ sel: ids, askOff: '' })
      }, () => { setMarq(null); if (!moved) { toggle(false); seek(x0 / pps) } })
    }

    const { c, t } = hit
    const was = get().sel.includes(c.id)
    if (e.shiftKey || e.ctrlKey || e.metaKey) { set({ sel: was ? sel.filter((x) => x !== c.id) : [...sel, c.id], range: null, askOff: '' }); if (was) return }
    else if (!was) set({ sel: [c.id], range: null, askOff: '' })
    if (t.locked) return
    const x0 = e.clientX, y0 = e.clientY, side = tgt.dataset.edge
    let moved = false, g: Ghost = {}

    if (side) {
      const m = findMedia(p, c.mediaId), timed = m && m.kind !== 'image' && !c.freeze
      const pts = points([c.id]), f = 1 / p.fps
      // unused source before and after, on the timeline; backwards clips have them swapped
      const a = c.in / c.speed, b = m ? (m.duration - c.in) / c.speed - c.duration : 0, head = c.reverse ? b : a, tail = c.reverse ? a : b
      const pairs = withGroup(p, [c.id]).slice(1).flatMap((id) => p.tracks.flatMap((x) => (x.locked ? [] : x.clips.filter((k) => k.id === id).map((k) => ({ k, t: x }))))).filter(({ k }) => k.start === c.start && k.duration === c.duration && k.speed === c.speed) // trimmed along with it
      const others = [t, ...(t.kind === 'audio' ? pairs.filter((x) => x.t.kind === 'video').map((x) => x.t) : [])].flatMap((x) => x.clips.filter((k) => k !== c && !pairs.some((y) => y.k === k)))
      const along = () => { for (const x of pairs) g[x.k.id] = { ...g[c.id], track: x.t.id } }
      const lo = Math.max(0, ...others.filter((k) => k.start < c.start).map((k) => k.start + k.duration))
      const hi = Math.min(Infinity, ...others.filter((k) => k.start > c.start).map((k) => k.start))
      let to: number | undefined
      return track((ev) => {
        let d = (ev.clientX - x0) / pps
        moved ||= Math.abs(ev.clientX - x0) > 2
        if (!moved) return
        const end = c.start + c.duration
        if (side === 'l') {
          let s = c.start + d
          s += magnet([s], pts, ev.altKey)
          s = Math.min(end - f, Math.max(ripple ? -Infinity : lo, timed ? c.start - head : -Infinity, ripple ? -Infinity : 0, s))
          s = Math.round(s * p.fps) / p.fps
          g = { [c.id]: { start: ripple ? c.start : s, duration: end - s, in: c.in + (s - c.start) * c.speed, track: t.id } }
          d = s
        } else {
          let en = end + d
          en += magnet([en], pts, ev.altKey)
          en = Math.max(c.start + f, Math.min(ripple ? Infinity : hi, timed ? c.start + c.duration + tail : Infinity, en))
          en = Math.round(en * p.fps) / p.fps
          g = { [c.id]: { start: c.start, duration: en - c.start, in: c.in, track: t.id } }
          d = en
        }
        along()
        to = d
        setGhost(g)
      }, async () => {
        if (to !== undefined) await edit([side === 'l' && ripple && timed && !c.reverse ? { op: 'clip.trim', id: c.id, in: g[c.id].in, ripple } : { op: 'clip.trim', id: c.id, [side === 'l' ? 'from' : 'to']: to, ripple, mode: 'clamp' }])
        setGhost({})
      })
    }

    const ids = withGroup(p, get().sel.includes(c.id) ? get().sel : [c.id])
    const items = p.tracks.flatMap((tt, i) => tt.clips.filter((k) => ids.includes(k.id) && !tt.locked).map((k) => ({ k, i })))
    const pts = points(ids)
    const mine = p.tracks.indexOf(t)
    let dt = 0, step = 0, over = false
    track((ev) => {
      moved ||= Math.hypot(ev.clientX - x0, ev.clientY - y0) > 4
      if (!moved) return
      dt = (pos(ev.clientX, ev.clientY).x - at.x) / pps
      dt = Math.max(dt, -Math.min(...items.map((x) => x.k.start)))
      dt += magnet(items.flatMap((x) => [x.k.start + dt, x.k.start + x.k.duration + dt]), pts, ev.altKey)
      dt = Math.max(dt, -Math.min(...items.map((x) => x.k.start)))
      const over2 = pos(ev.clientX, ev.clientY)
      const m = findMedia(p, c.mediaId)
      const ok = (tr: Track) => !tr.locked && (tr.kind === t.kind || (m?.kind === 'video' && m.hasAudio && tr.kind === 'audio'))
      step = ok(over2.track) && items.every((x) => { const d = p.tracks[x.i + over2.i - mine]; return items.length > 1 && p.tracks[x.i].kind !== t.kind || d && (items.length === 1 || d.kind === p.tracks[x.i].kind) }) ? over2.i - mine : 0
      g = {}; over = false
      for (const x of items) {
        const own = p.tracks[x.i].kind, stay = items.length > 1 && own !== t.kind // the other half of a pair keeps its track
        const tr = p.tracks[stay ? x.i : x.i + step], s = x.k.start + dt
        const bad = !(own === 'audio' && items.some((y) => y.k.group === x.k.group && x.k.group && p.tracks[y.i].kind === 'video')) && busy(tr, s, s + x.k.duration, ids) // sound finds a free track by itself
        over ||= bad
        g[x.k.id] = { start: s, duration: x.k.duration, in: x.k.in, track: tr.id, bad }
      }
      setGhost(g)
    }, async () => {
      if (moved && (Math.abs(dt) > 1e-4 || step)) {
        await edit([{ op: 'clip.move', ids: [c.id, ...items.map((x) => x.k.id).filter((x) => x !== c.id)], at: c.start + dt, track: p.tracks[mine + step].id, mode: 'insert', ripple: over || ripple }])
      } else if (!moved && was && !e.shiftKey && ids.length > 1) set({ sel: [c.id] })
      setGhost({})
    })
  }

  dropper = (x, y, item, done) => {
    const r = box.current!.getBoundingClientRect()
    if (x < r.left || x > r.right || y < r.top || y > r.bottom) { setDrop(null); unsnap(); return false }
    const q = pos(x, y)
    if (item.kind === 'clip') { // effects land on the clip under the pointer
      const c = q.track.clips.find((k) => q.t >= k.start && q.t < k.start + k.duration)
      setDrop(done || !c ? null : { track: q.track.id, at: c.start, dur: c.duration })
      if (done && c) { item.on?.(c.id); set({ sel: [c.id] }) }
      return true
    }
    let tr = q.track
    if (tr.kind !== item.kind && !(item.kind === 'video' && item.op.op === 'clip.add' && findMedia(p, item.op.media as string)?.hasAudio)) tr = (item.kind === 'video' ? p.tracks.findLast((t) => t.kind === 'video') : p.tracks.find((t) => t.kind === 'audio'))!
    let t = Math.max(0, q.t)
    t = Math.max(0, t + magnet([t, t + item.duration], points([])))
    if (!done) { setDrop({ track: tr.id, at: t, dur: item.duration }); return true }
    setDrop(null); unsnap()
    edit([{ ...item.op, at: t, track: tr.id, mode: 'insert' }]).then((r) => r && set({ sel: fresh(r[0], tr.kind), askOff: '' }))
    return true
  }

  const running = tasks.filter((t) => t.status === 'running')
  const taskFor = (id: string) => running.find((t) => t.scope.clips?.includes(id))
  const now = Date.now()
  const mates = useMemo(() => new Set(withGroup(p, sel).slice(sel.length)), [p, sel])
  const vx = want.current ?? view.x // in the middle of a zoom, where the view is about to be, or clips far along would be dropped and made again
  const x0 = vx - OVER, x1 = vx + view.w + OVER

  // the prompt box, above whatever is picked
  const spot = useMemo(() => {
    if (range) return { key: `r${range.from}-${range.to}`, x: range.from * pps, y: 0, low: RULER + 22, w: (range.to - range.from) * pps }
    let x = Infinity, y = Infinity, r = 0, low = 0
    p.tracks.forEach((t, i) => { for (const c of t.clips) if (sel.includes(c.id)) { x = Math.min(x, c.start * pps); r = Math.max(r, (c.start + c.duration) * pps); y = Math.min(y, tops[i]); low = Math.max(low, tops[i] + heightOf(t)) } })
    return sel.length ? { key: sel.join(), x, y, low, w: r - x } : null
  }, [range, sel, p, pps, tops])
  const showAsk = spot && askOff !== spot.key && !Object.keys(ghost).length && !marq && spot.x + spot.w > view.x && spot.x < view.x + view.w
  const one = sel.length === 1 ? p.tracks.flatMap((t) => t.clips).find((c) => c.id === sel[0]) : undefined
  const oneTrack = one && p.tracks.find((t) => t.clips.includes(one))
  const hint = range ? 'Change this part of the video' : sel.length > 1 ? `Change these ${sel.length} clips` : one?.kind === 'text' || one?.kind === 'graphic' ? 'Change this title' : oneTrack?.kind === 'audio' ? 'Change this sound' : 'Change this clip'
  const ideas = range ? ['Cut the boring bits', 'Add a title here', 'Make this faster'] : sel.length > 1 ? ['Put crossfades between these', 'Match their look', 'Tighten the pacing'] : one?.kind === 'text' || one?.kind === 'graphic' ? ['Animate it word by word', 'Match the video\'s colours', 'Translate to Hindi'] : oneTrack?.kind === 'audio' ? ['Fade it in and out', 'Lower it under speech', 'Trim to the video'] : ['Remove the silences', 'Make it cinematic', 'Follow the subject']

  return (
    <section className="timeline" aria-label="Timeline">
      <Tools one={one} />
      <div className="tlbody" ref={body} onPointerDownCapture={(e) => { const r = box.current!.getBoundingClientRect(); if (e.clientX >= r.left) hit.current = { t: pos(e.clientX, e.clientY).t, head: clock.t } }} onPointerMove={(e) => { mouse.current = e.clientX }} onPointerLeave={() => { mouse.current = null }}>
        <div className="heads">
          <div style={{ transform: `translateY(${-view.y}px)` }}>
            {p.tracks.map((t, i) => <TrackHead key={t.id} t={t} top={tops[i]} />)}
            <div className="addtracks" style={{ top: bottom - 20 }}>
              <button onClick={() => edit([{ op: 'track.add', kind: 'video' }])}><Plus /> Video</button><button onClick={() => edit([{ op: 'track.add', kind: 'audio' }])}><Plus /> Audio</button>
            </div>
          </div>
        </div>
        <div className={`lanes tool-${tool}`} ref={box} onScroll={measure} onPointerDown={down}>
          <canvas className="ruler" ref={ruler} style={{ width: view.w, height: RULER }} />
          <div className="inner" style={{ width: total, height: bottom + 8 }}>
            {p.tracks.map((t, i) => {
              const cs = [...t.clips.filter((c) => !ghost[c.id] || ghost[c.id].track === t.id), ...p.tracks.flatMap((o) => (o === t ? [] : o.clips.filter((c) => ghost[c.id]?.track === t.id)))]
              return (
                <div key={t.id} className={`lane ${t.kind}${t.hidden || t.muted ? ' off' : ''}${t.locked ? ' locked' : ''}`} style={{ top: tops[i], height: heightOf(t) }}>
                  {cs.map((c) => {
                    const g = ghost[c.id], v = g ? { ...c, start: g.start, duration: g.duration, in: g.in } : c
                    if ((v.start + v.duration) * pps < x0 || v.start * pps > x1) return null
                    return <ClipView key={c.id} c={v} t={t} m={findMedia(p, c.mediaId)} a={c.mediaId ? assets[c.mediaId] : undefined} pps={pps} x0={x0} x1={x1} sel={sel.includes(c.id)} mate={mates.has(c.id)} task={taskFor(c.id)} hot={!!touched[c.id] && now - touched[c.id] < 3000} dragging={!!g} />
                  })}
                  {drop?.track === t.id && <div className="droparea" style={{ transform: `translateX(${drop.at * pps}px)`, width: Math.max(4, drop.dur * pps) }} />}
                </div>
              )
            })}
            {p.markers.map((m) => <button key={m.id} className="marker" style={{ transform: `translateX(${m.time * pps}px)` }} title={`${m.label || 'Marker'}. Double-click to remove`} onPointerDown={(e) => { e.stopPropagation(); seek(m.time) }} onDoubleClick={() => edit([{ op: 'marker.remove', id: m.id }])}><Flag />{m.label}</button>)}
            {range && <div className="range" style={{ transform: `translateX(${range.from * pps}px)`, width: (range.to - range.from) * pps }}><span>{(range.to - range.from).toFixed(1)}s</span></div>}
            {running.filter((t) => t.scope.from !== undefined && t.scope.to !== undefined && !t.scope.clips?.length).map((t) => <div key={t.id} className="range agent" style={{ transform: `translateX(${t.scope.from! * pps}px)`, width: (t.scope.to! - t.scope.from!) * pps }}><span>{agentName(t.agent)}: {t.now}</span></div>)}
            {marq && <div className="marq" style={{ left: marq.x0, top: marq.y0, width: marq.x1 - marq.x0, height: marq.y1 - marq.y0 }} />}
            <div className="snapline" ref={snapLine} />
            <div className="playhead" ref={head}><i /></div>
            {len === 0 && p.media.length > 0 && <div className="tlempty" style={{ left: view.x }}>Drag media here, or double-click it to choose the best part first.</div>}
          </div>
        </div>
        {showAsk && spot && (
          <div className="askspot tl" style={{ left: HEAD + Math.max(8, Math.min(view.w - 330, spot.x - view.x)), ...(spot.y - view.y >= 44 ? { bottom: `calc(100% - ${spot.y - view.y - 5}px)` } : { top: Math.min(view.h - 50, spot.low - view.y + 5) }) }}>
            <AskBox key={spot.key} scope={range ? { from: range.from, to: range.to, at: clock.t } : { clips: sel, at: clock.t }} hint={hint} ideas={ideas} onClose={() => set({ askOff: spot.key })} />
          </div>
        )}
      </div>
    </section>
  )
}

export function splitHere() {
  const { sel, project } = get()
  const t = clock.t
  const under = project!.tracks.filter((x) => !x.locked).flatMap((x) => x.clips).filter((c) => c.start < t - 1e-3 && c.start + c.duration > t + 1e-3)
  const all = withGroup(project!, sel), pick = under.filter((c) => all.includes(c.id))
  const ids = (pick.length ? pick : under).map((c) => c.id)
  if (ids.length) edit([{ op: 'clip.split', ids, at: t }], 'Split')
}
export function group(on: boolean) {
  const { sel, project } = get(), linked = sel.filter((id) => project!.tracks.some((t) => t.clips.some((c) => c.id === id && c.group)))
  if (on ? withGroup(project!, sel).length > 1 : linked.length) edit([on ? { op: 'clip.group', ids: sel } : { op: 'clip.ungroup', ids: linked }])
}
export function removeSel(rip: boolean) {
  const { sel, range } = get()
  if (range) { edit([{ op: 'range.delete', from: range.from, to: range.to, mode: rip ? '' : 'leave-gap' }]); set({ range: null }) }
  else if (sel.length) edit([{ op: 'clip.delete', ids: sel, ripple: rip }])
}

function Tools({ one }: { one?: Clip }) {
  const advanced = useS((s) => s.settings.advanced)
  const { tool, snap, ripple, sel, range, project } = useS()
  const T = ({ id, icon, label }: { id: typeof tool; icon: React.ReactNode; label: string }) => <button aria-pressed={tool === id} title={label} aria-label={label} onClick={() => set({ tool: id })}>{icon}</button>
  const some = sel.length > 0 || !!range
  const m = findMedia(project, one?.mediaId)
  const all = project ? withGroup(project, sel) : [], linked = all.some((id) => project!.tracks.some((t) => t.clips.some((c) => c.id === id && c.group)))
  return (
    <div className="tools">
      <div className="grp"><T id="select" icon={<MousePointer2 />} label="Select and move (V)" /><T id="cut" icon={<Scissors />} label="Cut where you click (C)" /><T id="time" icon={<SquareDashedMousePointer />} label="Select a stretch of time (T)" /></div><i className="sep" />
      <div className="grp">
        <button title="Split at the playhead (S)" onClick={splitHere}><Square className="half" /> Split</button>
        <button disabled={!some} title="Delete and close the gap (Shift+Delete)" onClick={() => removeSel(true)}><FoldHorizontal /> Remove</button>
        <button disabled={!some} title="Delete, leave the gap (Delete)" aria-label="Delete, leave the gap" onClick={() => removeSel(false)}><Trash2 /></button>
        <button title="Add a title at the playhead" onClick={() => edit([{ op: 'text.add', text: 'Your title', at: clock.t }]).then((r) => r && set({ sel: r[0], right: 'edit' }))}><Type /> Title</button>
        {m?.kind === 'video' && m.hasAudio && !one?.muted && <button title="Put the sound on its own track" onClick={() => edit([{ op: 'clip.detach', id: one!.id }])}><Unlink /> Detach sound</button>}
        {linked ? <button title="Move and cut these on their own from now on (Ctrl+Shift+G)" onClick={() => group(false)}><Ungroup /> Ungroup</button> : sel.length > 1 && <button title="Move and cut these together (Ctrl+G)" onClick={() => group(true)}><Group /> Group</button>}
        <button title="Close every gap between clips" aria-label="Close gaps" onClick={() => edit([{ op: 'gaps.close' }])}><AudioLines /></button>
      </div>
      <span className="grow" />
      <div className="grp">
        {advanced && <button aria-pressed={ripple} title="Trimming moves everything after it on the track" onClick={() => set({ ripple: !ripple })}>Ripple</button>}
        <button aria-pressed={snap} title="Snap to edges, markers and the playhead. Hold Alt to skip" aria-label="Snap" onClick={() => set({ snap: !snap })}><Magnet /></button>
        <button title="Zoom out (-, or Ctrl and the mouse wheel)" aria-label="Zoom out" onClick={() => window.dispatchEvent(new CustomEvent('tl-zoom', { detail: 1 / 1.4 }))}><ZoomOut /></button>
        <button title="Show the whole edit (Shift+Z)" onClick={() => window.dispatchEvent(new CustomEvent('tl-zoom', { detail: 0 }))}>Fit</button>
        <button title="Zoom in (+, or Ctrl and the mouse wheel)" aria-label="Zoom in" onClick={() => window.dispatchEvent(new CustomEvent('tl-zoom', { detail: 1.4 }))}><ZoomIn /></button>
      </div>
    </div>
  )
}

/** V1 means little to a newcomer. Named tracks keep their name. */
const trackName = (t: Track, adv: boolean) => (adv || t.name !== t.id ? t.name : t.id.replace(/^V/, 'Video ').replace(/^A/, 'Sound '))

function TrackHead({ t, top }: { t: Track; top: number }) {
  const adv = useS((s) => s.settings.advanced)
  const [name, setName] = useState<string | null>(null)
  const put = (o: Record<string, unknown>) => edit([{ op: 'track.set', id: t.id, set: o }])
  return (
    <div className="thead" style={{ top, height: heightOf(t) }}>
      {name === null ? <span onDoubleClick={() => setName(t.name)} title="Double-click to rename">{trackName(t, adv)}</span>
        : <input autoFocus value={name} onChange={(e) => setName(e.target.value)} onBlur={() => { if (name.trim() && name !== t.name) put({ name: name.trim() }); setName(null) }} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Enter') e.currentTarget.blur(); if (e.key === 'Escape') setName(null) }} />}
      <div>
        {t.kind === 'video' && <button aria-pressed={t.hidden} aria-label={t.hidden ? 'Show track' : 'Hide track'} title={t.hidden ? 'Show' : 'Hide'} onClick={() => put({ hidden: !t.hidden })}>{t.hidden ? <EyeOff /> : <Eye />}</button>}
        <button aria-pressed={t.muted} aria-label={t.muted ? 'Unmute track' : 'Mute track'} title={t.muted ? 'Unmute' : 'Mute'} onClick={() => put({ muted: !t.muted })}>{t.muted ? <VolumeX /> : <Volume2 />}</button>
        <button aria-pressed={t.locked} aria-label={t.locked ? 'Unlock track' : 'Lock track'} title={t.locked ? 'Unlock' : 'Lock against changes, by you or an agent'} onClick={() => put({ locked: !t.locked })}>{t.locked ? <Lock /> : <LockOpen />}</button>
        {!t.clips.length && !['V1', 'A1'].includes(t.id) && <button aria-label="Remove track" title="Remove empty track" onClick={() => edit([{ op: 'track.remove', id: t.id }])}><Trash2 /></button>}
      </div>
    </div>
  )
}
export const stopTask = (id: string) => attempt(call('/api/tasks/stop', { id }))
export type { Project }
