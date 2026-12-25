// The little hippo's drawing (docs/HELPER_DESIGN.md §6.3, ZS36) as SVG markup,
// in one place for its two users: HippoPet.vue adds what changes (the eyes, the
// mouth, the flag, the sparks); the first-screen button (HelperStub.vue) draws
// it as it is, eyes open and smiling, so the page needn't load HippoPet first.
// Only these fixed strings go into v-html, nothing anyone typed.
const C = '#b9add0', D = '#d9cfe6', P = '#ef9fb0', K = '#2e2236', N = '#6e5a86'

// ears, head, the bumps the eyes sit on, muzzle, cheeks, nostrils
export const HEAD =
  `<circle cx="19.5" cy="12.5" r="3.9" fill="${C}"/><circle cx="19.5" cy="12.5" r="1.8" fill="${P}"/>` +
  `<circle cx="44.5" cy="12.5" r="3.9" fill="${C}"/><circle cx="44.5" cy="12.5" r="1.8" fill="${P}"/>` +
  `<ellipse cx="32" cy="27" rx="16.5" ry="14.5" fill="${C}"/>` +
  `<circle cx="24.5" cy="18.5" r="5.2" fill="${C}"/><circle cx="39.5" cy="18.5" r="5.2" fill="${C}"/>` +
  `<ellipse cx="32" cy="39.5" rx="20" ry="12" fill="${D}"/>` +
  `<ellipse cx="15.5" cy="31" rx="2.8" ry="1.8" fill="${P}" opacity=".7"/><ellipse cx="48.5" cy="31" rx="2.8" ry="1.8" fill="${P}" opacity=".7"/>` +
  `<ellipse cx="24.5" cy="36" rx="2.6" ry="1.9" fill="${N}"/><ellipse cx="39.5" cy="36" rx="2.6" ry="1.9" fill="${N}"/>`
export const EYES =
  `<circle cx="24.5" cy="18.8" r="2.7" fill="${K}"/><circle cx="39.5" cy="18.8" r="2.7" fill="${K}"/>` +
  `<circle cx="25.5" cy="17.8" r="1" fill="#fff"/><circle cx="40.5" cy="17.8" r="1" fill="#fff"/>`
export const SMILE =
  `<path d="M25.5 43.5q6.5 4.2 13 0" stroke="${N}" stroke-width="1.9" fill="none" stroke-linecap="round"/>` +
  `<rect x="28.2" y="44.6" width="2.6" height="2.4" rx=".6" fill="#fff"/><rect x="33.2" y="44.6" width="2.6" height="2.4" rx=".6" fill="#fff"/>`
// the whole still hippo, for <svg viewBox="0 0 64 64" v-html="STILL">
export const STILL = `<g transform="translate(0 3)">${HEAD}<g class="eyes">${EYES}</g>${SMILE}</g>`
export { K, N }
