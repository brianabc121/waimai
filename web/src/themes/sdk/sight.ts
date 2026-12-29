// The band of the page a category must cross to be the one in sight: from
// `top` pixels under the window's top edge down to where the last `share` of
// the window begins, as an IntersectionObserver wants it (rootMargin). On a
// phone held sideways the two met in the middle and nothing was ever in
// sight: the tabs stayed on the category last tapped. The band is never less
// than 60 pixels high (review bea0966 F15+F16-6).
export const SIGHT_MIN = 60
export function sightMargin(top: number, share: number, height: number): string {
  const left = height - top - height * share / 100
  const bottom = left >= SIGHT_MIN ? `${share}%` : `${Math.max(0, Math.round(height - top - SIGHT_MIN))}px`
  return `-${top}px 0px -${bottom} 0px`
}
