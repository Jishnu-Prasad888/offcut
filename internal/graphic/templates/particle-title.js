// Thousands of glowing points swirl together into words, then blow away
// {{title|STARLIGHT}} {{color|#7cc4ff}} {{hot|#ffffff}} {{back|#03040a}} {{size|3.4|1..8}}
finish({ blur: 4, bloom: 0.5, bloomFrom: 0.5, exposure: 2.6, grain: 0.15, vignette: 0.4 })
const probe = layer(W, H), word = type(v.title, { font: 'anton', size: 400, width: W * 0.82, fit: true })
word.draw(undefined, probe)
const px = probe.getImageData(0, 0, probe.canvas.width, probe.canvas.height), kx = W / px.width, pts = [], step = Math.max(1, Math.round(4 / kx))
for (let y = 0; y < px.height; y += step) for (let x = 0; x < px.width; x += step) if (px.data[(y * px.width + x) * 4 + 3] > 120) pts.push((x + rand(x, y) * step) * kx - W / 2, H / 2 - (y + rand(y, x) * step) * kx)
const n = pts.length / 2, s = stage({ studio: false, lights: false }), geo = new THREE.BufferGeometry(), home = new Float32Array(n * 3), seed = new Float32Array(n * 3)
for (let i = 0; i < n; i++) { home.set([pts[i * 2], pts[i * 2 + 1], 0], i * 3); seed.set([rand(i), rand(i, 1), rand(i, 2)], i * 3) }
geo.setAttribute('position', new THREE.BufferAttribute(home, 3)); geo.setAttribute('seed', new THREE.BufferAttribute(seed, 3))
const mat = new THREE.ShaderMaterial({
  transparent: true, depthWrite: false, blending: THREE.AdditiveBlending,
  uniforms: { t: { value: 0 }, go: { value: 0 }, out: { value: 0 }, far: { value: s.far }, px: { value: (ctx.canvas.height / H) * v.size }, a: { value: new THREE.Color(v.color) }, b: { value: new THREE.Color(v.hot) }, w: { value: W } },
  vertexShader: `attribute vec3 seed; uniform float t,go,out_,px,far,w; uniform float go2; varying float h; varying float f;
    vec3 curl(vec3 p){ return vec3(sin(p.y*1.7+p.z)+cos(p.z*2.3), sin(p.z*1.3+p.x*1.9)+cos(p.x*1.1), sin(p.x*1.5+p.y)+cos(p.y*2.1)); }
    void main(){ float wait=seed.x*.45+(position.x/w+.5)*.35; float p=clamp((go-wait)/.9,0.,1.); p=1.-pow(1.-p,4.);
      float ang=seed.y*6.283+t*(.6+seed.z); float r=w*(.25+seed.z*.65); vec3 cloud=vec3(cos(ang)*r,sin(ang*1.3+seed.x*6.)*w*.3,sin(ang)*r*.8);
      vec3 q=mix(cloud,position,p); q+=curl(q*.006+t*.5)*(60.*(1.-p)+1.6);
      float o=clamp(out_*1.9-(position.x/w+.5)*.9-seed.x*.25,0.,1.); o*=o; q+=(curl(position*.005+seed*2.)*vec3(260,200,420)+vec3(w*.5,120,300)*seed.z)*o;
      vec4 m=modelViewMatrix*vec4(q,1.); gl_Position=projectionMatrix*m; float big=px*(.6+seed.z*1.3)*far/-m.z; gl_PointSize=max(2.,big); float dim=min(1.,big*big/4.); h=seed.y*seed.y*.7+(1.-p)*.15; f=dim*(.4+.6*p)*(1.-o)*(.75+.25*sin(t*6.+seed.x*40.)); }`.replaceAll('out_', 'gone').replace('uniform float go2;', ''),
  fragmentShader: `uniform vec3 a,b; varying float h,f; void main(){ float d=length(gl_PointCoord-.5); gl_FragColor=vec4(mix(a,b,h),smoothstep(.5,.1,d)*f); }`,
})
mat.uniforms.gone = mat.uniforms.out
const dots = new THREE.Points(geo, mat); dots.frustumCulled = false; s.scene.add(dots)
function draw(t) {
  ctx.fillStyle = v.back; ctx.fillRect(0, 0, W, H)
  mat.uniforms.t.value = t; mat.uniforms.go.value = t * (1.7 / Math.min(1.7, end * 0.45)); mat.uniforms.out.value = at(t, end - 1.1, end, 'linear')
  s.camera.position.set(mix(-500, 160, at(t, 0, end, 'out')), mix(180, 0, at(t, 0, end * 0.6)), s.far * mix(0.7, 1, at(t, 0, end * 0.5, 'inOut'))); s.camera.lookAt(0, 0, 0)
  ctx.globalCompositeOperation = 'lighter'; ctx.drawImage(s.render(), 0, 0, W, H); ctx.globalCompositeOperation = 'source-over'
}
