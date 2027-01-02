import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Crosshair, Mic, Pause, Play, Repeat, SkipBack, SkipForward, StepBack, StepForward, X } from 'lucide-react'
import { clock, isPlaying, onPlay, onTick, poke, seek, toggle } from './clock'
import { clearLive, conn, edit, eff, findClip, findMedia, fmt, fresh, get, length, mediaUrl, set, setLive, smart, toast, useS } from './store'
import { at, keyed, played, putKey, rateAt } from './anim'
import { needsGL, Painter } from './gl'
import { fill as fillSVG, isScene } from './graphic'
import { SceneView } from './Scene'
import type { Clip, Font, Op, Media, Project, Track } from './types'
import { AskBox } from './AskBox'
import { NextStep } from './Start'
import { useSyncExternalStore } from 'react'
import { onPanesDone, panes } from './panes'

const clamp = (v: number, a = 0, b = 1) => Math.max(a, Math.min(b, v))
type Layer = { c: Clip; t: Track; to: number; dip: number; flash: boolean; push: string; pushFor: number }

/** Mirrors span() in internal/render/graph.go: a clip stays on under the next one's transition. */
function layersOf(p: Project): Layer[] {
  const out: Layer[] = []
  for (const t of [...p.tracks].reverse()) for (let i = 0; i < t.clips.length; i++) {
    const c = t.clips[i], n = t.clips[i + 1]
    let to = c.start + c.duration, dip = 0, push = '', pushFor = 0
    const how = n?.transition.type
    if (n && n.transition.type !== 'none' && n.transition.duration > 0 && Math.abs(n.start - to) < 0.6 / p.fps) {
      let d = Math.min(n.transition.duration, n.duration)
      if (how === 'dip-black' || how === 'flash') { d = Math.round((d / 2) * p.fps) / p.fps; dip = d }
      if (how === 'push-left' || how === 'push-up') { push = how; pushFor = d }
      to = n.start + d
    }
    out.push({ c, t, to, dip, flash: how === 'flash', push, pushFor })
  }
  return out
}

export function contentSize(c: Clip, m: Media | undefined, W: number, H: number) {
  if (!m?.width || !m.height || c.fit !== 'contain') return [W, H]
  const k = Math.min(W / m.width, H / m.height)
  return [m.width * k, m.height * k]
}

function motion(c: Clip, lt: number) {
  const p = clamp(lt / c.duration)
  switch (c.motion) {
    case 'zoom-in': return [1 + 0.15 * p, 0]
    case 'zoom-out': return [1.15 - 0.15 * p, 0]
    case 'pan-left': return [1.15, 0.075 * (1 - 2 * p)]
    case 'pan-right': return [1.15, -0.075 * (1 - 2 * p)]
  }
  return [1, 0]
}

/** CSS colour filters, in the order the renderer applies them. */
const grade = (c: Clip, u: number, blur = c.color.blur) => {
  const k = c.color
  return [
    k.temperature && `url("#warm-${c.id}")`, k.brightness !== 1 && `brightness(${k.brightness})`, k.contrast !== 1 && `contrast(${k.contrast})`,
    k.saturation !== 1 && `saturate(${k.saturation})`, k.hue && `hue-rotate(${k.hue}deg)`, k.sepia > 0 && `sepia(${k.sepia})`, blur > 0 && `blur(${blur * u}px)`,
  ].filter(Boolean).join(' ')
}
const Warm = ({ c }: { c: Clip }) => { const w = c.color.temperature; return w ? <svg width="0" height="0" style={{ position: 'absolute' }}><filter id={`warm-${c.id}`} colorInterpolationFilters="sRGB"><feColorMatrix values={`${1 + 0.2 * w} 0 0 0 0 0 ${1 + 0.03 * Math.abs(w)} 0 0 0 0 0 ${1 - 0.25 * w} 0 0 0 0 0 1 0`} /></filter></svg> : null }
const cropped = (c: Clip) => c.crop.left + c.crop.right + c.crop.top + c.crop.bottom > 0

/** The mask is drawn by the same Go code as the export. */
function maskStyle(c: Clip, w: number, h: number): React.CSSProperties {
  const st: React.CSSProperties = {}
  if (cropped(c)) st.clipPath = `inset(${c.crop.top * 100}% ${c.crop.right * 100}% ${c.crop.bottom * 100}% ${c.crop.left * 100}%)`
  if (c.mask.shape !== 'none' && w > 0) {
    const k = Math.min(1, 640 / Math.max(w, h)), q = `url("${conn.url}/api/mask?token=${conn.token}&w=${Math.max(2, Math.round(w * k))}&h=${Math.max(2, Math.round(h * k))}&m=${encodeURIComponent(JSON.stringify(c.mask))}&c=%7B%7D")`
    Object.assign(st, { maskImage: q, WebkitMaskImage: q, maskSize: '100% 100%', WebkitMaskSize: '100% 100%' })
  }
  return st
}

/** Clips whose own video cannot show a paused frame yet. The exporter's frame stands in for them. */
const unseen = new Set<string>()

const LayerView = ({ l, W, H, media, fonts, fps, end }: { l: Layer; end: number; W: number; H: number; media?: Media; fonts: Font[]; fps: number }) => {
  const wrap = useRef<HTMLDivElement>(null), box = useRef<HTMLDivElement>(null), inner = useRef<HTMLDivElement>(null), flash = useRef<HTMLDivElement>(null)
  const av = useRef<HTMLVideoElement | HTMLAudioElement>(null), still = useRef<HTMLImageElement>(null), cv = useRef<HTMLCanvasElement>(null), flat = useRef<HTMLCanvasElement>(null), art = useRef<{ time: (t: number) => void }>(null)
  const paint = useRef<Painter | null>(null)
  const drawn = useRef<{ sig: string; c: Clip | null; pt: Painter | null; left: number }>({ sig: '', c: null, pt: null, left: 0 })
  const live = useS((s) => s.live[l.c.id])
  const asset = useS((s) => (l.c.mediaId ? s.assets[l.c.mediaId] : undefined))
  const c = eff(l.c, live)
  const u = Math.min(W, H) / 1080
  const direct = media && /^(h264|vp8|vp9|av1)$/.test(media.codec ?? '')
  const src = media ? (asset?.proxy ? mediaUrl(media.id, 'proxy') : media.kind === 'image' || direct ? mediaUrl(media.id, 'source') : '') : ''
  const asked = useRef<[unknown, number, number]>([null, -1, 0]) // the last seek and its tries, so an inexact landing is not retried forever
  const ran = useRef(0) // when it was last playing
  // WebKit says a seek is done before the picture has changed, and a paused video can stay a step behind.
  // So while paused, the exact frame comes from the server and is drawn in the video's place.
  const exact = useRef<{ img: HTMLImageElement | null; key: string; want: string; busy: boolean; bad: string }>({ img: null, key: '', want: '', busy: false, bad: '' })
  useEffect(() => () => { unseen.delete(l.c.id) }, [l.c.id])
  const state = useRef({ c, l, W, H, u }); state.current = { c, l, W, H, u }
  const timed = media && media.kind !== 'image'
  // WebKit sometimes leaves a video black after it was loaded out of sight, so there every video is drawn by hand
  const spare = !needsGL(c) && WEBKIT && media?.kind === 'video' // only while paused; playing video paints fine and is quicker
  const gl = needsGL(c) || spare

  useEffect(() => {
    if (!gl || !cv.current) return
    const p = new Painter(cv.current, () => { drawn.current.left = 2; poke(4) })
    paint.current = p
    if (!p.gl) toast('Effects need WebGL, which is not available here. They will still be in the export.', 'error')
    poke()
    return () => { paint.current = null; p.free() }
  }, [gl])

  const load = (key: string) => {
    const x = exact.current
    x.want = key
    if (x.busy || x.key === key || x.bad === key) return
    x.busy = true
    const img = new Image()
    const done = (ok: boolean) => {
      x.busy = false
      if (ok && x.want) { x.img = img; x.key = key; drawn.current.left = 1; poke(3) } else if (!ok) x.bad = key
      if (x.want && x.want !== key) load(x.want) // the playhead moved on meanwhile: skip straight to where it is
    }
    img.crossOrigin = 'anonymous'
    img.onload = () => done(true); img.onerror = () => done(false)
    img.src = `${mediaUrl(l.c.mediaId!, 'still')}&t=${key}`
  }

  useEffect(() => onTick((t, playing) => {
    const { c, l, W, H, u } = state.current
    if (playing || !(WEBKIT && media?.kind === 'video')) { exact.current.img = null; exact.current.key = exact.current.want = exact.current.bad = '' }
    if (!playing && end > 0 && t >= end - 1e-3) t = end - 1 / fps // show the last frame, not black
    const lt = t - c.start
    const on = t >= c.start - 1e-4 && t < l.to - 1e-4
    const td = Math.min(c.transition.duration, c.duration), tr = td > 0 ? c.transition.type : 'none'
    const p = tr === 'none' ? 1 : clamp(lt / td)
    let op = clamp(at(c, 'opacity', lt)), bright = 1, white = 0, x = 0, y = 0, zoom = 1, clip = '', fog = 0, turn = 0
    if (c.fadeIn > 0) op *= clamp(lt / c.fadeIn)
    if (c.fadeOut > 0) op *= clamp((c.duration - lt) / c.fadeOut)
    if (l.dip > 0) { const d = clamp((lt - c.duration) / l.dip); if (l.flash) white = d; else bright *= 1 - d }
    const ease = Math.pow(1 - p, 3)
    let hidden = !on
    if (c.kind === 'adjust') { if (p < 1) op *= p }
    else if (p < 1) switch (tr) {
      case 'crossfade': op *= p; break
      case 'zoom': op *= p; zoom = 1.3 - 0.3 * p; break
      case 'blur': op *= p; fog = 40 * u * (1 - p) ** 2; break
      case 'spin': op *= p; turn = -120 * ease; zoom = 1 - 0.5 * ease; break
      case 'dip-black': case 'flash': if (p < 0.5) hidden = true; else if (tr === 'flash') white = 1 - (p - 0.5) * 2; else bright *= clamp((p - 0.5) * 2); break
      case 'slide-left': case 'push-left': x = W * ease; break
      case 'slide-right': x = -W * ease; break
      case 'slide-up': case 'push-up': y = H * ease; break
      case 'slide-down': y = -H * ease; break
      case 'wipe-right': clip = `inset(0 ${(1 - p) * 100}% 0 0)`; break
      case 'wipe-left': clip = `inset(0 0 0 ${(1 - p) * 100}%)`; break
      case 'circle': clip = `circle(${(p * Math.hypot(W, H) * 1.01) / 2}px at 50% 50%)`; break
    }
    if (l.push) { const e = 1 - Math.pow(1 - clamp((lt - c.duration) / l.pushFor), 3); if (l.push === 'push-left') x -= W * e; else y -= H * e }
    if (wrap.current) {
      const s = wrap.current.style
      s.visibility = hidden ? 'hidden' : 'visible'
      s.opacity = String(op); s.clipPath = clip
      s.transform = x || y ? `translate(${x}px,${y}px)` : ''
      s.filter = [bright < 1 && `brightness(${bright})`, fog > 0.2 && `blur(${fog}px)`].filter(Boolean).join(' ')
      if (flash.current) flash.current.style.opacity = String(white)
      const [mz, mx] = motion(c, lt)
      const shake = c.effects.reduce((v, e) => (e.type === 'shake' && !e.off ? e.amount : v), 0)
      const sx = shake * 0.012 * W * (Math.sin(lt * 17.3) + Math.sin(lt * 29.1 + 1.7)), sy = shake * 0.012 * W * (Math.sin(lt * 19.7 + 0.6) + Math.sin(lt * 31.3 + 2.9))
      if (box.current) box.current.style.transform = `translate(-50%,-50%) translate(${mx * box.current.offsetWidth + (at(c, 'x', lt) - c.x) * W + sx}px,${(at(c, 'y', lt) - c.y) * H + sy}px) scale(${(mz * zoom * (1 + 0.06 * shake) * at(c, 'scale', lt)) / c.scale}) rotate(${at(c, 'rotation', lt) + turn}deg)`
      if (keyed(c, 'blur')) { const f = grade(c, u, at(c, 'blur', lt)); if (c.kind === 'adjust') { s.backdropFilter = f; s.setProperty('-webkit-backdrop-filter', f) } else if (inner.current) inner.current.style.filter = f }
    }
    if (on || lt < 0) art.current?.time((c.in ?? 0) + Math.max(0, Math.floor(lt * fps + 0.01) / fps))
    // A scene plays live. Once it is paused, the picture comes from the exporter, with its motion blur
    if (c.graphic && isScene(c.graphic.svg)) { if (on && !playing) unseen.add(c.id); else unseen.delete(c.id) }
    const el = av.current
    if (el && timed) {
      const end = c.in + c.duration * c.speed
      const src = c.freeze ? c.in : c.reverse ? end - lt * c.speed - c.speed / fps : c.in + played(c, lt)
      const want = clamp(src, 0, Math.max(0, media!.duration - 0.04))
      const inside = on && src < media!.duration
      if (playing && inside && !c.freeze && !c.reverse) {
        asked.current = [null, -1, 0]; ran.current = performance.now()
        el.playbackRate = clamp(rateAt(c, lt), 0.07, 15)
        if (el.paused && el.readyState >= 2) { el.currentTime = want; el.play().catch(() => {}) }
        else if (!el.seeking && Math.abs(el.currentTime - want) > 0.18) el.currentTime = want
        let v = l.t.muted || l.t.hidden || c.muted ? 0 : at(c, 'volume', lt)
        const fi = Math.max(c.fadeIn, tr !== 'none' ? td : 0)
        if (fi > 0) v *= clamp(lt / fi)
        if (c.fadeOut > 0) v *= clamp((c.duration - lt) / c.fadeOut)
        if (lt > c.duration) v *= clamp(1 - (lt - c.duration) / Math.max(0.01, l.to - c.start - c.duration))
        el.volume = clamp(v); el.muted = v === 0
      } else {
        if (!el.paused) el.pause()
        const first = c.reverse && !c.freeze ? clamp(end - c.speed / fps, 0, media!.duration - 0.04) : c.in
        // Aim for the middle of a frame: on its edge, rounding can show the one before
        const fd = media!.kind === 'video' ? 1 / Math.min(60, media!.fps || fps) : 0
        const aim = (s: number) => (fd ? clamp((Math.floor(s / fd + 0.01) + 0.5) * fd, 0, Math.max(0, media!.duration - fd / 2)) : s)
        const target = lt < 0 ? aim(first) : aim(fd ? src : want) // before its turn, wait at the first frame
        if (WEBKIT && fd && on) load(target.toFixed(4))
        const [who, to, tries] = asked.current
        const fresh = who !== el || Math.abs(to - target) > 0.001
        const missed = !fresh && tries < 4 && Math.abs(el.currentTime - target) > (fd || 0.05) * 0.4
        if (!el.seeking && el.readyState >= 1 && (on || lt < 0) && (fresh || missed)) {
          if (performance.now() - ran.current < 80) poke(8) // a seek right after pausing can be lost while frames are still arriving
          else {
            asked.current = [el, target, fresh ? 0 : tries + 1]
            if (missed || Math.abs(el.currentTime - target) > 0.002) { el.currentTime = target; poke(20) }
          }
        }
      }
    }
    const pt = paint.current
    if (flat.current) { flat.current.style.visibility = playing ? 'hidden' : 'inherit'; if (cv.current && !spare) cv.current.style.opacity = playing ? '1' : '0' }
    if (spare && cv.current && el) { cv.current.style.visibility = 'hidden'; el.style.opacity = playing ? '1' : '0' }
    if (pt && on && box.current && !(spare && playing)) {
      const from = c.kind === 'color' ? c.fill! : media?.kind === 'image' ? still.current : exact.current.img ?? (el as HTMLVideoElement | null)
      const ok = typeof from === 'string' || (from instanceof HTMLVideoElement ? from.readyState >= 2 : from?.complete && from.naturalWidth)
      if (from && ok) {
        const bw = box.current.offsetWidth, k = Math.min(window.devicePixelRatio || 1, 1.5, 1280 / Math.max(bw, 1))
        const v = from instanceof HTMLVideoElement ? from : null
        const sig = [v ? v.currentTime : exact.current.key, lt, bw, u, k].join()
        const d = drawn.current, shown = `frame ${Math.floor(lt * fps + 0.01)} ${bw}` // while playing, once for each frame of the video and not of the screen
        if (playing ? d.sig !== shown || d.c !== c || d.pt !== pt || d.left > 0 : d.sig !== sig || d.c !== c || d.pt !== pt || d.left > 0) {
          if (playing) drawn.current = { sig: shown, c, pt, left: 0 }
          else drawn.current = { sig, c, pt, left: d.sig !== sig || d.c !== c || d.pt !== pt ? 2 : d.left - 1 } // a new frame can arrive a moment after the seek
          pt.draw(from, c, bw * k, box.current.offsetHeight * k, media?.width ?? 1, media?.height ?? 1, u * k, lt, fps)
          if (flat.current && !playing) { // WebKit puts a WebGL canvas on screen one drawing late. A plain one is on time
            const f = flat.current, g = cv.current!
            if (f.width !== g.width || f.height !== g.height) { f.width = g.width; f.height = g.height }
            const x = f.getContext('2d', { willReadFrequently: true })!
            x.clearRect(0, 0, f.width, f.height); x.drawImage(g, 0, 0)
          }
          if (media?.kind === 'video' && !playing && drawn.current.left === 0) { if (pt.blank()) unseen.add(c.id); else unseen.delete(c.id) }
        }
      }
    }
    if (media?.kind === 'video' && !playing) { if (!exact.current.img && (!el || (el as HTMLVideoElement).readyState < 2)) unseen.add(c.id); else if (!spare) unseen.delete(c.id) }
  }), [timed, media, fps, end, spare])
  useEffect(() => poke(8), [c, W, H, l.to])

  if (l.t.kind === 'audio' || media?.kind === 'audio')
    return media ? <audio ref={av as any} src={mediaUrl(media.id, asset?.proxy ? 'proxy' : 'source')} preload="auto" onLoadedMetadata={() => poke()} /> : null
  if (c.kind === 'adjust') {
    const f = grade(c, u)
    return <><Warm c={c} /><div ref={wrap} className="layer" style={{ visibility: 'hidden', backdropFilter: f, WebkitBackdropFilter: f, ...maskStyle(c, W, H) }} /></>
  }

  const [bw, bh] = contentSize(c, media, W, H)
  const w = bw * c.scale, h = bh * c.scale
  const fill = { width: '100%', height: '100%', objectFit: c.fit === 'cover' ? 'cover' : 'fill', transform: c.flipH && (!gl || spare) ? 'scaleX(-1)' : undefined, ...(gl ? { position: 'absolute', opacity: 0, pointerEvents: 'none' } : {}) } as React.CSSProperties
  const sh = c.effects.filter((e) => e.type === 'shadow' && !e.off).map((e) => `drop-shadow(${12 * u}px ${12 * u}px ${16 * u}px ${(e.color || '#000000') + Math.round(e.amount * 255).toString(16).padStart(2, '0')})`).join(' ')
  return (
    <div ref={wrap} className="layer" style={{ visibility: 'hidden', mixBlendMode: (c.blend === 'add' ? 'plus-lighter' : c.blend) as any }}>
      <Warm c={c} />
      <div ref={box} className="content" style={{ left: W / 2 + c.x * W, top: H / 2 + c.y * H, width: w, height: h, filter: sh, transform: 'translate(-50%,-50%)' }}>
        <div className="fillbox" style={maskStyle(c, w, h)}>
          <div ref={inner} className="fillbox" style={keyed(c, 'blur') ? undefined : { filter: grade(c, u) }}>
            {media?.kind === 'video' && (src ? <video ref={av as any} src={src} crossOrigin="anonymous" preload="auto" playsInline style={fill} onLoadedMetadata={() => poke()} onLoadedData={() => { drawn.current.left = 3; poke() }} onSeeked={() => { drawn.current.left = 3; poke(4) }} /> : <div className="preparing">Preparing preview</div>)}
            {media?.kind === 'image' && <img ref={still} src={src} crossOrigin="anonymous" style={fill} draggable={false} onLoad={() => { drawn.current.left = 2; poke() }} />}
            {asset?.missing && <div className="preparing">{media?.name} is missing</div>}
            {c.kind === 'color' && !gl && <div style={{ ...fill, background: c.fill }} />}
            {gl && <canvas ref={cv} style={{ width: '100%', height: '100%', display: 'block' }} />}
            {gl && WEBKIT && <canvas ref={flat} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%' }} />}
            {c.text && <TitleView c={c} w={w} u={u * c.scale} font={fonts.find((f) => f.id === c.text!.font) ?? fonts[0]} />}
            {c.graphic && (isScene(c.graphic.svg) ? <SceneView ref={art} id={c.id} g={c.graphic} W={W / u} H={H / u} end={c.graphic.length || c.duration} fps={fps} px={W * Math.min(window.devicePixelRatio || 1, 1.5)} /> : <GraphicView ref={art} c={c} W={W / u} H={H / u} />)}
          </div>
        </div>
      </div>
      <div ref={flash} className="flashw" />
    </div>
  )
}

/** When nothing in a drawing moves any more. Mirrors anim.stop() in internal/graphic/svg.go. */
function endOf(svg: SVGSVGElement | null) {
  const sec = (s: string | null) => (parseFloat(s ?? '') || 0) / (/ms\s*$/.test(s ?? '') ? 1000 : 1)
  let end = 0
  svg?.querySelectorAll('animate,animateTransform,set').forEach((a) => {
    const n = a.getAttribute('repeatCount')
    end = Math.max(end, sec(a.getAttribute('begin')) + (n === 'indefinite' ? Infinity : sec(a.getAttribute('dur')) * (parseFloat(n ?? '') || 1)))
  })
  return end + 0.1
}

/** Plays an SVG in step with the playhead. A shadow root keeps its ids and styles to itself. */
const GraphicView = forwardRef(function GraphicView({ c, W, H }: { c: Clip; W: number; H: number }, ref: React.Ref<{ time: (t: number) => void }>) {
  const host = useRef<HTMLDivElement>(null), svg = useRef<SVGSVGElement | null>(null)
  const at = useRef(-1), still = useRef(Infinity) // the time it shows, and when its last animation ends
  const widths = useS((s) => s.widths)
  const g = c.graphic!
  const html = useMemo(() => fillSVG(g.svg, g.values, W, H, g.length || c.duration, widths), [g.svg, g.values, W, H, g.length, c.duration, widths])
  useLayoutEffect(() => {
    const r = host.current!.shadowRoot ?? host.current!.attachShadow({ mode: 'open' })
    r.innerHTML = html // checked by the server: no scripts, events or outside links
    const el = r.querySelector('svg')
    svg.current = el
    if (el) { el.setAttribute('width', '100%'); el.setAttribute('height', '100%'); el.style.display = 'block'; el.pauseAnimations?.() }
    at.current = -1; still.current = endOf(el)
    poke(4)
  }, [html])
  useImperativeHandle(ref, () => ({ time: (t) => { const e = svg.current; t = Math.min(t, still.current); if (t === at.current) return; at.current = t; if (e?.setCurrentTime) { e.pauseAnimations(); e.setCurrentTime(t + 1e-6) } } }), [])
  return <div ref={host} className="fillbox" />
})

function TitleView({ c, w, u, font }: { c: Clip; w: number; u: number; font?: Font }) {
  const t = c.text!, fs = t.size * u, lh = fs * t.lineHeight
  const bold = t.bold && !!font?.bold
  const m = (bold ? font!.bold : font?.regular) ?? [1, 0.3]
  const lines = t.content.split('\n')
  const line = (box: boolean) => lines.map((ln, i) => (
    <div key={i} style={{ height: lh, clipPath: box && lines.length > 1 ? `inset(${i ? 0 : -999}px -999px ${i < lines.length - 1 ? 0 : -999}px -999px)` : undefined, padding: `0 ${t.align === 'center' ? 0 : w * 0.05}px`, display: 'flex', alignItems: 'center', justifyContent: t.align === 'left' ? 'flex-start' : t.align === 'right' ? 'flex-end' : 'center' }}>
      <span style={{
        whiteSpace: 'pre', lineHeight: `${(m[0] + m[1]) * fs}px`, flex: 'none',
        ...(box ? { color: 'transparent', visibility: ln.trim() ? undefined : 'hidden', background: t.boxColor + Math.round(t.boxOpacity * 255).toString(16).padStart(2, '0'), padding: fs * 0.18, margin: -fs * 0.18 }
          : { color: t.color, WebkitTextStroke: t.outline > 0 ? `${t.outline * 2 * u}px ${t.outlineColor}` : undefined, paintOrder: 'stroke fill', textShadow: t.shadow ? `${fs * 0.035}px ${fs * 0.035}px 0 rgba(0,0,0,.55)` : undefined }),
      }}>{ln || ' '}</span>
    </div>
  ))
  const st = { fontFamily: `"offcut-${t.font}-${bold ? 'bold' : 'regular'}"`, fontSize: fs } as const
  return <>{t.box && <div className="title" style={st}>{line(true)}</div>}<div className="title" style={st}>{line(false)}</div></>
}

export function FontFaces() {
  const fonts = useS((s) => s.fonts)
  return <style>{fonts.flatMap((f) => ['regular', ...(f.bold ? ['bold'] : [])].map((w) => `@font-face{font-family:"offcut-${f.id}-${w}";src:url("/fonts/${f.id}-${w}.ttf");font-display:block}`)).join('')}</style>
}

/** Drag to move, corner to resize. */
function Handles({ W, H }: { W: number; H: number }) {
  const id = useS((s) => (s.sel.length === 1 && s.tool !== 'point' ? s.sel[0] : ''))
  const p = useS((s) => s.project)
  const live = useS((s) => (id ? s.live[id] : undefined))
  const [vis, setVis] = useState(false)
  const [now, setNow] = useState(0)
  const hit = id ? findClip(p, id) : undefined
  useEffect(() => onTick((t) => { setVis(!!hit && t >= hit.clip.start - 1e-4 && t < hit.clip.start + hit.clip.duration); if (hit && Object.keys(hit.clip.keys).length) setNow(t) }), [hit])
  if (!hit || hit.track.kind === 'audio' || !vis || hit.track.locked) return null
  const raw = eff(hit.clip, live), lt = now - raw.start, m = findMedia(p, raw.mediaId)
  if (raw.kind === 'adjust') return null
  const c = { ...raw, x: at(raw, 'x', lt), y: at(raw, 'y', lt), scale: at(raw, 'scale', lt), rotation: at(raw, 'rotation', lt) }
  let [w, h] = contentSize(c, m, W, H)
  w *= c.scale; h *= c.scale
  if (c.text) { // hug the words instead of the whole frame
    const u = (Math.min(W, H) / 1080) * c.scale
    h = c.text.content.split('\n').length * c.text.size * c.text.lineHeight * u
    w = Math.min(w, Math.max(...c.text.content.split('\n').map((l) => l.length)) * c.text.size * 0.6 * u + 20)
  }
  const start = (e: React.PointerEvent, size: boolean) => {
    e.preventDefault(); e.stopPropagation()
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const r = el.closest('.stage')!.getBoundingClientRect()
    const cx = r.left + W / 2 + c.x * W, cy = r.top + H / 2 + c.y * H
    const d0 = Math.hypot(e.clientX - cx, e.clientY - cy), x0 = e.clientX, y0 = e.clientY
    let patch: Partial<Clip> = {}
    const mv = (ev: PointerEvent) => {
      if (size) patch = { scale: Math.round(clamp((c.scale * Math.hypot(ev.clientX - cx, ev.clientY - cy)) / Math.max(d0, 1), 0.05, 10) * 100) / 100 }
      else {
        let x = c.x + (ev.clientX - x0) / W, y = c.y + (ev.clientY - y0) / H
        if (Math.abs(x) < 0.012) x = 0
        if (Math.abs(y) < 0.012) y = 0
        patch = { x: Math.round(x * 1000) / 1000, y: Math.round(y * 1000) / 1000 }
      }
      const k: Partial<Clip> = {}, keys: any = {}
      for (const [n, v] of Object.entries(patch)) if (keyed(raw, n)) keys[n] = putKey(raw.keys[n], Math.max(0, lt), v as number, 1 / p!.fps); else (k as any)[n] = v
      if (Object.keys(keys).length) k.keys = keys
      setLive(id, k)
    }
    const up = async () => {
      el.removeEventListener('pointermove', mv)
      const plain = Object.fromEntries(Object.entries(patch).filter(([n]) => !keyed(raw, n)))
      const ops = Object.entries(patch).filter(([n]) => keyed(raw, n)).map(([n, v]) => ({ op: 'key.put', id, kind: n, at: Math.max(0, lt), value: v }) as Op)
      if (Object.keys(plain).length) ops.push({ op: 'clip.set', id, set: plain })
      if (ops.length) await edit(ops, size ? 'Resize' : 'Reposition')
      clearLive(id)
    }
    el.addEventListener('pointermove', mv)
    el.addEventListener('pointerup', up, { once: true })
  }
  return (
    <div className="handles" style={{ left: W / 2 + c.x * W, top: H / 2 + c.y * H, width: w, height: h, transform: `translate(-50%,-50%) rotate(${c.rotation}deg)` }} onPointerDown={(e) => start(e, false)}>
      {(live?.x ?? live?.y) !== undefined && c.x === 0 && <i className="guide v" />}
      {['nw', 'ne', 'sw', 'se'].map((k) => <b key={k} className={k} onPointerDown={(e) => start(e, true)} />)}
    </div>
  )
}

const WEBKIT = /AppleWebKit/.test(navigator.userAgent) && !/Chrome|Chromium/.test(navigator.userAgent)
/** A paused frame from the exporter, for what the preview cannot show itself: a video that is not ready or drew nothing, and in WebKit
 *  blending or filtering over video. */
function ExactFrame({ p, layers }: { p: Project; layers: Layer[] }) {
  const [img, setImg] = useState<{ url: string; key: string } | null>(null)
  const [key, setKey] = useState('')
  const rev = useS((s) => s.rev), busy = useS((s) => Object.keys(s.live).length > 0)
  useEffect(() => onTick((t, playing) => {
    const need = !playing && layers.some((l) => (unseen.has(l.c.id) || (WEBKIT && (l.c.blend !== 'normal' || l.c.kind === 'adjust'))) && l.t.kind === 'video' && !l.t.hidden && t >= l.c.start - 1e-4 && t < l.to - 1e-4)
    setKey(need ? `${rev}@${t.toFixed(4)}` : '')
  }), [layers, rev])
  useEffect(() => {
    if (!key || busy) return
    const stop = new AbortController()
    const h = setTimeout(async () => {
      try {
        const r = await fetch(`${conn.url}/api/frame?t=${key.split('@')[1]}&token=${conn.token}`, { signal: stop.signal })
        if (r.ok) setImg({ url: URL.createObjectURL(await r.blob()), key })
      } catch { /* moved on */ }
    }, 180)
    return () => { clearTimeout(h); stop.abort() }
  }, [key, busy, p])
  useEffect(() => () => { if (img) URL.revokeObjectURL(img.url) }, [img])
  return img && img.key === key && !busy ? <img className="exact" src={img.url} alt="" /> : null
}

export const usePlaying = () => useSyncExternalStore(onPlay, isPlaying)

export function Monitor() {
  const source = useS((s) => s.source)
  return source ? <SourceMonitor key={source} id={source} /> : <EditMonitor />
}

function Record() {
  const on = useS((s) => s.recording)
  const go = async () => {
    if (on) { set({ recording: false }); toggle(false); const r = await smart('record-stop'); if (r?.id) { set({ sel: [r.id] }); toast('Your voice is on the timeline, cleaned up. Turn that off under Sound if you prefer it raw.') } return }
    const t = clock.t
    if (await smart('record', { at: t })) { set({ recording: true }); toggle(true) }
  }
  return <button className={on ? 'rec' : ''} aria-pressed={on} title={on ? 'Stop recording' : 'Record your voice from the playhead'} aria-label={on ? 'Stop recording' : 'Record voice'} onClick={go}><Mic /></button>
}

/** The whole video as one bar. Drag it and the picture follows. */
function Scrub({ p, len }: { p: Project; len: number }) {
  const bar = useRef<HTMLDivElement>(null), fill = useRef<HTMLDivElement>(null), knob = useRef<HTMLElement>(null), tip = useRef<HTMLSpanElement>(null)
  useEffect(() => onTick((t) => {
    const k = clamp(t / len)
    if (fill.current) fill.current.style.transform = `scaleX(${k})`
    if (knob.current) knob.current.style.left = `${k * 100}%`
    bar.current?.setAttribute('aria-valuenow', t.toFixed(2)); bar.current?.setAttribute('aria-valuetext', fmt(t, p.fps))
  }), [len, p.fps])
  const cuts = useMemo(() => [...new Set(p.tracks.filter((t) => t.kind === 'video' && !t.hidden).flatMap((t) => t.clips.filter((c) => c.kind === 'media').map((c) => c.start)))].filter((t) => t > 0 && t < len), [p, len])
  const when = (x: number) => { const r = bar.current!.getBoundingClientRect(); return clamp((x - r.left) / r.width) * len }
  const down = (e: React.PointerEvent) => {
    if (e.button) return
    const el = bar.current!
    el.setPointerCapture(e.pointerId)
    toggle(false); seek(when(e.clientX))
    const mv = (ev: PointerEvent) => seek(when(ev.clientX))
    const up = () => { el.removeEventListener('pointermove', mv); el.removeEventListener('pointerup', up); el.removeEventListener('pointercancel', up) }
    el.addEventListener('pointermove', mv); el.addEventListener('pointerup', up); el.addEventListener('pointercancel', up)
  }
  const hover = (e: React.PointerEvent) => { if (tip.current) { const t = when(e.clientX); tip.current.textContent = fmt(t, p.fps); tip.current.style.left = `${clamp(t / len, 0.04, 0.96) * 100}%` } }
  return <div className="scrub" ref={bar} role="slider" tabIndex={0} aria-label="Position in the video" aria-valuemin={0} aria-valuemax={len} onPointerDown={down} onPointerMove={hover}>
    <div className="scrubline"><div ref={fill} />{cuts.map((t) => <i key={t} style={{ left: `${(t / len) * 100}%` }} />)}</div>
    <b ref={knob} /><span ref={tip} />
  </div>
}

function EditMonitor() {
  const p = useS((s) => s.project)!
  const fonts = useS((s) => s.fonts)
  const tool = useS((s) => s.tool), region = useS((s) => s.region)
  const area = useRef<HTMLDivElement>(null), stage = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState([640, 360])
  const [near, setNear] = useState(0)
  const [loop, setLoop] = useState(false)
  const time = useRef<HTMLSpanElement>(null)
  const playing = usePlaying()

  useLayoutEffect(() => {
    const fit = () => {
      const r = area.current!.getBoundingClientRect()
      const k = Math.min((r.width - 24) / p.width, (r.height - 16) / p.height)
      const w = Math.max(80, Math.floor(p.width * k)), h = Math.max(45, Math.floor(p.height * k)), st = stage.current!
      if (panes.moving) { st.style.transform = `scale(${w / st.offsetWidth})`; return } // stretch what is there; draw it sharp when the drag ends
      st.style.transform = ''
      setSize((v) => (v[0] === w && v[1] === h ? v : [w, h]))
    }
    fit()
    const o = new ResizeObserver(fit)
    o.observe(area.current!)
    const off = onPanesDone(fit)
    return () => { o.disconnect(); off() }
  }, [p.width, p.height])
  useEffect(() => { let shown = 0; return onTick((t, playing) => {
    if (time.current && (!playing || performance.now() - shown > 66)) { shown = performance.now(); time.current.textContent = fmt(t, p.fps) }
    setNear(Math.floor(t * 2) / 2) // which clips to keep loaded, checked twice a second
  }) }, [p.fps])
  useEffect(() => { clock.loop = loop }, [loop])

  const all = useMemo(() => layersOf(p), [p])
  const show = all.filter((l) => l.c.start < near + 3 && l.to > near - (playing ? 0.2 : 3) && !(l.t.hidden && l.t.kind === 'video'))
  const [W, H] = size
  const len = length(p)

  const point = (e: React.PointerEvent) => {
    if (tool !== 'point') return
    e.preventDefault()
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const r = el.getBoundingClientRect(), f = (ev: { clientX: number; clientY: number }) => [clamp((ev.clientX - r.left) / W), clamp((ev.clientY - r.top) / H)]
    const [x0, y0] = f(e)
    const mv = (ev: PointerEvent) => { const [x, y] = f(ev); set({ region: { X: Math.min(x, x0), Y: Math.min(y, y0), W: Math.abs(x - x0), H: Math.abs(y - y0) } }) }
    el.addEventListener('pointermove', mv)
    el.addEventListener('pointerup', () => {
      el.removeEventListener('pointermove', mv)
      const g = get().region
      if (!g || g.W < 0.02 || g.H < 0.02) set({ region: { X: clamp(x0 - 0.06, 0, 0.88), Y: clamp(y0 - 0.06, 0, 0.88), W: 0.12, H: 0.12 } })
    }, { once: true })
  }

  return (
    <section className="monitor" aria-label="Preview">
      <div className="screen" ref={area}>
        <div ref={stage} className={'stage' + (tool === 'point' ? ' pointing' : '')} style={{ width: W, height: H }} onPointerDown={point}>
          <div className="picture">
            {show.map((l) => <LayerView key={l.c.id} l={l} W={W} H={H} media={findMedia(p, l.c.mediaId)} fonts={fonts} fps={p.fps} end={len} />)}
            <ExactFrame p={p} layers={show} />
          </div>
          <div className="hclip"><Handles W={W} H={H} /></div>
          {region && <div className="region" style={{ left: region.X * W, top: region.Y * H, width: region.W * W, height: region.H * H }} />}
          {region && region.W > 0.02 && (
            <div className="askspot" style={{ left: clamp(region.X * W, 0, Math.max(0, W - 340)), top: region.Y * H > 60 ? region.Y * H - 50 : (region.Y + region.H) * H + 8 }}>
              <AskBox scope={{ region, at: clock.t, clips: get().sel }} hint="What should change here?" auto onClose={() => set({ region: null, tool: 'select' })} />
            </div>
          )}
          {len === 0 && <div className="empty" onPointerDown={(e) => e.stopPropagation()}><NextStep /></div>}
        </div>
      </div>
      {len > 0 && <Scrub p={p} len={len} />}
      <div className="transport">
        <span className="tc" ref={time}>00:00:00</span>
        <div className="keys">
          <button title="Go to start (Home)" onClick={() => seek(0)}><SkipBack /></button>
          <button title="Back one frame (Left)" onClick={() => seek(clock.t - 1 / p.fps)}><StepBack /></button>
          <button className="play" title={playing ? 'Pause (Space)' : 'Play (Space)'} onClick={() => toggle()}>{playing ? <Pause /> : <Play />}</button>
          <button title="Forward one frame (Right)" onClick={() => seek(clock.t + 1 / p.fps)}><StepForward /></button>
          <button title="Go to end (End)" onClick={() => seek(len)}><SkipForward /></button>
          <Record />
          <button title="Repeat the selected time" aria-pressed={loop} onClick={() => setLoop(!loop)}><Repeat /></button>
        </div>
        <button className="pointbtn" aria-label="Point at picture" aria-pressed={tool === 'point'} title="Draw a box on the picture and say what to change (P)" onClick={() => { toggle(false); set({ tool: tool === 'point' ? 'select' : 'point', region: null }) }}><Crosshair /><span>Point at picture</span></button>
        <span className="tc dim">{fmt(len, p.fps)}</span>
      </div>
    </section>
  )
}

/** Watch one source file, pick a part, add it. */
function SourceMonitor({ id }: { id: string }) {
  const p = useS((s) => s.project)!
  const m = findMedia(p, id), asset = useS((s) => s.assets[id])
  const el = useRef<HTMLVideoElement>(null), bar = useRef<HTMLDivElement>(null), head = useRef<HTMLDivElement>(null), tc = useRef<HTMLSpanElement>(null)
  const [io, setIO] = useState<[number, number]>([0, m?.duration ?? 0])
  const [play, setPlay] = useState(false)
  useEffect(() => { setIO([0, m?.duration ?? 0]); setPlay(false) }, [id, m?.duration])
  useEffect(() => {
    let r = 0
    const f = () => {
      const t = el.current?.currentTime ?? 0
      if (head.current && m) head.current.style.left = `${(t / m.duration) * 100}%`
      if (tc.current) tc.current.textContent = fmt(t, p.fps)
      if (el.current && !el.current.paused && t >= io[1] - 0.02) el.current.pause()
      r = requestAnimationFrame(f)
    }
    f()
    return () => cancelAnimationFrame(r)
  }, [m, p.fps, io])
  if (!m) return null
  const add = async (mode: 'end' | 'here') => {
    const op: any = { op: 'clip.add', media: id }
    if (m.kind !== 'image') { op.in = io[0]; op.out = io[1] }
    if (mode === 'here') { op.at = clock.t; op.mode = 'insert' }
    const r = await edit([op])
    if (r) set({ source: null, sel: fresh(r[0]) })
  }
  const drag = (which: 'in' | 'out' | 'head') => (e: React.PointerEvent) => {
    e.preventDefault(); e.stopPropagation()
    const r = bar.current!.getBoundingClientRect(), tg = e.currentTarget as HTMLElement
    tg.setPointerCapture(e.pointerId)
    const mv = (ev: { clientX: number }) => {
      const t = clamp((ev.clientX - r.left) / r.width) * m.duration
      if (el.current) el.current.currentTime = t
      if (which === 'in') setIO((v) => [Math.min(t, v[1] - 0.1), v[1]])
      if (which === 'out') setIO((v) => [v[0], Math.max(t, v[0] + 0.1)])
    }
    mv(e)
    tg.addEventListener('pointermove', mv as any)
    tg.addEventListener('pointerup', () => tg.removeEventListener('pointermove', mv as any), { once: true })
  }
  const src = mediaUrl(id, asset?.proxy ? 'proxy' : 'source')
  return (
    <section className="monitor" aria-label="Source preview">
      <div className="screen">
        {m.kind === 'image' ? <img className="srcview" src={src} /> : <video ref={el} className="srcview" src={src} onPlay={() => setPlay(true)} onPause={() => setPlay(false)} />}
        <button className="closesrc" onClick={() => set({ source: null })} title="Back to the edit"><X /></button>
      </div>
      {m.kind !== 'image' && (
        <div className="iobar" ref={bar} onPointerDown={drag('head')}>
          <div className="iorange" style={{ left: `${(io[0] / m.duration) * 100}%`, right: `${100 - (io[1] / m.duration) * 100}%` }}>
            <b className="l" title="Start here" onPointerDown={drag('in')} /><b className="r" title="End here" onPointerDown={drag('out')} />
          </div>
          <div className="iohead" ref={head} />
        </div>
      )}
      <div className="transport">
        <span className="tc" ref={tc} />
        <div className="keys">{m.kind !== 'image' && <button className="play" title="Play the chosen part" onClick={() => { const v = el.current!; if (play) v.pause(); else { if (v.currentTime >= io[1] - 0.05 || v.currentTime < io[0]) v.currentTime = io[0]; v.play() } }}>{play ? <Pause /> : <Play />}</button>}</div>
        <button onClick={() => add('here')}>Insert at playhead</button>
        <button className="go" onClick={() => add('end')}>Add to end</button>
      </div>
    </section>
  )
}
