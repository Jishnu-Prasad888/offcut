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
export const keyed = (c: Clip, prop: string) => !!c.keys?.[prop]?.length
export function putKey(ks: Key[] | undefined, t: number, v: number, frame: number): Key[] {
  const old = ks?.find((k) => Math.abs(k.t - t) < frame * 0.6)
  return [...(ks ?? []).filter((k) => k !== old), { t, v, ease: old?.ease ?? 'smooth' }].sort((a, b) => a.t - b.t)
}
export const noise = (n: number) => { const v = Math.sin(n * 127.1 + 11.7) * 43758.5453; return v - Math.floor(v) }
