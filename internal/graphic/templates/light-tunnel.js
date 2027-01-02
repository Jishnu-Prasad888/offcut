// Flying down a tunnel of light with your clips rushing past
// {{title|FASTER}} {{clip1|media:small}} {{clip2|media:small}} {{clip3|media:small}} {{clip4|media:small}} {{a|#3d5cff}} {{b|#ff2e7e}} {{speed|1|0.3..2}}
finish({ blur: 10, bloom: 0.55, bloomFrom: 0.55, split: 0.5, vignette: 0.45, grain: 0.2 })
const tube = shader(`uniform vec3 a,b; uniform float fly; vec4 image(vec2 uv){ vec2 p=(uv-.5)*vec2(res.x/res.y,1.); p+=vec2(sin(fly*.11),cos(fly*.13))*.05; float r=length(p)+1e-4, g=atan(p.y,p.x)/6.28318+.5; float z=.32/r+fly;
  float n=64.; float lane=floor(g*n); float h=hash(vec2(lane,3.)); float s=fract(z*(.16+h*.2)+h*17.); float streak=pow(s,9.)*smoothstep(.5,.15,abs(fract(g*n)-.5)); streak*=step(.45,h);
  float rings=smoothstep(.93,1.,abs(sin(z*1.3)))*.14; vec3 c=mix(a,b,hash(vec2(lane,9.))); c=c*streak*1.9+mix(a,b,.5+.5*sin(z*.4))*rings; c+=mix(a,b,.5)*exp(-r*7.)*.35; return vec4(c*smoothstep(.0,.16,r)+vec3(.006,.006,.016),1.); }`)
const s = stage({ studio: false, lights: false, fov: 60 }), cards = []
for (let i = 0; i < 16; i++) { const c = s.card(760, 428, { radius: 22, detail: 0.6 }), a = i * 2.39996; c.ang = a; c.z0 = -i * 620; c.key = 'clip' + (1 + (i % 4)); s.scene.add(c); cards.push(c) }
const set = type(v.title, { font: 'anton', size: 380, width: W * 0.8, fit: true })
function draw(t) {
  const fly = (t + t * t * 0.35) * 5 * v.speed, trip = fly * 330, stop = at(t, end * 0.62, end * 0.78, 'expo')
  ctx.drawImage(tube({ a: v.a, b: v.b, fly }), 0, 0, W, H)
  for (const c of cards) {
    const z = c.z0 + trip - 1200, a = c.ang + t * 0.12; c.visible = z < s.far && z > -7000
    c.position.set(Math.cos(a) * W * 0.47, Math.sin(a) * H * 0.5, z); c.rotation.set(-Math.sin(a) * 0.35, -Math.cos(a) * 0.55, 0); c.material.opacity = clamp((z + 7000) / 2500) * (1 - stop)
    if (c.visible) c.show(footage[c.key])
  }
  s.camera.rotation.z = Math.sin(t * 0.5) * 0.12; ctx.drawImage(s.render(), 0, 0, W, H)
  set.draw((g, i, n) => { const p = at(t, end * 0.62, end * 0.62 + 0.55, 'expoOut'); return { scale: mix(7, 1 + 0.03 * (t - end * 0.62), p), x: (g.cx - W / 2) * (mix(7, 1, p) - 1), alpha: clamp(p * 1.6), blur: (1 - p) * 14 } })
}
