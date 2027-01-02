// The exporter's side, in a hidden browser: takes jobs, feeds the sandbox frames
// of footage, and sends the finished pictures back. A browser opens only six
// connections to one address, so apart from `next` no request here may wait:
// scenes that wait for each other would otherwise stop for good.
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
// The browser drops every open request when a network comes or goes, even those
// to this computer. So each one is asked again, and each is safe to ask twice.
const ask = async (url, o) => { for (let i = 0; ; i++) { try { const r = await fetch(url, o); return { status: r.status, ok: r.ok, body: await r.arrayBuffer() } } catch (e) { if (i > 30) throw e; await wait(Math.min(500, 20 * 2 ** i)) } } }
async function work(j) {
  if (!(await ask(`got/${j.run}?by=${Math.random()}`)).ok) return // another copy of this job is already running
  const f = document.createElement('iframe')
  f.sandbox = 'allow-scripts'; f.src = '/scene/frame'
  const post = (path, body) => ask(`${path}/${j.run}`, { method: 'POST', body })
  let got, lost
  const next = () => new Promise((a, b) => { got = a; lost = b })
  const hear = (e) => { if (e.source !== f.contentWindow) return; e.data.error ? lost?.(new Error(e.data.error)) : got?.(e.data) }
  addEventListener('message', hear)
  try {
    let p = next(), up = false; p.then(() => { up = true }, () => {}); document.body.append(f)
    for (let i = 0; !up && i < 6; i++) { await Promise.race([p, wait(5000)]); if (!up) f.src = '/scene/frame' } // it may have been dropped as well
    await p
    p = next(); f.contentWindow.postMessage({ init: j.init }, '*'); await p
    const grab = async (x, n) => {
      const r = await ask(`feed/${j.run}?n=${n}&name=${encodeURIComponent(x.name)}`)
      return r.status === 200 ? createImageBitmap(new ImageData(new Uint8ClampedArray(r.body), x.w, x.h)) : null
    }
    const feeds = j.feeds.map((x) => ({ ...x, coming: grab(x, 0) }))
    const sent = []
    for (let n = 0; n < j.n; n++) {
      const pics = {}
      for (const x of feeds) { const pic = await x.coming; if (pic) pics[x.name] = pic; x.coming = pic && !x.still && n + 1 < j.n ? grab(x, n + 1) : null }
      p = next(); f.contentWindow.postMessage({ draw: { n, t: j.t + n / j.init.fps, frames: pics } }, '*', Object.values(pics))
      const { pixels } = await p
      sent.push(post(`px/${n}`, pixels).then((r) => { if (!r.ok) throw new Error('stopped') }))
      if (sent.length > 1) await sent.shift()
      while ((await ask(`room/${j.run}`)).status === 202) await wait(15) // do not run ahead of the encoder
    }
    await Promise.all(sent)
  } catch (e) { await post('fail', e.message).catch(() => {}) } finally { removeEventListener('message', hear); f.remove() }
}
for (;;) {
  try { const r = await fetch('next'); if (r.status === 200) { work(await r.json()); continue } } catch { await wait(200) }
}
