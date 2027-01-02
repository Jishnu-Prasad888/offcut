// Solid metal letters tumble in and catch the light
// {{title|BEYOND}} {{line|a film by you}} {{metal|#c9d2e0}} {{glow|#ff5a1f}} {{speed|1|0.5..2}}
finish({ blur: 10, bloom: 0.45, bloomFrom: 0.85, grain: 0.3, vignette: 0.55, split: 0.12 })
const sky = shader(`uniform vec3 tint; vec4 image(vec2 uv){ vec2 p=(uv-.5)*vec2(res.x/res.y,1.);
  float n=fbm(p*1.3+vec2(time*.08,fbm(p*1.7+time*.06)*1.4)); float m=smoothstep(.0,1.1,n+.25);
  float d=exp(-3.*length(p*vec2(.7,1.3)+vec2(0,.1))); return vec4(vec3(.008,.01,.02)+tint*(m*m*.28+d*.16),1.); }`)
const s = stage({ studio: 0.55, exposure: 0.85, lights: false })
const word = await s.text(v.title, { font: 'anton', size: 340, depth: 120, metal: 1, rough: 0.24, coat: 0.6, color: v.metal, track: 0.03 })
const fit = Math.min(1, (W * 0.8) / word.width); word.scale.setScalar(fit); s.scene.add(word)
const rim = new THREE.PointLight(v.glow, 2.4e7, 0, 2), key = new THREE.PointLight('#ffffff', 1.6e7, 0, 2); s.scene.add(rim, key)
const sub = type(v.line, { font: 'sans', size: 40, y: H / 2 + 260 * fit + 40, track: 0.5, color: '#e9edf5' })
function draw(t) {
  t *= v.speed
  ctx.drawImage(sky({ tint: v.glow }), 0, 0, W, H)
  const out = at(t, end * v.speed - 0.5, end * v.speed, 'expoIn')
  word.letters.forEach((m, i) => {
    const p = at(t, 0.05 + i * 0.06, 1.15 + i * 0.06, 'expoOut'), a = (i - (word.letters.length - 1) / 2)
    m.position.set(m.home.x + a * 60 * (1 - p), mix(-700, 30, p), mix(1100, 0, p) + out * (1200 + rand(i) * 900))
    m.rotation.set(mix(2.6, 0, p) + out * 1.5, mix(a * 0.7, Math.sin(t * 0.8 + i * 0.5) * 0.06, p), mix(rand(i) - 0.5, 0, p))
  })
  s.camera.position.set(Math.sin(t * 0.45 - 0.5) * 420, 90 - t * 20, s.far * (1.12 - t * 0.025)); s.camera.lookAt(0, 0, 0)
  rim.position.set(Math.cos(t * 0.9) * W * 0.5, -420, 260); key.position.set(mix(-W * 0.8, W * 0.8, at(t, 0.3, 3.6, 'inOut')), 520, 620)
  ctx.globalAlpha = 1 - out; ctx.drawImage(s.render(), 0, 0, W, H); ctx.globalAlpha = 1
  sub.draw((g, i) => { const p = at(t, 0.9 + i * 0.025, 1.6 + i * 0.025); return { x: (1 - p) * 40, alpha: p * (1 - out), blur: (1 - p) * 10 } })
}
