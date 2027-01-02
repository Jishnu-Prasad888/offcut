// While a divider is dragged, panes only change shape. Costly work, such as
// drawing the preview at its new size, waits until the drag ends.
export const panes = { moving: false }
const ends = new Set<() => void>()
export function onPanesDone(f: () => void) { ends.add(f); return () => { ends.delete(f) } }

/** Follows the mouse from a pointerdown, at most once per drawing. */
export function dragPane(e: React.PointerEvent, dir: 'x' | 'y', move: (by: number) => void) {
  if (e.button !== 0) return
  e.preventDefault()
  const el = e.currentTarget as HTMLElement, at = (v: { clientX: number; clientY: number }) => (dir === 'x' ? v.clientX : v.clientY)
  const from = at(e)
  let to = from, next = 0
  const draw = () => { next = 0; move(to - from) }
  const mv = (v: PointerEvent) => { to = at(v); next ||= requestAnimationFrame(draw) }
  const up = () => {
    window.removeEventListener('pointermove', mv); window.removeEventListener('pointerup', up); window.removeEventListener('pointercancel', up); window.removeEventListener('blur', up)
    cancelAnimationFrame(next); draw()
    panes.moving = false
    document.body.style.removeProperty('cursor')
    document.body.classList.remove('sizing'); el.classList.remove('on')
    ends.forEach((f) => f())
  }
  panes.moving = true
  const tile = document.querySelector<HTMLElement>('.bin > .media, .tiles > .tile') // tiles keep their size during the drag, so none is drawn again
  if (tile) document.body.style.setProperty('--tile', `${tile.offsetWidth}px`)
  document.body.classList.add('sizing'); el.classList.add('on')
  document.body.style.setProperty('cursor', dir === 'x' ? 'col-resize' : 'row-resize')
  window.addEventListener('pointermove', mv); window.addEventListener('pointerup', up); window.addEventListener('pointercancel', up); window.addEventListener('blur', up)
}
