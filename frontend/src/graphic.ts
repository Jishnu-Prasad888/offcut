import type { Clip, Field } from './types'

type Graphic = NonNullable<Clip['graphic']>

// Mirrors internal/graphic/fill.go: fields, sums and text widths.
const hole = /\{\{([^{}]*)\}\}/g
const un = (s: string) => s.replace(/&(amp|lt|gt|quot|#34|#39);/g, (_, k) => ({ amp: '&', lt: '<', gt: '>', quot: '"', '#34': '"', '#39': "'" })[k as string]!)
const esc = (s: string) => s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&#34;', "'": '&#39;' })[c]!)
const isNum = (s: string) => s.trim() !== '' && !isNaN(+s)
export function fields(svg: string): Field[] {
  const out: Field[] = []
  for (const m of svg.matchAll(hole)) {
    const x = un(m[1]), i = x.indexOf('|')
    if (i < 0) continue
    const name = x.slice(0, i).trim(), r = /^([-\d.]+)\|([-\d.]+)\.\.([-\d.]+)$/.exec(x.slice(i + 1)), d = r && isNum(r[1]) ? r[1] : x.slice(i + 1)
    if (!out.some((f) => f.name === name)) out.push({ name, default: d, kind: /^#[0-9a-f]{6}$/i.test(d) ? 'color' : isNum(d) ? 'number' : d.startsWith('media:') ? 'media' : 'text', ...(r && isNum(r[1]) ? { min: +r[2], max: +r[3] } : {}) })
  }
  return out
}
/** Code, rather than an SVG drawing. */
export const isScene = (src: string) => !/^\s*</.test(src)
/** Reads "m3@2.5*0.5": a file, where to start in it, and how fast to play it. Mirrors Source() in internal/scene/scene.go. */
export function source(v: string) {
  const m = /^(.*?)(?:@([\d.]+))?(?:\*([\d.]+))?$/.exec(v)!
  return { id: m[1], start: +(m[2] ?? 0) || 0, speed: Math.min(20, +(m[3] ?? 1) || 1) }
}
/** The words a graphic shows, to tell it from the others: its text fields, else its first text. */
const said = new WeakMap<Graphic, string>()
export function words(g: Graphic): string {
  let s = said.get(g)
  if (s === undefined) {
    const own = fields(g.svg).filter((f) => f.kind === 'text').map((f) => g.values[f.name] ?? f.default).filter((v) => /\p{L}/u.test(v))
    s = (own.length ? own.join(' ') : un((g.svg.match(/<text[^>]*>([\s\S]*?)<\/text>/)?.[1] ?? '').replace(/<[^>]*>|\{\{.*?\}\}/g, ' '))).replace(/\s+/g, ' ').trim()
    said.set(g, s)
  }
  return s
}
export function textWidth(s: string, font: string, size: number, widths: Record<string, Record<string, number>>) {
  const t = widths[font.endsWith('-bold') ? (widths[font] ? font : font.slice(0, -5) + '-regular') : font + '-regular'] ?? widths['sans-regular'] ?? {}
  let n = 0
  for (const ch of s) { const c = ch.codePointAt(0)!; if ((c >= 0x900 && c <= 0x902) || c === 0x93c || (c >= 0x941 && c <= 0x948) || c === 0x94d) continue; n += t[ch] ?? 600 }
  return (n * size) / 1000
}
export function fill(svg: string, values: Record<string, string>, w: number, h: number, end: number, widths: Record<string, Record<string, number>>) {
  const vars: Record<string, string> = {}
  for (const f of fields(svg)) { const v = values[f.name]; vars[f.name] = v === undefined || (f.kind === 'color' && !/^#[0-9a-f]{6}$/i.test(v)) || (f.kind === 'number' && !isNum(v)) ? f.default : v }
  const nums: Record<string, number> = { w, h, end }
  return svg.replace(hole, (_, raw: string) => {
    let x = un(raw)
    const bar = x.indexOf('|')
    if (bar >= 0) return esc(vars[x.slice(0, bar).trim()])
    x = x.trim()
    if (x in vars) return esc(vars[x])
    let i = 0
    const skip = () => { while (x[i] === ' ') i++ }
    const take = (c: string) => { skip(); if (x[i] === c) { i++; return true } return false }
    const word = (r: RegExp) => { skip(); const a = i; while (i < x.length && r.test(x[i])) i++; return x.slice(a, i) }
    const sum = (): number => { let v = prod(); for (;;) { if (take('+')) v += prod(); else if (take('-')) v -= prod(); else return v } }
    const prod = (): number => { let v = atom(); for (;;) { if (take('*')) v *= atom(); else if (take('/')) v /= atom(); else return v } }
    const atom = (): number => {
      if (take('-')) return -atom()
      if (take('(')) { const v = sum(); take(')'); return v }
      const n = word(/[0-9.]/)
      if (n) return +n
      const k = word(/\w/)
      if (k === 'width') { take('('); const f = word(/\w/); take(','); const s = sum(); take(','); const font = word(/[\w-]/); take(')'); return textWidth(vars[f] ?? '', font, s, widths) }
      if (k === 'max' || k === 'min') { take('('); let v = sum(); while (take(',')) v = Math[k](v, sum()); take(')'); return v }
      if (!k) { i = x.length; return NaN }
      return k in nums ? nums[k] : +vars[k]
    }
    const v = sum()
    return String(Math.round((isFinite(v) ? v : 0) * 1000) / 1000)
  }).replace(/font-family\s*(=\s*"|:\s*)([a-z]+)(-bold)?(?=["';,}])/g, (_, a, id, b) => `font-family${a}offcut-${id}-${b && widths[id + '-bold'] ? 'bold' : 'regular'}`)
}
