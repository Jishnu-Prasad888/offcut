// A number rolls up like an odometer inside a ring that fills
// {{number|87}} {{unit|%}} {{label|of every day is ordinary}} {{share|0.87|0..1}} {{back|#0c0f14}} {{ink|#f5f2ea}} {{accent|#c6ff3d}}
finish({ blur: 10, bloom: 0.3, bloomFrom: 0.6, grain: 0.15, vignette: 0.35 })
const size = Math.min(W, H) * 0.36, all = type(String(v.number) + v.unit, { font: 'archivo', size, width: Math.min(W, H) * 0.62, fit: true }), R = Math.min(W, H) * 0.39
const sub = type(v.label, { font: 'sans', size: 44, y: H / 2 + all.size * 0.62 + 20, width: R * 1.35, color: v.ink }), reel = type('8', { font: 'archivo', size: all.size })
function draw(t) {
  ctx.fillStyle = v.back; ctx.fillRect(0, 0, W, H)
  const p = at(t, 0.15, Math.min(2.2, end * 0.6), 'expo'), out = at(t, end - 0.4, end, 'expoIn')
  ctx.translate(W / 2, H / 2); ctx.scale(1 - out * 0.4, 1 - out * 0.4); ctx.globalAlpha = 1 - out
  for (let i = 0; i < 120; i++) { // the ring is made of ticks that light up one after another
    const a = (i / 120) * TAU - Math.PI / 2, on = clamp(v.share * p * 120 - i + 1), born = at(t, i * 0.004, 0.5 + i * 0.004, 'expoOut'), head = clamp(1 - Math.abs(v.share * p * 120 - i) / 5) * (p < 1 ? 1 : 0)
    ctx.strokeStyle = blend(v.back, on > 0 ? v.accent : v.ink, on > 0 ? 0.35 + on * 0.65 : 0.16); ctx.lineWidth = 7; ctx.lineCap = 'round'
    const r0 = R + (1 - born) * 200, l = 26 + on * 22 + head * 46; ctx.beginPath(); ctx.moveTo(Math.cos(a) * r0, Math.sin(a) * r0); ctx.lineTo(Math.cos(a) * (r0 + l * born), Math.sin(a) * (r0 + l * born)); ctx.stroke()
  }
  ctx.translate(-W / 2, -H / 2 - all.size * 0.08)
  const digits = all.letters.filter((g) => /\d/.test(g.ch))
  for (const g of all.letters) {
    ctx.save(); ctx.beginPath(); ctx.rect(g.x - 20, g.cy - all.size * 0.42, g.w + 40, all.size * 0.84); ctx.clip()
    ctx.font = `${all.size}px "offcut-archivo-regular"`; ctx.fillStyle = v.ink; ctx.textAlign = 'center'
    if (/\d/.test(g.ch)) { const k = digits.length - 1 - digits.indexOf(g), turns = +g.ch + 10 * (k === 0 ? 3 : k === 1 ? 1 : 0), x = turns * p, a = Math.floor(x), f = x - a; for (const [d, o] of [[a, -f], [a + 1, 1 - f]]) ctx.fillText(d % 10, g.cx, g.y + o * all.size * 0.95) }
    else { const q = at(t, 0.5, 1.1, 'expoOut'); ctx.fillStyle = v.accent; ctx.fillText(g.ch, g.cx, g.y + (1 - q) * all.size) }
    ctx.restore()
  }
  sub.drawWords((g, i) => { const q = at(t, 1 + i * 0.07, 1.6 + i * 0.07, 'expoOut'); return { y: (1 - q) * 60, mask: true } })
}
