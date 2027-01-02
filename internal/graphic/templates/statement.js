// A sentence lands word by word, each in its own way
// {{text|Most people watch. A few make things.}} {{back|#f2efe8}} {{ink|#14130f}} {{accent|#ff3b1f}} {{pace|0.34|0.15..1}}
finish({ blur: 12, grain: 0.12 })
const words = v.text.split(/\s+/).filter(Boolean), shots = []
let i = 0
while (i < words.length) { // one, two or three words to a shot, never across the end of a sentence
  let n = 1 + Math.floor(rand(i, 3) * 3)
  for (let j = 0; j < n - 1; j++) if (/[.!?,]$/.test(words[i + j] ?? '')) n = j + 1
  shots.push(words.slice(i, i + n)); i += n
}
const fitPace = Math.min(v.pace, (end - 0.7) / words.length); let w0 = 0
const faces = ['anton', 'playfair-bold', 'bricolage-bold', 'archivo', 'anton']
for (const [n, s] of shots.entries()) {
  s.from = w0 * fitPace; w0 += s.length; s.to = n === shots.length - 1 ? end + 1 : w0 * fitPace; s.dark = n % 3 === 1; s.hot = n % 3 === 2
  s.set = type(s.join(H > W ? '\n' : s.join(' ').length > 11 ? '\n' : ' '), { font: faces[n % faces.length], size: 420, width: W * 0.84, fit: true, leading: 0.98, color: s.dark ? v.back : s.hot ? '#ffffff' : v.ink })
  if (s.set.height > H * 0.8) s.set = type(s.join('\n'), { font: faces[n % faces.length], size: (s.set.size * H * 0.8) / s.set.height, leading: 0.98, color: s.dark ? v.back : s.hot ? '#ffffff' : v.ink })
}
function draw(t) {
  const n = shots.findIndex((s) => t < s.to), s = shots[n], l = t - s.from
  ctx.fillStyle = s.dark ? v.ink : s.hot ? v.accent : v.back; ctx.fillRect(0, 0, W, H)
  const push = 1 + 0.05 * ease.out(clamp(l / 1.5)), way = n % 4
  ctx.translate(W / 2, H / 2); ctx.scale(push, push); ctx.rotate((rand(n, 9) - 0.5) * 0.03); ctx.translate(-W / 2, -H / 2)
  s.set.drawWords((g) => {
    const p = at(l, g.i * fitPace, g.i * fitPace + 0.32, 'expoOut'), q = 1 - p
    if (l < g.i * fitPace) return false
    return [{ y: q * 340, mask: true }, { scale: 1 + q * 1.6, blur: q * 24, alpha: Math.min(1, p * 2) }, { x: q * (g.i % 2 ? 900 : -900), skew: q * 0.5 }, { y: q * -380, rot: q * -0.25, alpha: Math.min(1, p * 3) }][way]
  })
  if (!s.hot && !s.dark) { const g = s.set.words.at(-1), p = at(l, (s.length - 1) * fitPace + 0.1, s.length * fitPace + 0.25, 'expoOut'); ctx.fillStyle = v.accent; ctx.fillRect(g.x, g.top + g.lh * 1.0, g.w * p, Math.max(8, g.h * 0.05)) }
}
