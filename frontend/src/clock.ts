import { get, length, set } from './store'

// The playhead lives outside React: it moves 60 times a second and only a few
// elements follow it, so they are updated directly.
type F = (t: number, playing: boolean) => void
const subs = new Set<F>()
export const clock = { t: 0, playing: false, loop: false }
let last = 0, raf = 0, dirty = 0

function tick(now: number) {
  raf = 0
  if (clock.playing) {
    clock.t += (now - last) / 1000
    const r = clock.loop ? get().range : null
    const end = r ? r.to : length(get().project)
    if (clock.t >= end) {
      if (r) clock.t = r.from
      else { clock.t = end; clock.playing = false; emitPlay() }
    }
  }
  last = now
  subs.forEach((f) => f(clock.t, clock.playing))
  if (clock.playing || --dirty > 0) raf = requestAnimationFrame(tick)
}
/** Redraws for a moment, long enough for video elements to finish seeking. */
export function poke(frames = 40) {
  dirty = Math.max(dirty, frames)
  if (!raf) { last = performance.now(); raf = requestAnimationFrame(tick) }
}
export const onTick = (f: F) => { subs.add(f); poke(2); return () => { subs.delete(f) } }

const plays = new Set<() => void>()
export const onPlay = (f: () => void) => { plays.add(f); return () => { plays.delete(f) } }
export const isPlaying = () => clock.playing
const emitPlay = () => plays.forEach((f) => f())

export function seek(t: number) {
  const p = get().project
  const fps = p?.fps ?? 30
  clock.t = Math.max(0, Math.min(Math.round(t * fps) / fps, length(p)))
  if (get().source) set({ source: null })
  poke()
}
export function toggle(on = !clock.playing) {
  if (on && get().source) set({ source: null })
  if (on && clock.t >= length(get().project) - 0.02) clock.t = get().range?.from ?? 0
  if (on && length(get().project) === 0) return
  clock.playing = on
  if (!on) { const fps = get().project?.fps ?? 30; clock.t = Math.round(clock.t * fps) / fps }
  last = performance.now()
  emitPlay(); poke()
}
