// Flowing colour behind a bold line of type that bends with it
// {{title|make waves}} {{a|#0b0a2a}} {{b|#5b2bff}} {{c|#ff4f8b}} {{d|#ffc46b}} {{text|#ffffff}}
finish({ blur: 6, grain: 0.45, vignette: 0.15 })
const set = type(v.title, { font: 'bricolage-bold', size: 330, width: W * 0.84, fit: true, track: -0.035, color: v.text }), ink = layer()
const flow = shader(`uniform vec3 a,b,c,d; uniform sampler2D ink; uniform float go;
  vec3 field(vec2 uv, out vec2 w){ vec2 p=(uv-.5)*vec2(res.x/res.y,1.); float t=time*.22; vec2 q=vec2(noise(p*.55+t),noise(p*.55-t+7.)); w=vec2(noise(p*.6+q*.45+t*.6),noise(p*.6+q*.45-t*.5+3.)); float f=noise(p*.45+w*.5);
    vec3 k=mix(a,b,smoothstep(-.9,.3,f)); k=mix(k,c,smoothstep(-.05,.85,w.x+f*.35)); k=mix(k,d,smoothstep(.35,1.05,w.y+q.x*.45)); return k*(.86+.3*smoothstep(-.2,.9,dot(w,vec2(.6,.8)))); }
  vec4 image(vec2 uv){ vec2 w,z; vec3 k=field(uv,w); float still=.006+.16*(1.-go); vec2 o=uv+w*still; vec4 i=texture(ink,o); float sh=texture(ink,o+vec2(-.006,.012)).a; k*=1.-.28*sh*(1.-i.a);
    return vec4(mix(k,i.rgb/max(i.a,.001),i.a),1.); }`)
function draw(t) {
  const go = at(t, 0.1, 1.5, 'expoOut') * (1 - at(t, end - 0.6, end, 'expoIn'))
  ink.clear(); set.draw((g, i) => { const p = at(t, 0.05 + i * 0.03, 0.9 + i * 0.03, 'expoOut'), q = at(t, end - 0.6 + i * 0.015, end - 0.1 + i * 0.015, 'expoIn'); return { y: (1 - p) * 260 - q * 260, alpha: p * (1 - q), rot: (1 - p) * 0.2 } }, ink)
  ctx.drawImage(flow({ a: v.a, b: v.b, c: v.c, d: v.d, ink: ink.canvas, go }), 0, 0, W, H)
}
