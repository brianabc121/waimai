// holdPage keeps the page under something over it from scrolling until what it
// answers is called. Counted: a video filling the screen inside a window that
// holds the page too is taken away after it, and each put back what it had
// found; the last one left the lock on, and no page scrolled any more
// (review 1184f67 F20…-3).
let held = 0, was = ''
export function holdPage(): () => void {
  const root = document.documentElement
  if (!held++) { was = root.style.overflow; root.style.overflow = 'hidden' }
  let mine = true
  return () => {
    if (!mine) return
    mine = false
    if (!--held) root.style.overflow = was
  }
}
