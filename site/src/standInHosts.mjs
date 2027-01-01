// Which host names are nobody's own website: example.com and the like, the
// names kept for tests, this machine, an address of numbers, a name without
// a dot. One rule for the pages (siteAddress.ts) and the check after the
// build (scripts/check.mjs).
/** @param {string} host */
export const madeUpHost = host => /(^|\.)example\.(com|org|net)\.?$/i.test(host) // with the dot at the end too (review 1184f67 X1-5)
/** @param {string} host */
export const standInHost = host => {
  const h = host.toLowerCase().replace(/\.$/, '')
  return !h.includes('.') || h.startsWith('[') || /^[0-9.]+$/.test(h)
    || madeUpHost(h) || /\.(test|example|invalid|localhost|local|internal|lan)$/.test(h)
}
