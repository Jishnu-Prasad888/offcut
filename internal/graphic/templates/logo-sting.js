// Shards of glass gather into your name with a flash
// {{name|OFFCUT}} {{line|made by hand, and by machine}} {{color|#ff7a3d}} {{back|#08070a}}
finish({ blur: 10, bloom: 0.6, bloomFrom: 0.8, grain: 0.22, vignette: 0.5, split: 0.2 })
const s = stage({ studio: 0.9, lights: false, exposure: 0.95 }), N = 90, bits = []
const word = await s.text(v.name, { font: 'bricolage', size: 260, depth: 46, metal: 0.75, rough: 0.2, coat: 1, color: '#f6f1ea', track: 0.01 })
const fit = Math.min(1, (W * 0.74) / word.width); word.scale.setScalar(fit); s.scene.add(word)
const glass = new THREE.MeshPhysicalMaterial({ color: v.color, metalness: 0.35, roughness: 0.08, clearcoat: 1, side: THREE.DoubleSide, transparent: true, opacity: 0.92 })
for (let i = 0; i < N; i++) {
  const g = new THREE.TetrahedronGeometry(18 + rand(i) ** 3 * 95); g.scale(1, 1, 0.22); const m = new THREE.Mesh(g, glass), a = rand(i, 1) * TAU, b = Math.acos(rand(i, 2) * 2 - 1)
  m.dir = new THREE.Vector3(Math.sin(b) * Math.cos(a), Math.sin(b) * Math.sin(a), Math.cos(b)); m.to = new THREE.Vector3((rand(i, 3) - 0.5) * word.width * fit, (rand(i, 4) - 0.5) * 190 * fit, 0); s.scene.add(m); bits.push(m)
}
const hot = new THREE.PointLight(v.color, 1e7, 0, 2), cool = new THREE.PointLight('#9db8ff', 2.2e7, 0, 2); s.scene.add(hot, cool)
const sub = type(v.line, { font: 'sans', size: 38, y: H / 2 + 190 * fit + 50, track: 0.12, color: '#d9d2c8' }), hit = Math.min(1.15, end * 0.35)
const glow = shader(`uniform vec3 c; uniform float f; vec4 image(vec2 uv){ vec2 p=(uv-.5)*vec2(res.x/res.y,1.); float d=length(p*vec2(.75,1.6)); float ray=exp(-abs(p.y)*26.)*exp(-abs(p.x)*1.5); return vec4(c*(exp(-d*4.5)*(.14+f*.9)+ray*f*1.5)+vec3(1.,.95,.9)*ray*f*f*1.2,1.); }`)
function draw(t) {
  const f = t < hit ? at(t, hit - 0.25, hit, 'expoIn') : Math.exp(-(t - hit) * 4.5), inn = at(t, 0, hit, 'in')
  ctx.fillStyle = v.back; ctx.fillRect(0, 0, W, H); ctx.globalCompositeOperation = 'lighter'; ctx.drawImage(glow({ c: v.color, f }), 0, 0, W, H); ctx.globalCompositeOperation = 'source-over'
  bits.forEach((m, i) => {
    const after = Math.max(0, t - hit), blow = 1 - Math.exp(-after * 3.2), r = t < hit ? (1 - inn) * (700 + rand(i, 5) * 900) : blow * (420 + rand(i, 5) * 1300)
    m.position.copy(m.to).addScaledVector(m.dir, r); m.position.y -= after * after * 40; m.rotation.set(t * (1 + rand(i, 6) * 5) + i, t * (1 + rand(i, 7) * 5), i); m.scale.setScalar(t < hit ? at(t, 0, 0.4) : Math.max(0, 1 - after / (1 + rand(i, 8) * 1.6)))
  })
  word.visible = t >= hit - 0.02
  word.letters.forEach((m, i) => { const p = at(t, hit, hit + 0.9, 'expoOut'); m.position.z = (1 - p) * 300; m.rotation.y = (1 - p) * (i - (word.letters.length - 1) / 2) * 0.35 + Math.sin(t * 0.9 + i * 0.4) * 0.03 })
  s.camera.position.set(Math.sin(t * 0.5 - 0.6) * 330, 60, s.far * (1.18 - 0.1 * at(t, 0, end, 'out'))); s.camera.lookAt(0, 0, 0)
  hot.position.set(-W * 0.3, -260, 340); cool.position.set(mix(-W * 0.6, W * 0.6, at(t, hit, end, 'inOut')), 420, 520)
  ctx.drawImage(s.render(), 0, 0, W, H)
  sub.draw((g, i) => { const p = at(t, hit + 0.45 + i * 0.018, hit + 1.1 + i * 0.018); return { alpha: p, y: (1 - p) * 24, blur: (1 - p) * 8 } })
}
