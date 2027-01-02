import type { Clip, Key } from './types'

// Mirrors Ease, At and Noise in the Go code, so preview and export move alike.
export const EASES = ['smooth', 'linear', 'in', 'out', 'overshoot', 'hold']
const ease = (k: string, p: number) => k === 'hold' ? 0 : k === 'smooth' ? p * p * (3 - 2 * p) : k === 'in' ? p * p : k === 'out' ? 1 - (1 - p) ** 2 : k === 'overshoot' ? 1 + 2.70158 * (p - 1) ** 3 + 1.70158 * (p - 1) ** 2 : p
export const base = (c: Clip, prop: string) => (prop === 'blur' ? c.color.blur : (c as any)[prop]) as number
export function at(c: Clip, prop: string, t: number): number {
  const ks = c.keys?.[prop]
  if (!ks?.length) return base(c, prop)
  if (t <= ks[0].t) return ks[0].v
  for (let i = 1; i < ks.length; i++) if (t < ks[i].t) { const a = ks[i - 1], b = ks[i]; return a.v + (b.v - a.v) * ease(a.ease, (t - a.t) / (b.t - a.t)) }
  return ks[ks.length - 1].v
}
// Mirrors internal/project/ramp.go: how much of its footage a clip has played at a share x of its length.
const area = (r: number[], x: number) => { let s = 0; const n = r.length - 1; for (let i = 0; i < n; i++) { const u = Math.min(1, x * n - i); if (u <= 0) break; s += (r[i] * u + ((r[i + 1] - r[i]) * u * u) / 2) / n } return s }
export const ramped = (c: Clip) => (c.ramp?.length ?? 0) > 1
/** Seconds of footage played when the clip has been on for t. */
export function played(c: Clip, t: number) {
  if (!ramped(c)) return t * c.speed
  const r = c.ramp!, x = t / c.duration, all = area(r, 1)
  return c.duration * c.speed * (x > 1 ? 1 + ((x - 1) * r[r.length - 1]) / all : area(r, Math.max(0, x)) / all)
}
export function rateAt(c: Clip, t: number) {
  if (!ramped(c)) return c.speed
  const r = c.ramp!, x = Math.min(1, Math.max(0, t / c.duration)) * (r.length - 1), i = Math.min(Math.floor(x), r.length - 2)
  return (c.speed * (r[i] + (r[i + 1] - r[i]) * (x - i))) / area(r, 1)
}
export const keyed = (c: Clip, prop: string) => !!c.keys?.[prop]?.length
export function putKey(ks: Key[] | undefined, t: number, v: number, frame: number): Key[] {
  const old = ks?.find((k) => Math.abs(k.t - t) < frame * 0.6)
  return [...(ks ?? []).filter((k) => k !== old), { t, v, ease: old?.ease ?? 'smooth' }].sort((a, b) => a.t - b.t)
}
export const noise = (n: number) => { const v = Math.sin(n * 127.1 + 11.7) * 43758.5453; return v - Math.floor(v) }
