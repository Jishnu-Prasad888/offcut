// The sandbox a scene runs in. The preview and the export both use this file, so
// they draw the same thing. It talks to the page around it by messages only:
//   in   {init:{code, values, w, h, k, end, fps, fonts, inputs, base}}   {draw:{n, t, frames, pixels}}
//   out  {ready, blur}   {done:n, pixels}   {error}
(() => {
  const clamp = (v, a = 0, b = 1) => Math.max(a, Math.min(b, v))
  const mix = (a, b, p) => a + (b - a) * p
  const TAU = Math.PI * 2

  const bezier = (x1, y1, x2, y2) => (x) => {
    if (x <= 0 || x >= 1) return clamp(x)
    const f = (a, b, s) => 3 * a * s * (1 - s) ** 2 + 3 * b * s * s * (1 - s) + s ** 3
    let lo = 0, hi = 1, s = x
    for (let i = 0; i < 24; i++) { f(x1, x2, s) < x ? (lo = s) : (hi = s); s = (lo + hi) / 2 }
    return f(y1, y2, s)
  }
  const ease = {
    linear: (p) => p, smooth: (p) => p * p * (3 - 2 * p),
    in: (p) => p ** 3, out: (p) => 1 - (1 - p) ** 3, inOut: (p) => (p < 0.5 ? 4 * p ** 3 : 1 - (-2 * p + 2) ** 3 / 2),
    expoIn: (p) => (p <= 0 ? 0 : 2 ** (10 * p - 10)), expoOut: (p) => (p >= 1 ? 1 : 1 - 2 ** (-10 * p)), expo: (p) => (p <= 0 ? 0 : p >= 1 ? 1 : p < 0.5 ? 2 ** (20 * p - 10) / 2 : (2 - 2 ** (-20 * p + 10)) / 2),
    back: (p) => 1 + 2.70158 * (p - 1) ** 3 + 1.70158 * (p - 1) ** 2,
    spring: (p) => (p <= 0 ? 0 : p >= 1 ? 1 : 1 - Math.exp(-7 * p) * Math.cos(p * 15)),
    bounce: (p) => { const n = 7.5625, d = 2.75; return p < 1 / d ? n * p * p : p < 2 / d ? n * (p -= 1.5 / d) * p + 0.75 : p < 2.5 / d ? n * (p -= 2.25 / d) * p + 0.9375 : n * (p -= 2.625 / d) * p + 0.984375 },
    bezier,
  }
  /** Progress of t from a to b, 0 to 1, eased. */
  const at = (t, a, b, e = ease.out) => (typeof e === 'string' ? ease[e] : e)(clamp((t - a) / Math.max(1e-6, b - a)))
  /** A value through keys: keys(t, [0, 1], [1, 5], [3, 2, 'expo']). The ease leads to its own key. */
  const keys = (t, ...ks) => {
    if (t <= ks[0][0]) return ks[0][1]
    for (let i = 1; i < ks.length; i++) if (t < ks[i][0]) { const a = ks[i - 1], b = ks[i], p = at(t, a[0], b[0], b[2] ?? ease.inOut); return Array.isArray(b[1]) ? b[1].map((v, j) => mix(a[1][j], v, p)) : mix(a[1], b[1], p) }
    return ks.at(-1)[1]
  }
  const rand = (i, j = 0) => { let h = Math.imul((i * 1000) | 0, 374761393) ^ Math.imul((j * 1000) | 0, 668265263) ^ 0x5bd1e995; h = Math.imul(h ^ (h >>> 13), 1274126177); h ^= h >>> 16; h = Math.imul(h, 2246822519); return ((h ^ (h >>> 15)) >>> 0) / 4294967296 }
  /** Smooth wandering value, -1 to 1. */
  const wander = (x, seed = 0) => { const i = Math.floor(x), f = x - i, s = f * f * (3 - 2 * f); return mix(rand(i, seed), rand(i + 1, seed), s) * 2 - 1 }
  const hex = (c) => { const v = parseInt(String(c).slice(1), 16); return [(v >> 16) / 255, ((v >> 8) & 255) / 255, (v & 255) / 255] }
  const blend = (a, b, p) => { const x = hex(a), y = hex(b); return `rgb(${x.map((v, i) => Math.round(mix(v, y[i], clamp(p)) * 255)).join(',')})` }

  const VERT = `#version 300 es
out vec2 uv; void main(){ vec2 p=vec2(gl_VertexID%2,gl_VertexID/2)*4.-1.; uv=p*.5+.5; gl_Position=vec4(p,0,1); }`
  const LIB = `#version 300 es
precision highp float; precision highp int; in vec2 uv; out vec4 _o; uniform vec2 res; uniform float time;
float hash(vec2 p){ vec3 q=fract(vec3(p.xyx)*.1031); q+=dot(q,q.yzx+33.33); return fract((q.x+q.y)*q.z); }
mat2 rot(float a){ float c=cos(a),s=sin(a); return mat2(c,-s,s,c); }
vec3 _p(vec3 x){ return mod((x*34.+1.)*x,289.); }
float noise(vec2 v){ const vec4 C=vec4(.211324865,.366025404,-.577350269,.024390244); vec2 i=floor(v+dot(v,C.yy)),x0=v-i+dot(i,C.xx),i1=x0.x>x0.y?vec2(1,0):vec2(0,1); vec4 x12=x0.xyxy+C.xxzz; x12.xy-=i1; i=mod(i,289.); vec3 p=_p(_p(i.y+vec3(0,i1.y,1))+i.x+vec3(0,i1.x,1)); vec3 m=max(.5-vec3(dot(x0,x0),dot(x12.xy,x12.xy),dot(x12.zw,x12.zw)),0.); m*=m; m*=m; vec3 x=2.*fract(p*C.www)-1.,h=abs(x)-.5,a0=x-floor(x+.5); m*=1.79284291-.85373472*(a0*a0+h*h); vec3 g; g.x=a0.x*x0.x+h.x*x0.y; g.yz=a0.yz*x12.xz+h.yz*x12.yw; return 130.*dot(m,g); }
float fbm(vec2 p){ float a=.5,s=0.; for(int i=0;i<6;i++){ s+=a*noise(p); p=p*2.02+17.3; a*=.5; } return s; }
vec3 hsv(float h,float s,float v){ return v*mix(vec3(1),clamp(abs(fract(h+vec3(0,2./3.,1./3.))*6.-3.)-1.,0.,1.),s); }
vec3 palette(float t,vec3 a,vec3 b,vec3 c,vec3 d){ return a+b*cos(6.28318*(c*t+d)); }
#line 1
`
  const build = (gl, frag, what) => {
    const sh = (t, s) => { const x = gl.createShader(t); gl.shaderSource(x, s); gl.compileShader(x); if (!gl.getShaderParameter(x, gl.COMPILE_STATUS)) throw new Error(`${what}: ${gl.getShaderInfoLog(x)}`); return x }
    const p = gl.createProgram()
    gl.attachShader(p, sh(gl.VERTEX_SHADER, VERT)); gl.attachShader(p, sh(gl.FRAGMENT_SHADER, frag)); gl.linkProgram(p)
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(`${what}: ${gl.getProgramInfoLog(p)}`)
    const u = {}
    for (let i = 0; i < gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS); i++) { const a = gl.getActiveUniform(p, i); u[a.name.replace('[0]', '')] = { at: gl.getUniformLocation(p, a.name), type: a.type, size: a.size } }
    return { p, u }
  }
  const texture = (gl, filter) => { const t = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, t); for (const [k, v] of [[gl.TEXTURE_MIN_FILTER, filter ?? gl.LINEAR], [gl.TEXTURE_MAG_FILTER, filter ?? gl.LINEAR], [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE], [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE]]) gl.texParameteri(gl.TEXTURE_2D, k, v); return t }
  const canvas = (w, h) => { const c = document.createElement('canvas'); c.width = Math.max(1, Math.round(w)); c.height = Math.max(1, Math.round(h)); c.addEventListener('webglcontextlost', () => { if (c.owner === S && S?.o.pixels) S.lost = true }); c.owner = S; return c }

  let S = null // the scene that is running
  // A browser drops every request when a network comes or goes, so a file is asked for again.
  const again = async (get) => { for (let i = 0; ; i++) { try { return await get(i) } catch (e) { if (i > 7) throw e; await new Promise((r) => setTimeout(r, 30 * 2 ** i)) } } }

  /** Everything a scene's code can use, by name. */
  function kit(o) {
    const { w: W, h: H, k, end, fps } = o
    const main = canvas(o.pw ?? W * k, o.ph ?? H * k), ctx = main.getContext('2d')
    const own = { blur: 1, bloom: 0, bloomFrom: 0.7, grain: 0, vignette: 0, split: 0, exposure: 1 }
    const now = { t: 0, frame: 0 }

    /** shader(code) gives a function that draws it: s({amount: 1, image: picture}). The code defines vec4 image(vec2 uv). */
    let G = null, slots = new Map()
    const shader = (code, size = {}) => {
      G ??= canvas(W * k, H * k).getContext('webgl2', { premultipliedAlpha: true, preserveDrawingBuffer: true })
      if (!G) throw new Error('shaders need WebGL 2')
      if (!S.hasG) { S.hasG = true; const g = G; S.mine.push(() => g.getExtension('WEBGL_lose_context')?.loseContext()) }
      const gl = G, prog = build(gl, LIB + code + '\nvoid main(){ vec4 c=image(uv); _o=vec4(c.rgb*c.a,c.a); }', 'shader')
      const out = canvas((size.w ?? W) * k, (size.h ?? H) * k), g2 = out.getContext('2d')
      let last = ''
      return (vals = {}) => {
        // Motion blur draws a frame many times. When only the clock has moved since the last of those, the picture is kept.
        const key = now.frame + JSON.stringify(vals, (_, v) => (v?.width ? (v.getContext ? Math.random() : S.seq(v)) : v))
        if (key === last && !size.live) return out
        last = key
        if (gl.canvas.width !== out.width || gl.canvas.height !== out.height) { gl.canvas.width = out.width; gl.canvas.height = out.height }
        gl.viewport(0, 0, out.width, out.height); gl.useProgram(prog.p); gl.disable(gl.BLEND)
        let unit = 0
        for (const [n, u] of Object.entries(prog.u)) {
          let v = n === 'res' ? [size.w ?? W, size.h ?? H] : n === 'time' ? vals.time ?? now.t : vals[n]
          if (u.type === gl.SAMPLER_2D) {
            const key = prog.p.id ??= Math.random(), id = key + n
            if (!slots.has(id)) slots.set(id, texture(gl))
            gl.activeTexture(gl.TEXTURE0 + unit); gl.bindTexture(gl.TEXTURE_2D, slots.get(id))
            gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, true); gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false)
            if (v && v.width) gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, v)
            else gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(4))
            gl.uniform1i(u.at, unit++); continue
          }
          if (v === undefined) v = 0
          if (typeof v === 'string' && v[0] === '#') v = hex(v)
          v = [v].flat(2).map(Number)
          const fn = { [gl.FLOAT]: 'uniform1fv', [gl.FLOAT_VEC2]: 'uniform2fv', [gl.FLOAT_VEC3]: 'uniform3fv', [gl.FLOAT_VEC4]: 'uniform4fv', [gl.INT]: 'uniform1iv', [gl.BOOL]: 'uniform1iv' }[u.type]
          const need = { [gl.FLOAT_VEC2]: 2, [gl.FLOAT_VEC3]: 3, [gl.FLOAT_VEC4]: 4 }[u.type] ?? 1
          while (v.length < need) v.push(need === 4 && v.length === 3 ? 1 : 0)
          if (fn) gl[fn](u.at, v)
        }
        gl.drawArrays(gl.TRIANGLES, 0, 3)
        g2.globalCompositeOperation = 'copy'; g2.drawImage(gl.canvas, 0, 0)
        return out
      }
    }

    /** Lays out words and gives every letter its own place. Call .draw((g) => changes) to move them one by one. */
    const type = (text, t = {}) => {
      const f = { font: 'sans-bold', size: 120, x: W / 2, y: H / 2, align: 'center', track: 0, leading: 1.05, color: '#ffffff', ...t }
      let size = f.size
      const face = () => `${size}px "offcut-${/-(bold|regular)$/.test(f.font) ? f.font : f.font + '-regular'}", sans-serif`
      const wide = (s) => { ctx.font = face(); return ctx.measureText(s).width + f.track * size * Math.max(0, [...s].length - 1) }
      ctx.save()
      let rows = String(text).split('\n')
      if (f.width) { // wraps, or shrinks when fit is set
        if (f.fit) { const m = Math.max(...rows.map(wide)); if (m > f.width) size *= f.width / m }
        else rows = rows.flatMap((r) => { const out = ['']; for (const w of r.split(' ')) { const n = out.at(-1) ? out.at(-1) + ' ' + w : w; if (wide(n) > f.width && out.at(-1)) out.push(w); else out[out.length - 1] = n } return out })
      }
      ctx.font = face()
      const m = ctx.measureText('Hx'), asc = m.fontBoundingBoxAscent, desc = m.fontBoundingBoxDescent, lh = size * f.leading
      const top = f.y - (lh * rows.length) / 2, all = []
      let word = -1
      rows.forEach((r, line) => {
        const w = wide(r), x0 = f.align === 'left' ? f.x : f.align === 'right' ? f.x - w : f.x - w / 2, y = top + lh * (line + 0.5) + (asc - desc) / 2
        let run = '', gap = true, col = 0
        for (const ch of new Intl.Segmenter(undefined, { granularity: 'grapheme' }).segment(r)) {
          const a = ctx.measureText(run).width; run += ch.segment
          const b = ctx.measureText(run).width, n = [...run].length - 1
          if (ch.segment.trim() === '') { gap = true; continue }
          if (gap) { word++; gap = false }
          all.push({ ch: ch.segment, i: all.length, word, line, col: col++, x: x0 + a + f.track * size * n, y, w: b - a, h: size, cx: x0 + (a + b) / 2 + f.track * size * n, cy: y - size * 0.35, top: top + lh * line, lh })
        }
      })
      ctx.restore()
      const words = []
      for (const g of all) { const w = (words[g.word] ??= { ...g, ch: '', i: g.word, letters: [] }); w.ch += g.ch; w.letters.push(g); w.w = g.x + g.w - w.x; w.cx = w.x + w.w / 2 }
      const one = (c, g, v) => {
        if (v === false || v?.alpha <= 0) return
        v ||= {}
        c.save()
        if (v.mask) { c.beginPath(); c.rect(-W, g.top - g.lh * 0.08, W * 3, g.lh * 1.16); c.clip() }
        c.globalAlpha *= v.alpha ?? 1
        c.translate(g.cx + (v.x ?? 0), g.cy + (v.y ?? 0))
        if (v.rot) c.rotate(v.rot)
        if (v.skew) c.transform(1, 0, Math.tan(v.skew), 1, 0, 0)
        const s = v.scale ?? 1; c.scale(s * (v.sx ?? 1), s * (v.sy ?? 1))
        if (v.blur > 0.1) c.filter = `blur(${v.blur * k}px)`
        c.font = face(); c.fillStyle = v.color ?? f.color
        const draw = (ch, x) => { if (v.stroke) { c.lineWidth = v.stroke; c.lineJoin = 'round'; c.strokeStyle = v.strokeColor ?? c.fillStyle; c.strokeText(ch, x, g.y - g.cy) } if (!v.stroke || v.fill) c.fillText(ch, x, g.y - g.cy) }
        if (g.letters) for (const l of g.letters) draw(l.ch, l.x - g.cx); else draw(v.ch ?? g.ch, g.x - g.cx)
        c.restore()
      }
      const each = (list) => (how = () => ({}), c = ctx) => list.forEach((g) => one(c, g, how(g, g.i, list.length)))
      const lines = rows.map((_, i) => all.filter((g) => g.line === i))
      return { letters: all, words, lines, size, width: Math.max(0, ...rows.map(wide)), height: lh * rows.length, top, draw: each(all), drawWords: each(words) }
    }

    const round = (c, x, y, w, h, r = 0) => { c.beginPath(); c.roundRect(x, y, w, h, Math.min(r, w / 2, h / 2)) }
    /** Draws a picture to fill a box, like object-fit: cover. */
    const cover = (img, x = 0, y = 0, w = W, h = H, v = {}) => {
      if (!img?.width) return
      const c = v.ctx ?? ctx, s = Math.max(w / img.width, h / img.height) * (v.zoom ?? 1), sw = w / s, sh = h / s
      c.save()
      if (v.radius) { round(c, x, y, w, h, v.radius); c.clip() }
      if (v.alpha !== undefined) c.globalAlpha *= v.alpha
      if (v.filter) c.filter = v.filter
      c.drawImage(img, clamp((img.width - sw) * (0.5 + (v.px ?? 0)), 0, Math.max(0, img.width - sw)), clamp((img.height - sh) * (0.5 + (v.py ?? 0)), 0, Math.max(0, img.height - sh)), sw, sh, x, y, w, h)
      c.restore()
    }
    const layer = (w = W, h = H) => { const c = canvas(w * k, h * k), g = c.getContext('2d'); g.scale(k, k); g.clear = () => { g.save(); g.setTransform(1, 0, 0, 1, 0, 0); g.clearRect(0, 0, c.width, c.height); g.restore() }; return g }

    /** A 3D stage. Units are the scene's own: at z = 0 the view is W wide and H high. */
    const stage = (q = {}) => {
      const T = S.THREE, fov = q.fov ?? 35, far = H / 2 / Math.tan((fov * Math.PI) / 360)
      const r = new T.WebGLRenderer({ canvas: canvas(W * k, H * k), antialias: true, alpha: true, preserveDrawingBuffer: true })
      S.mine.push(() => { r.dispose(); r.forceContextLoss() })
      r.setPixelRatio(1); r.setSize(W * k, H * k, false); r.toneMapping = T.ACESFilmicToneMapping; r.toneMappingExposure = q.exposure ?? 1
      const scene = new T.Scene(), camera = new T.PerspectiveCamera(fov, W / H, far / 200, far * 40)
      camera.position.z = far
      if (q.shadows) { r.shadowMap.enabled = true; r.shadowMap.type = T.PCFSoftShadowMap }
      if (q.studio !== false) { const p = new T.PMREMGenerator(r); scene.environment = p.fromScene(new T.RoomEnvironment(), 0.03).texture; scene.environmentIntensity = q.studio ?? 0.7 }
      const st = {
        scene, camera, renderer: r, far,
        render: () => { r.render(scene, camera); return r.domElement },
        /** Solid letters. Needs await, because the font is loaded. */
        text: async (s, v = {}) => {
          const size = v.size ?? 200, n = v.font ?? 'sans-bold'
          const font = await solid(/-(bold|regular)$/.test(n) ? n : n + '-regular')
          const group = new T.Group(), mat = v.material ?? new T.MeshPhysicalMaterial({ color: v.color ?? '#ffffff', metalness: v.metal ?? 0, roughness: v.rough ?? 0.35, clearcoat: v.coat ?? 0.4 })
          const em = size / (v.cap ? 0.72 : 1); let x = 0
          group.letters = []
          for (const ch of s) {
            const adv = ((font.data.glyphs[ch] ?? font.data.glyphs['?'])?.ha ?? font.data.resolution * 0.3) * (em / font.data.resolution)
            if (ch.trim()) {
              const g = new T.TextGeometry(ch, { font, size: em, depth: v.depth ?? size * 0.25, curveSegments: 10, bevelEnabled: v.bevel !== 0, bevelThickness: v.bevel ?? size * 0.018, bevelSize: (v.bevel ?? size * 0.018) * 0.7, bevelSegments: 4 })
              g.translate(-adv / 2, -size * 0.36, -(v.depth ?? size * 0.25) / 2)
              const m = new T.Mesh(g, mat); m.castShadow = m.receiveShadow = true; m.position.x = x + adv / 2; m.home = m.position.clone(); group.add(m); group.letters.push(m)
            }
            x += adv + (v.track ?? 0) * size
          }
          for (const m of group.letters) { m.position.x -= x / 2; m.home.x -= x / 2 }
          group.width = x
          return group
        },
        /** A flat or curved card that shows a picture: card.show(image). */
        card: (w, h, v = {}) => {
          const c = canvas(Math.min(2048, w * k * (v.detail ?? 1)), Math.min(2048, h * k * (v.detail ?? 1))), g = c.getContext('2d'), tex = new T.CanvasTexture(c)
          tex.colorSpace = T.SRGBColorSpace; tex.anisotropy = 8
          const geo = new T.PlaneGeometry(w, h, 48, 1)
          if (v.bend) { const p = geo.attributes.position; for (let i = 0; i < p.count; i++) { const a = p.getX(i) / w * v.bend; p.setXYZ(i, Math.sin(a) * w / v.bend, p.getY(i), (Math.cos(a) - 1) * w / v.bend) } geo.computeVertexNormals() }
          const m = new T.Mesh(geo, new T.MeshBasicMaterial({ map: tex, transparent: true, side: v.back === false ? T.FrontSide : T.DoubleSide, toneMapped: false }))
          let had = ''
          m.show = (img, a = {}) => { const key = img?.getContext ? '' : S.seq(img) + JSON.stringify(a); if (key && key === had) return; had = key; g.clearRect(0, 0, c.width, c.height); cover(img, 0, 0, c.width, c.height, { ...a, ctx: g, radius: (v.radius ?? 0) * (c.width / w) }); tex.needsUpdate = true }
          return m
        },
      }
      if (q.lights !== false) { const a = new T.DirectionalLight('#ffffff', 2.2); a.position.set(W * 0.5, H, far); if (q.shadows) { a.castShadow = true; a.shadow.mapSize.set(2048, 2048); Object.assign(a.shadow.camera, { left: -W, right: W, top: H, bottom: -H, far: far * 5 }) } scene.add(a); st.light = a }
      return st
    }
    const fontsDone = new Map()
    const solid = (n) => { if (!fontsDone.has(n)) fontsDone.set(n, again(() => fetch(`${o.base}/scene/font/${n}`).then((r) => (r.ok ? r.arrayBuffer() : null))).then((b) => { if (!b) throw new Error('no font called ' + n); return b }).then((b) => S.THREE.solidFont(b))); return fontsDone.get(n) }

    return {
      main, now, own,
      names: {
        W, H, end, fps, ctx, v: o.values, footage: S.footage, THREE: S.THREE,
        clamp, mix, ease, at, keys, rand, wander, hex, blend, TAU,
        type, shader, cover, layer, round, stage,
        /** Settings for the finished picture: blur, bloom, bloomFrom, grain, vignette, split, exposure. */
        finish: (q) => Object.assign(own, q),
      },
    }
  }

  // The finished picture: frames averaged for motion blur, then bloom, grain and the rest.
  function finisher(W, H) {
    const c = canvas(W, H), gl = c.getContext('webgl2', { premultipliedAlpha: false, preserveDrawingBuffer: true, alpha: true })
    if (!gl || !(gl.getExtension('EXT_color_buffer_float') || gl.getExtension('EXT_color_buffer_half_float'))) return null
    S.mine.push(() => gl.getExtension('WEBGL_lose_context')?.loseContext())
    const src = texture(gl)
    const target = (w, h) => { const t = texture(gl), f = gl.createFramebuffer(); gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA16F, w, h, 0, gl.RGBA, gl.HALF_FLOAT, null); gl.bindFramebuffer(gl.FRAMEBUFFER, f); gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, t, 0); return { t, f, w, h } }
    const sum = target(W, H)
    const HEAD = '#version 300 es\nprecision highp float; in vec2 uv; out vec4 o; '
    const add = build(gl, HEAD + 'uniform sampler2D a; uniform float n; void main(){ o=texture(a,vec2(uv.x,1.-uv.y))*n; }', 'sum')
    let P = null, small = null
    const passes = () => {
      P ??= {
        bright: build(gl, HEAD + 'uniform sampler2D a; uniform float n; void main(){ vec4 c=texture(a,uv); float l=max(c.r,max(c.g,c.b)); o=c*smoothstep(n,n+.25,l); }', 'bloom'),
        blur: build(gl, HEAD + 'uniform sampler2D a; uniform vec2 d; void main(){ vec4 s=vec4(0); float w=0.; for(int i=-8;i<=8;i++){ float e=exp(-float(i*i)/24.); s+=texture(a,uv+d*float(i))*e; w+=e; } o=s/w; }', 'bloom'),
      }
      small ??= [4, 16].map((k) => [target(Math.ceil(W / k), Math.ceil(H / k)), target(Math.ceil(W / k), Math.ceil(H / k))])
    }
    const end = build(gl, HEAD + `uniform sampler2D a,b1,b2; uniform float bloom,grain,vig,split,expo,seed; uniform vec2 res;
      float h(vec2 p){ vec3 q=fract(vec3(p.xyx)*.1031); q+=dot(q,q.yzx+33.33); return fract((q.x+q.y)*q.z); }
      void main(){ vec2 d=(uv-.5)*split*.02; vec4 c=texture(a,uv); if(split>0.){ c.r=texture(a,uv+d).r; c.b=texture(a,uv-d).b; }
      vec4 b=(texture(b1,uv)*.6+texture(b2,uv)*.8)*bloom; c.rgb=c.rgb*expo+b.rgb; c.a=max(c.a,clamp(max(b.r,max(b.g,b.b)),0.,1.)); c.a=min(c.a,1.);
      c.rgb*=1.-vig*smoothstep(.35,1.,length(uv-.5)*1.3); vec3 s=c.a>.0005?c.rgb/c.a:vec3(0);
      float g=h(gl_FragCoord.xy+seed*17.); s+=(g-.5)*(grain*.16*(1.-abs(dot(s,vec3(.3333))-.45))+1./255.); o=vec4(clamp(s,0.,1.),c.a); }`, 'finish')
    const run = (p, from, to, set) => { gl.bindFramebuffer(gl.FRAMEBUFFER, to ? to.f : null); gl.viewport(0, 0, to?.w ?? W, to?.h ?? H); gl.useProgram(p.p); gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, from); gl.uniform1i(p.u.a.at, 0); set?.((n, ...v) => { if (p.u[n]) gl['uniform' + v.length + 'f'](p.u[n].at, ...v) }); gl.drawArrays(gl.TRIANGLES, 0, 3) }
    return {
      canvas: c,
      start() { gl.bindFramebuffer(gl.FRAMEBUFFER, sum.f); gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT) },
      add(from, n) { gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, src); gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true); gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, from); gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE); run(add, src, sum, (s) => s('n', 1 / n)); gl.disable(gl.BLEND) },
      end(own, seed) {
        if (own.bloom > 0) {
          passes()
          let from = sum
          for (const [x, y] of small) { run(from === sum ? P.bright : P.blur, from.t, x, (s) => { s('n', own.bloomFrom); s('d', 1 / x.w, 0) }); for (let i = 0; i < 2; i++) { run(P.blur, x.t, y, (s) => s('d', 1.5 / x.w, 0)); run(P.blur, y.t, x, (s) => s('d', 0, 1.5 / x.h)) } from = x }
          gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_2D, small[0][0].t); gl.activeTexture(gl.TEXTURE2); gl.bindTexture(gl.TEXTURE_2D, small[1][0].t)
        } else { gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_2D, null); gl.activeTexture(gl.TEXTURE2); gl.bindTexture(gl.TEXTURE_2D, null) }
        gl.useProgram(end.p); gl.uniform1i(end.u.b1.at, 1); gl.uniform1i(end.u.b2.at, 2)
        run(end, sum.t, null, (s) => { s('bloom', own.bloom); s('grain', own.grain); s('vig', own.vignette); s('split', own.split); s('expo', own.exposure); s('seed', seed % 1000) })
      },
      pixels() { const b = new Uint8Array(W * H * 4); gl.readPixels(0, 0, W, H, gl.RGBA, gl.UNSIGNED_BYTE, b); return b.buffer }, // bottom row first
    }
  }

  const say = (m, give) => parent.postMessage(m, '*', give ?? [])
  const where = (e) => { const m = /<anonymous>:(\d+):(\d+)|Function:(\d+):(\d+)/.exec(e?.stack ?? ''); const n = m && +(m[1] ?? m[3]) - S.offset; return (e?.message ?? String(e)) + (n > 0 ? ` (line ${n})` : '') }

  async function init(o) {
    const before = S?.free ?? []
    const ids = new WeakMap(); let made = 0
    S = { o, free: before, mine: [], footage: {}, offset: 0, seq: (x) => { if (!x) return 0; if (!ids.has(x)) ids.set(x, ++made); return ids.get(x) } }
    for (const n of o.inputs) S.footage[n] = null
    if (/\b(THREE|stage)\b/.test(o.code)) { S.THREE = { ...(await again((i) => import(`${o.base}/scene/three.js${i ? '?' + i : ''}`))) } }
    const all = o.code + JSON.stringify(o.values)
    await Promise.all(o.fonts.filter((f) => all.includes(f.replace(/-(bold|regular)$/, ''))).map((f) => again(() => { const x = new FontFace('offcut-' + f, `url(${o.base}/scene/font/${f})`); return x.load().then(() => document.fonts.add(x)) }).catch(() => {})))
    S.kit = kit(o)
    const names = Object.keys(S.kit.names), Async = (async () => {}).constructor
    S.offset = 3 // lines the browser and the next one put before the scene's own
    S.draw = await new Async(...names, `"use strict";const Math=Object.freeze(Object.defineProperties({},{...Object.getOwnPropertyDescriptors(globalThis.Math),random:{value:(()=>{let i=0;return()=>rand(++i,7)})()}}));\n${o.code}\n;return typeof draw==='function'?draw:null`)(...Object.values(S.kit.names))
    if (!S.draw) throw new Error('the scene has no function draw(t)')
    S.fin = finisher(S.kit.main.width, S.kit.main.height)
    if (!o.pixels) { const c = canvas(S.kit.main.width, S.kit.main.height); c.style.cssText = 'position:absolute;inset:0;width:100%;height:100%'; S.canvas = c; S.show = c.getContext('2d') }
    say({ ready: true })
  }

  async function draw(q) {
    const { kit, fin, o } = S
    for (const [n, img] of Object.entries(q.frames ?? {})) { S.footage[n]?.close?.(); S.footage[n] = img }
    const n = o.pixels ? clamp(Math.round(kit.own.blur), 1, 32) : 1, ctx = kit.names.ctx
    fin?.start()
    for (let i = 0; i < n; i++) {
      kit.now.frame = q.n
      kit.now.t = Math.max(0, q.t + (n > 1 ? ((i + 0.5) / n - 0.5) * 0.5 / o.fps : 0)) // the shutter is open half the time, as in film
      ctx.reset?.(); ctx.setTransform(o.k, 0, 0, o.k, 0, 0); if (!ctx.reset) ctx.clearRect(0, 0, o.w, o.h)
      await S.draw(kit.now.t)
      fin?.add(kit.main, n)
    }
    fin?.end(kit.own, Math.round(q.t * o.fps))
    if (S.lost) throw new Error('the graphics card ran out of room. Use fewer or smaller 3D stages')
    if (o.pixels && !fin) throw new Error('this computer cannot draw scenes: WebGL 2 is missing')
    if (o.pixels) { const b = fin.pixels(); say({ done: q.n, pixels: b }, [b]) }
    else {
      if (S.canvas && !S.canvas.isConnected) { document.body.replaceChildren(S.canvas); S.free.forEach((f) => f()); S.free = S.mine }
      S.show.globalCompositeOperation = 'copy'; S.show.drawImage(fin?.canvas ?? kit.main, 0, 0); say({ done: q.n }) }
  }

  let queue = Promise.resolve()
  addEventListener('message', (e) => {
    if (e.source !== parent) return
    const m = e.data
    queue = queue.then(() => (m.init ? init(m.init) : m.draw && S?.draw ? draw(m.draw) : m.draw && say({ done: m.draw.n }))).catch((x) => { if (S) S.draw = m.init ? null : S.draw; say({ error: where(x), done: m.draw?.n }) })
  })
  say({ hello: true })
})()
