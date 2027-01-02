// The frame opens in slices, each showing the shot a beat apart
// {{title|Somewhere else}} {{clip|media:}} {{next|media:}} {{slices|7|3..14}} {{accent|#ffe14d}}
finish({ blur: 12, grain: 0.15, vignette: 0.25 })
const set = type(v.title, { font: 'playfair-bold', size: 190, width: W * 0.84, fit: true }), n = Math.round(v.slices), tilt = W * 0.06
function draw(t) {
  ctx.fillStyle = '#0a0a0c'; ctx.fillRect(0, 0, W, H)
  const half = end * 0.5
  const pass = (img, from, k) => {
    for (let i = 0; i < n; i++) {
      const o = k ? n - 1 - i : i, p = at(t, from + o * 0.055, from + 0.85 + o * 0.055, 'expo'), lead = at(t, from - 0.08 + o * 0.055, from + 0.77 + o * 0.055, 'expo'), w = W / n, x = i * w, up = (i + k) % 2 ? 1 : -1
      if (lead <= 0) continue
      const path = (q) => { const y = (1 - q) * H * 1.1 * up; ctx.beginPath(); ctx.moveTo(x + tilt - 1, y); ctx.lineTo(x + w + tilt + 1, y); ctx.lineTo(x + w - tilt + 1, y + H); ctx.lineTo(x - tilt - 1, y + H); ctx.closePath(); return y }
      if (lead < 1) { ctx.save(); path(lead); ctx.fillStyle = v.accent; ctx.fill(); ctx.restore() }
      ctx.save(); const y = path(p); ctx.clip(); cover(img, -W * 0.03, y * 0.55 - H * 0.03, W * 1.06, H * 1.06, { zoom: 1.28 - 0.2 * p - 0.02 * (t - from) }); ctx.restore()
    }
  }
  ctx.save(); ctx.translate(W / 2, H / 2); ctx.scale(1.13, 1); ctx.translate(-W / 2, -H / 2); pass(footage.clip, -0.3, 0); if (footage.next && end > 2.4) pass(footage.next, half, 1); ctx.restore()
  ctx.fillStyle = `rgba(0,0,0,${0.28 * at(t, 0.5, 1.2)})`; ctx.fillRect(0, 0, W, H)
  set.draw((g, i) => { const p = at(t, 0.55 + i * 0.03, 1.35 + i * 0.03, 'expoOut'), q = at(t, end - 0.55 + i * 0.01, end - 0.1 + i * 0.01, 'expoIn'); return { y: (1 - p) * 240 - q * 240, rot: (1 - p) * 0.12, mask: true } })
}
