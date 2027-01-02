import { useEffect, useImperativeHandle, useRef, useState } from 'react'
import { clock, poke } from './clock'
import { conn, findMedia, get, mediaUrl, useS } from './store'
import { fields, source } from './graphic'
import type { Graphic } from './types'

type Input = { name: string; id: string; start: number; speed: number; dur: number; kind: string; el?: HTMLVideoElement; pic?: HTMLImageElement; key: string; busy?: boolean }
export type Timed = { time: (t: number) => void }

/** Splits a scene's fields into what its code reads and the footage it shows. Mirrors Values() in internal/scene/scene.go. */
function values(g: Graphic) {
  const vals: Record<string, string | number> = {}, media: Record<string, string> = {}
  for (const f of fields(g.svg)) {
    const v = g.values[f.name] ?? f.default
    if (f.kind === 'media') media[f.name] = v.replace(/^media:/, '')
    else vals[f.name] = f.kind === 'number' ? (v.trim() !== '' && isFinite(+v) ? +v : +f.default) : v
  }
  return { vals, media }
}

/** Runs a scene in its sandbox. The page around it only ever sends times and pictures in, and hears "ready", "done" and errors back. */
export function SceneView({ id, g, W, H, end, fps, px, live, ref }: { id: string; g: Graphic; W: number; H: number; end: number; fps: number; px: number; live?: boolean; ref?: React.Ref<Timed> }) {
  const frame = useRef<HTMLIFrameElement>(null), ready = useRef(false), busy = useRef(0), shown = useRef(''), inputs = useRef<Input[]>([])
  const [up, setUp] = useState(0), [bad, setBad] = useState('')
  const assets = useS((s) => s.assets), rev = useS((s) => s.rev)
  const { vals, media } = values(g), sig = JSON.stringify([vals, Object.keys(media)]), feeds = JSON.stringify(media)
  const k = Math.min(1280, Math.max(160, px)) / W

  useEffect(() => {
    const hear = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow) return
      const m = e.data
      if (m.hello) setUp((n) => n + 1)
      if (m.ready) { ready.current = true; busy.current = 0; shown.current = ''; setBad(''); poke(4) }
      if (m.done !== undefined) { busy.current = 0; if (!clock.playing && !live) poke(2) }
      if (m.error) { busy.current = 0; setBad(String(m.error)) }
    }
    addEventListener('message', hear)
    return () => removeEventListener('message', hear)
  }, [])
  useEffect(() => {
    if (!up) return
    const h = setTimeout(() => {
      ready.current = false
      for (const i of inputs.current) i.key = ''
      frame.current?.contentWindow?.postMessage({ init: { code: g.svg, values: vals, inputs: Object.keys(media), fonts: Object.keys(get().widths), w: W, h: H, k, end, fps, base: conn.url, pixels: false } }, '*')
    }, 120)
    return () => clearTimeout(h)
  }, [up, g.svg, sig, W, H, Math.round(k * 8), end, fps])
  useEffect(() => {
    const list: Input[] = []
    for (const [name, v] of Object.entries(media)) {
      const s = source(v), m = findMedia(get().project, s.id)
      if (!m || m.kind === 'audio') continue
      const i: Input = { name, ...s, dur: m.duration, kind: m.kind, key: '' }, url = mediaUrl(m.id, assets[m.id]?.proxy ? 'proxy' : 'source')
      if (m.kind === 'image') { i.pic = new Image(); i.pic.crossOrigin = 'anonymous'; i.pic.onload = () => { shown.current = ''; poke(4) }; i.pic.src = url }
      else { i.el = document.createElement('video'); i.el.crossOrigin = 'anonymous'; i.el.muted = true; i.el.preload = 'auto'; i.el.playsInline = true; i.el.src = url }
      list.push(i)
    }
    inputs.current = list; shown.current = ''; poke(8)
    return () => list.forEach((i) => { i.el?.pause(); i.el?.removeAttribute('src'); i.el?.load() })
  }, [feeds, rev === 0, Object.keys(media).map((n) => assets[source(media[n]).id]?.proxy).join()])

  /** New pictures for this moment: from the video while it plays, and exact ones from the server while paused. */
  const pictures = async (t: number, playing: boolean) => {
    const out: Record<string, ImageBitmap> = {}
    await Promise.all(inputs.current.map(async (i) => {
      const at = Math.min(i.start + t * i.speed, Math.max(0, i.dur - 0.05))
      try {
        if (i.pic) { if (i.key !== 'done' && i.pic.complete && i.pic.naturalWidth) { out[i.name] = await createImageBitmap(i.pic); i.key = 'done' } return }
        const el = i.el!
        if (playing) {
          el.playbackRate = Math.max(0.1, Math.min(8, i.speed))
          if (el.paused) { el.currentTime = at; el.play().catch(() => {}) } else if (!el.seeking && Math.abs(el.currentTime - at) > 0.25) el.currentTime = at
          const key = String(el.currentTime)
          if (el.readyState >= 2 && !el.seeking && key !== i.key) { out[i.name] = await createImageBitmap(el); i.key = key }
        } else {
          el.pause()
          const key = '=' + at.toFixed(3)
          if (key === i.key) return
          const r = await fetch(`${mediaUrl(i.id, 'still')}&t=${at.toFixed(4)}`)
          if (r.ok) { out[i.name] = await createImageBitmap(await r.blob()); i.key = key }
        }
      } catch { /* this picture is not ready; the last one stays */ }
    }))
    return out
  }
  const draw = async (t: number) => {
    const playing = live || clock.playing, key = t.toFixed(4) + (playing ? '' : '=')
    if (!ready.current || key === shown.current || performance.now() - busy.current < 3000) return
    busy.current = performance.now(); shown.current = key
    const frames = await pictures(t, playing)
    frame.current?.contentWindow?.postMessage({ draw: { n: 0, t, frames } }, '*', Object.values(frames))
  }
  const last = useRef(draw); last.current = draw
  useImperativeHandle(ref, () => ({ time: (t) => { last.current(t) } }), [])
  return <>
    <iframe ref={frame} title="Scene" data-scene={id} sandbox="allow-scripts" src={`${conn.url}/scene/frame`} tabIndex={-1} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', border: 0, pointerEvents: 'none', colorScheme: 'normal', background: 'transparent' }} />
    {bad && <div className="preparing">This scene has a mistake: {bad}</div>}
  </>
}
