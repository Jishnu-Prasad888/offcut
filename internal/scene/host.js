// The exporter's side, in a hidden browser: takes jobs, feeds the sandbox frames
// of footage, and sends the finished pictures back. A browser opens only six
// connections to one address, so apart from `next` no request here may wait:
// scenes that wait for each other would otherwise stop for good.
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
async function work(j) {
  const f = document.createElement('iframe')
  f.sandbox = 'allow-scripts'; f.src = '/scene/frame'
  const post = (path, body) => fetch(`${path}/${j.run}`, { method: 'POST', body })
  let got, lost
  const next = () => new Promise((a, b) => { got = a; lost = b })
  const hear = (e) => { if (e.source !== f.contentWindow) return; e.data.error ? lost?.(new Error(e.data.error)) : got?.(e.data) }
  addEventListener('message', hear)
  try {
    let p = next(); document.body.append(f); await p
    p = next(); f.contentWindow.postMessage({ init: j.init }, '*'); await p
    const grab = async (x) => {
      const r = await fetch(`feed/${j.run}?name=${encodeURIComponent(x.name)}`)
      return r.status === 200 ? createImageBitmap(new ImageData(new Uint8ClampedArray(await r.arrayBuffer()), x.w, x.h)) : null
    }
    const feeds = j.feeds.map((x) => ({ ...x, coming: grab(x) }))
    const sent = []
    for (let n = 0; n < j.n; n++) {
      const pics = {}
      for (const x of feeds) { const pic = await x.coming; if (pic) pics[x.name] = pic; x.coming = pic && !x.still && n + 1 < j.n ? grab(x) : null }
      p = next(); f.contentWindow.postMessage({ draw: { n, t: j.t + n / j.init.fps, frames: pics } }, '*', Object.values(pics))
      const { pixels } = await p
      sent.push(post(`px/${n}`, pixels).then((r) => { if (!r.ok) throw new Error('stopped') }))
      if (sent.length > 1) await sent.shift()
      while ((await fetch(`room/${j.run}`)).status === 202) await wait(15) // do not run ahead of the encoder
    }
    await Promise.all(sent)
  } catch (e) { await post('fail', e.message).catch(() => {}) } finally { removeEventListener('message', hear); f.remove() }
}
for (;;) {
  try { const r = await fetch('next'); if (r.status === 200) { work(await r.json()); continue } } catch { await wait(200) }
}
