// The camera flies through a wall of your clips and lands on one
// {{title|ONE DAY}} {{hero|media:}} {{clip2|media:small}} {{clip3|media:small}} {{clip4|media:small}} {{clip5|media:small}} {{clip6|media:small}} {{back|#07080c}} {{curve|0.5|0..1}}
finish({ blur: 6, bloom: 0.15, bloomFrom: 0.9, grain: 0.18, vignette: 0.5 })
const s = stage({ studio: false, fov: 42 })
s.scene.fog = new THREE.Fog(v.back, s.far * 0.9, s.far * 3.2)
const names = ['hero', 'clip2', 'clip3', 'clip4', 'clip5', 'clip6'], w = 620, h = w * (H > W ? 1.5 : 0.5625), gap = 46, cards = []
for (let y = -3; y <= 3; y++) for (let x = -5; x <= 5; x++) {
  const i = x === 0 && y === 0 ? 0 : 1 + (Math.abs(x * 2 + y * 3 + 30) % 5), c = s.card(w, h, { radius: 20, detail: i || x || y ? 0.55 : 1.6 })
  c.name2 = names[i]; c.hero = !x && !y; c.home = [(x + (y % 2) * 0.5) * (w + gap), y * (h + gap), -x * x * 60 * v.curve]; c.material.fog = true
  c.rotation.y = -x * 0.13 * v.curve; c.seed = rand(x, y); s.scene.add(c); cards.push(c)
}
const title = type(v.title, { font: 'anton', size: 300, width: W * 0.86, fit: true, track: 0.01 })
function draw(t) {
  ctx.fillStyle = v.back; ctx.fillRect(0, 0, W, H)
  const land = at(t, end * 0.4, end * 0.82, 'expo'), roll = 1 - at(t, 0, end * 0.7, 'out')
  for (const c of cards) {
    const p = at(t, c.seed * 0.5, 0.9 + c.seed * 0.5, 'expoOut')
    c.position.set(c.home[0], c.home[1], c.home[2] + (1 - p) * -2600 + (c.hero ? land * 4 : 0)); c.material.opacity = p * (c.hero ? 1 : 1 - land * 0.75)
    c.show(footage[c.name2] ?? footage.hero, { zoom: c.hero ? 1 : 1.15 })
  }
  const d = s.far * keys(t, [0, 2.9], [end * 0.4, 1.9, 'out'], [end * 0.82, 0.5, 'expo']) * (H > W ? 1.5 : 1)
  s.camera.position.set(mix(W * 0.95, 0, at(t, 0, end * 0.8, 'inOut')), mix(-H * 0.7, 0, at(t, 0, end * 0.8, 'inOut')), mix(d, (h / 2) / Math.tan(21 * Math.PI / 180) * Math.min(1, (w / h) / (W / H)), land))
  s.camera.up.set(Math.sin(roll * 0.28), Math.cos(roll * 0.28), 0); s.camera.lookAt(mix(s.camera.position.x * 0.35, 0, land), mix(s.camera.position.y * 0.35, 0, land), 0)
  ctx.drawImage(s.render(), 0, 0, W, H)
  const q = at(t, end * 0.82, end * 0.82 + 0.1); ctx.globalAlpha = q; cover(footage.hero); ctx.globalAlpha = q * 0.3; ctx.fillStyle = '#000'; ctx.fillRect(0, 0, W, H); ctx.globalAlpha = 1
  title.draw((g, i, n) => { const a = end * 0.72 + Math.abs(i - (n - 1) / 2) * 0.03, p = at(t, a, a + 0.5, 'expoOut'); return { y: (1 - p) * 320, mask: true } })
}
