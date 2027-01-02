// Builds the 3D library that scenes use. Nothing in it may come from the internet while running.
import { rolldown } from 'rolldown'
import { readFileSync, writeFileSync } from 'node:fs'
const out = new URL('../../internal/scene/three.js', import.meta.url).pathname
const b = await rolldown({
  input: new URL('./entry.mjs', import.meta.url).pathname,
  plugins: [{ name: 'local-opentype', resolveId: (id) => (id.startsWith('https://') && id.includes('opentype') ? import.meta.resolve('opentype.js').slice(7) : null) }],
})
await b.write({ file: out, format: 'esm', minify: true })
const js = readFileSync(out, 'utf8')
if (/from\s*["']https?:/.test(js)) throw new Error('something is still loaded from the internet')
writeFileSync(out, '/* three.js 0.188 (https://threejs.org) and opentype.js 1.3.4, MIT licence. Built from frontend/three. */\n' + js)
