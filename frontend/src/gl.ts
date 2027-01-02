import { noise } from './anim'
import { conn } from './store'
import type { Clip, Effect } from './types'

// Live version of internal/render/effects.go. Each effect is one pass over the
// picture. Change both files together.
const HEAD = `#version 300 es
precision highp float; precision highp sampler3D;
in vec2 uv; out vec4 o; uniform sampler2D tex; uniform vec2 px; uniform float a, u, seed; uniform vec4 c1, c2; uniform vec3 k;
`
const PASS: Record<string, string> = {
  copy: `uniform vec4 crop; uniform float flip; void main(){ vec2 p=uv; if(flip>.5)p.x=1.-p.x; o=texture(tex,crop.xy+p*crop.zw); }`,
  key: `vec2 q(vec3 c){return vec2(dot(c,vec3(-.114572,-.385428,.5)),dot(c,vec3(.5,-.454153,-.045847)))*.878431;}
    void main(){ vec4 s=texture(tex,uv); vec2 t=q(c1.rgb); float d=0.; for(int y=-1;y<2;y++)for(int x=-1;x<2;x++)d+=length(q(texture(tex,uv+vec2(x,y)*px).rgb)-t)*.7071;
    d/=9.; float al=k.y>.0001?clamp((d-k.x)/k.y,0.,1.):step(k.x,d); vec3 c=s.rgb;
    if(c1.b>c1.g)c.b-=k.z*max(0.,c.b-(c.r+c.g)*.5); else c.g-=k.z*max(0.,c.g-(c.r+c.b)*.5); o=vec4(c,s.a*al); }`,
  sharpen: `void main(){ vec4 s=texture(tex,uv); float w=a*1.5; vec3 n=texture(tex,uv+vec2(px.x,0)).rgb+texture(tex,uv-vec2(px.x,0)).rgb+texture(tex,uv+vec2(0,px.y)).rgb+texture(tex,uv-vec2(0,px.y)).rgb; o=vec4(clamp(s.rgb*(1.+4.*w)-n*w,0.,1.),s.a); }`,
  pixelate: `void main(){ vec2 b=max(1.,floor(a*80.*u+.5))*px; vec2 g=floor(uv/b)*b; vec4 s=vec4(0); for(int y=0;y<4;y++)for(int x=0;x<4;x++)s+=texture(tex,min(g+b*(vec2(x,y)+.5)/4.,vec2(1)-px*.5)); o=s/16.; }`,
  'rgb-split': `void main(){ float n=floor(a*30.*u+.5)*px.x; vec4 s=texture(tex,uv); o=vec4(texture(tex,uv+vec2(n,0)).r,s.g,texture(tex,uv-vec2(n,0)).b,s.a); }`,
  glitch: `void main(){ vec4 s=texture(tex,uv); o=vec4(texture(tex,fract(uv-vec2(seed*px.x,0))).r,texture(tex,fract(uv-vec2(0,seed/6.*px.y))).g,texture(tex,fract(uv+vec2(seed*px.x,0))).b,s.a); }`,
  posterize: `void main(){ vec4 s=texture(tex,uv); float n=floor(16.-a*14.+.5)-1.; o=vec4(floor(s.rgb*n+.5)/n,s.a); }`,
  invert: `void main(){ vec4 s=texture(tex,uv); o=vec4(s.rgb+(1.-2.*s.rgb)*a,s.a); }`,
  duotone: `void main(){ vec4 s=texture(tex,uv); float g=dot(s.rgb,vec3(.213,.715,.072)); o=vec4(mix(s.rgb,mix(c1.rgb,c2.rgb,g),a),s.a); }`,
  grain: `float h(vec2 p){p=fract(p*vec2(.1031,.1030)+seed*.137);p+=dot(p,p.yx+33.33);return fract((p.x+p.y)*p.x*7.13);} void main(){ vec4 s=texture(tex,uv); o=vec4(clamp(s.rgb+(h(uv/px)-.5)*a*.32,0.,1.),s.a); }`,
  // blurred light is drawn at a quarter of the size: it looks the same and costs a sixteenth
  light: `void main(){ vec3 g=vec3(0); float w=0.; for(int i=0;i<40;i++){ float r=sqrt((float(i)+.5)/40.)*2.2, t=float(i)*2.39996; float e=exp(-r*r*.5); g+=clamp((texture(tex,uv+vec2(cos(t),sin(t))*r*22.*u*px).rgb-.4314)*1.75,0.,1.)*e; w+=e; } o=vec4(g/w,1.); }`,
  glow: `uniform sampler2D two; void main(){ vec4 s=texture(tex,uv); o=vec4(mix(s.rgb,1.-(1.-s.rgb)*(1.-texture(two,uv).rgb),a),s.a); }`,
  mirror: `void main(){ o=texture(tex,vec2(uv.x<.5?uv.x:1.-uv.x,uv.y)); }`,
  vignette: `void main(){ vec4 s=texture(tex,uv); o=vec4(s.rgb*(1.-a*smoothstep(.3,1.05,length(uv-.5)*1.41421)),s.a); }`,
  scanlines: `void main(){ vec4 s=texture(tex,uv); float p=max(2.,floor(4.*u+.5)); o=vec4(s.rgb*(mod(floor(uv.y/px.y),p)<floor(p/2.)?1.-a*.6:1.),s.a); }`,
  lut: `uniform sampler3D lut; void main(){ vec4 s=texture(tex,uv); float n=float(textureSize(lut,0).x); o=vec4(texture(lut,(s.rgb*(n-1.)+.5)/n).rgb,s.a); }`,
  tone: `void main(){ vec4 s=texture(tex,uv); vec3 v=pow(s.rgb,vec3(1./k.x)); o=vec4(clamp(v+k.y*1.2*pow(1.-v,vec3(3))*sqrt(v)+k.z*.6*v*v*v,0.,1.),s.a); }`,
  show: `void main(){ vec4 s=texture(tex,vec2(uv.x,1.-uv.y)); o=vec4(s.rgb*s.a,s.a); }`,
}
const rgb = (h?: string, d = '#000000') => { const v = parseInt((h || d).slice(1), 16); return [(v >> 16) / 255, ((v >> 8) & 255) / 255, (v & 255) / 255, 1] }

const drawn = (e: Effect) => !e.off && e.type !== 'shadow' && e.type !== 'shake'
export const needsGL = (c: Clip) => (c.kind === 'media' || c.kind === 'color') && (c.key.on || !!c.lut || c.effects.some(drawn) || c.color.gamma !== 1 || c.color.shadows !== 0 || c.color.highlights !== 0)

const luts = new Map<string, Promise<{ n: number; d: Uint8Array } | null>>()
function lut(path: string) {
  if (!luts.has(path)) luts.set(path, fetch(`${conn.url}/api/lut?token=${conn.token}&path=${encodeURIComponent(path)}`).then(async (r) => { if (!r.ok) return null; const b = new Uint8Array(await r.arrayBuffer()); return { n: b[0], d: b.slice(4) } }).catch(() => null))
  return luts.get(path)!
}

export class Painter {
  gl: WebGL2RenderingContext | null
  private prog = new Map<string, { p: WebGLProgram; u: Record<string, WebGLUniformLocation | null> }>()
  private src: WebGLTexture | null = null
  private fb: { t: WebGLTexture; f: WebGLFramebuffer }[] = []
  private size = ''
  private small: { t: WebGLTexture; f: WebGLFramebuffer } | null = null
  private lut3: { path: string; t: WebGLTexture | null } = { path: '', t: null }
  constructor(private cv: HTMLCanvasElement, private again: () => void) {
    this.gl = cv.getContext('webgl2', { premultipliedAlpha: true, alpha: true, antialias: false })
    const gl = this.gl
    if (!gl) return
    const b = gl.createBuffer()
    gl.bindBuffer(gl.ARRAY_BUFFER, b)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW)
    gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0)
    this.src = this.tex()
  }
  private tex() {
    const gl = this.gl!, t = gl.createTexture()!
    gl.bindTexture(gl.TEXTURE_2D, t)
    for (const [k, v] of [[gl.TEXTURE_MIN_FILTER, gl.LINEAR], [gl.TEXTURE_MAG_FILTER, gl.LINEAR], [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE], [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE]]) gl.texParameteri(gl.TEXTURE_2D, k, v)
    return t
  }
  private use(name: string) {
    let x = this.prog.get(name)
    const gl = this.gl!
    if (!x) {
      const p = gl.createProgram()!
      for (const [t, s] of [[gl.VERTEX_SHADER, '#version 300 es\nlayout(location=0) in vec2 p; out vec2 uv; void main(){ uv=p*.5+.5; gl_Position=vec4(p,0,1); }'], [gl.FRAGMENT_SHADER, HEAD + PASS[name]]] as [number, string][]) {
        const sh = gl.createShader(t)!
        gl.shaderSource(sh, s); gl.compileShader(sh); gl.attachShader(p, sh)
        if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) console.error(name, gl.getShaderInfoLog(sh))
      }
      gl.linkProgram(p)
      x = { p, u: {} }
      for (const n of ['tex', 'px', 'a', 'u', 'seed', 'c1', 'c2', 'k', 'crop', 'flip', 'lut', 'two']) x.u[n] = gl.getUniformLocation(p, n)
      this.prog.set(name, x)
    }
    gl.useProgram(x.p)
    return x.u
  }
  /** True when the frame just drawn came out black or empty. Only valid right after draw(). */
  blank() {
    const gl = this.gl
    if (!gl || gl.isContextLost()) return true
    const w = this.cv.width, row = new Uint8Array(w * 4)
    return [0.15, 0.35, 0.5, 0.65, 0.85].every((y) => { gl.readPixels(0, Math.floor(this.cv.height * y), w, 1, gl.RGBA, gl.UNSIGNED_BYTE, row); return row.every((v, i) => i % 4 === 3 || v < 3) })
  }
  /** Draws one frame. sw and sh are the source's size, u is px per 1080th. */
  draw(from: HTMLVideoElement | HTMLImageElement | string, c: Clip, w: number, h: number, sw: number, sh: number, u: number, t: number, fps: number) {
    const gl = this.gl
    if (!gl || gl.isContextLost()) return
    w = Math.max(2, Math.round(w)); h = Math.max(2, Math.round(h))
    if (this.size !== `${w}x${h}`) {
      this.size = `${w}x${h}`; this.cv.width = w; this.cv.height = h
      this.fb.forEach((x) => { gl.deleteTexture(x.t); gl.deleteFramebuffer(x.f) })
      const [, , small] = this.fb = [1, 1, 4].map((k) => {
        const t = this.tex(), f = gl.createFramebuffer()!
        gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, Math.ceil(w / k), Math.ceil(h / k), 0, gl.RGBA, gl.UNSIGNED_BYTE, null)
        gl.bindFramebuffer(gl.FRAMEBUFFER, f); gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, t, 0)
        return { t, f }
      })
      this.small = small
    }
    gl.viewport(0, 0, w, h); gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, this.src)
    try {
      if (typeof from === 'string') { const v = rgb(from).map((x) => Math.round(x * 255)); gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(v)) }
      else gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, from)
    } catch { return }
    let cur = this.src!, n = 0
    const pass = (name: string, f: (l: Record<string, WebGLUniformLocation | null>) => void, last = false) => {
      const l = this.use(name)
      gl.bindFramebuffer(gl.FRAMEBUFFER, last ? null : this.fb[n].f)
      gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, cur)
      gl.uniform1i(l.tex, 0); gl.uniform2f(l.px, 1 / w, 1 / h); gl.uniform1f(l.u, u)
      f(l)
      gl.drawArrays(gl.TRIANGLES, 0, 3)
      if (!last) { cur = this.fb[n].t; n = 1 - n }
    }
    let crop = [0, 0, 1, 1]
    if (c.fit === 'cover' && sw && sh) { const r = Math.max(w / sw, h / sh), cw = w / (sw * r), ch = h / (sh * r); crop = [(1 - cw) / 2, (1 - ch) / 2, cw, ch] }
    pass('copy', (l) => { gl.uniform4fv(l.crop, crop); gl.uniform1f(l.flip, c.flipH ? 1 : 0) })
    if (c.key.on && c.kind === 'media') pass('key', (l) => { gl.uniform4fv(l.c1, rgb(c.key.color)); gl.uniform3f(l.k, c.key.similarity, c.key.smooth, c.key.spill) })
    c.effects.filter((e) => !e.off && e.type !== 'shake' && (e.amount > 0 || e.type === 'duotone')).forEach((e, i) => {
      if (e.type === 'shadow' || !PASS[e.type]) return
      let seed = Math.floor(t * fps) % 997
      if (e.type === 'glitch') { const g = Math.floor((t + 1e-6) * 12) + i * 37; seed = noise(g) < 0.55 ? 0 : Math.round((noise(g + 0.5) * 2 - 1) * e.amount * 90 * u) }
      if (e.type === 'glow') {
        const l = this.use('light')
        gl.bindFramebuffer(gl.FRAMEBUFFER, this.small!.f); gl.viewport(0, 0, Math.ceil(w / 4), Math.ceil(h / 4))
        gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, cur)
        gl.uniform1i(l.tex, 0); gl.uniform2f(l.px, 1 / w, 1 / h); gl.uniform1f(l.u, u)
        gl.drawArrays(gl.TRIANGLES, 0, 3); gl.viewport(0, 0, w, h)
        gl.activeTexture(gl.TEXTURE2); gl.bindTexture(gl.TEXTURE_2D, this.small!.t); gl.activeTexture(gl.TEXTURE0)
      }
      pass(e.type, (l) => { if (l.two) gl.uniform1i(l.two, 2); gl.uniform1f(l.a, e.amount); gl.uniform1f(l.seed, seed); gl.uniform4fv(l.c1, rgb(e.color, '#2b1055')); gl.uniform4fv(l.c2, rgb(e.color2, '#ffb36b')) })
    })
    if (c.lut) {
      if (this.lut3.path !== c.lut) {
        this.lut3 = { path: c.lut, t: null }
        lut(c.lut).then((d) => {
          if (!d || this.lut3.path !== c.lut) return
          const x = gl.createTexture()!
          gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_3D, x)
          for (const k of [gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER]) gl.texParameteri(gl.TEXTURE_3D, k, gl.LINEAR)
          for (const k of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T, gl.TEXTURE_WRAP_R]) gl.texParameteri(gl.TEXTURE_3D, k, gl.CLAMP_TO_EDGE)
          gl.texImage3D(gl.TEXTURE_3D, 0, gl.RGBA8, d.n, d.n, d.n, 0, gl.RGBA, gl.UNSIGNED_BYTE, d.d)
          this.lut3.t = x; this.again()
        })
      }
      if (this.lut3.t) pass('lut', (l) => { gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_3D, this.lut3.t); gl.uniform1i(l.lut, 1) })
    }
    const k = c.color
    if (k.gamma !== 1 || k.shadows || k.highlights) pass('tone', (l) => gl.uniform3f(l.k, k.gamma, k.shadows, k.highlights))
    pass('show', () => {}, true)
  }
  free() { this.gl?.getExtension('WEBGL_lose_context')?.loseContext() }
}
