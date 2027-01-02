// A shot breaks into digital noise and snaps back with a title
// {{title|SIGNAL LOST}} {{clip|media:}} {{amount|1|0..2}} {{tint|#00ffd0}}
finish({ grain: 0.3, vignette: 0.45, bloom: 0.35, bloomFrom: 0.7 })
const set = type(v.title, { font: 'mono-bold', size: 190, width: W * 0.8, fit: true, track: 0.04 }), pic = layer()
const hits = Array.from({ length: Math.ceil(end * 1.4) + 2 }, (_, i) => (i ? i * 0.72 + rand(i, 4) * 0.35 : 0))
const crush = shader(`uniform sampler2D img; uniform float amt,seed; uniform vec3 tint;
  vec4 image(vec2 uv){ vec2 u=uv; float line=floor(uv.y*mix(14.,60.,hash(vec2(seed,1.)))); float r=hash(vec2(line,seed)); u.x+=(r-.5)*step(.62,r)*amt*.35;
    vec2 cell=floor(uv*vec2(26.,15.)); float b=hash(cell+seed); if(b<amt*.32){ vec2 m=vec2(hash(cell+seed+3.),hash(cell+seed+5.))-.5; u+=m*.25*amt; u=mix(u,(floor(u*90.)+.5)/90.,step(b,amt*.16)); }
    float s=.0025+.03*amt; vec3 c=vec3(texture(img,u+vec2(s,0)).r,texture(img,u).g,texture(img,u-vec2(s,0)).b);
    if(hash(cell.yx+seed+9.)<amt*.05) c=mix(c,tint,.8); c*=.93+.07*sin(uv.y*res.y*3.14159*.5); c+=smoothstep(.97,1.,hash(vec2(floor(uv.y*res.y*.33),seed+time)))*amt*.35;
    return vec4(c,1.); }`)
function draw(t) {
  let amt = 0; for (const h of hits) if (t >= h) amt = Math.max(amt, Math.exp(-(t - h) * 9) * (0.55 + rand(h, 2) * 0.45))
  amt = clamp(amt + at(t, end - 0.35, end, 'in') * 1.2) * v.amount
  pic.clear(); if (footage.clip) cover(footage.clip, 0, 0, W, H, { ctx: pic, zoom: 1.04 + amt * 0.1 }); else { pic.fillStyle = '#0b0d12'; pic.fillRect(0, 0, W, H) }
  pic.fillStyle = 'rgba(0,0,0,.25)'; pic.fillRect(0, 0, W, H)
  const shown = at(t, 0.35, 1.05, 'linear'), step = Math.floor(t * 24)
  set.draw((g, i, n) => (i / n > shown ? false : shown < 1 && i / n > shown - 0.25 ? { ch: '#%&/<>X0$'[Math.floor(rand(i, step) * 9)], color: v.tint } : { x: amt > 0.3 ? (rand(i, step) - 0.5) * 60 * amt : 0 }), pic)
  ctx.drawImage(crush({ img: pic.canvas, amt, seed: Math.floor(t * 18), tint: v.tint }), 0, 0, W, H)
}
