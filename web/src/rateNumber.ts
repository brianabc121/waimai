// The arithmetic of the rates pages' numbers (rates.ts), without the page: no
// imports, so that tests/ratenumber.test.mjs reads it as it is.

// places is how many decimals write v (not 0) in n significant figures, never
// cutting the whole part (HL16). Rounded first: 9.99996 is 10.000, not 10.0000.
export function places(v: number, n: number): number {
  const whole = Math.floor(Math.log10(Math.abs(Number(v.toPrecision(n))))) + 1
  return Math.max(0, Math.min(10, n - whole))
}

// a number as people type it: 1,000.5, 1.000,5, 1 000,5, their own digits.
// The keyboard follows the phone, not the page, so one mark alone is the
// decimal one unless it can only be the thousands' (three figures after it,
// one to three before, in a language that writes them so)
export function readNumber(s: string, decimal: '.' | ','): number {
  let x = s.normalize('NFKC').replace(/[\u0660-\u0669\u06f0-\u06f9\u0e50-\u0e59\u1040-\u1049\u17e0-\u17e9]/g, c => String((c.charCodeAt(0) & 0xf) % 10))
    .replace(/[\s\u00a0\u202f'’]/g, '').replace(/\u066b/g, '.').replace(/\u066c/g, ',')
  const dots = x.split('.').length - 1, commas = x.split(',').length - 1
  let mark = ''
  if (dots && commas) mark = x.lastIndexOf('.') > x.lastIndexOf(',') ? '.' : ','
  else if (dots + commas === 1) {
    const m = dots ? '.' : ','
    if (m === decimal || !/^[1-9]\d{0,2}[.,]\d{3}$/.test(x)) mark = m
  }
  x = mark === ',' ? x.replace(/\./g, '').replace(',', '.') : mark === '.' ? x.replace(/,/g, '') : x.replace(/[.,]/g, '')
  const n = x === '' ? NaN : Number(x)
  return isFinite(n) && n >= 0 ? n : NaN
}
