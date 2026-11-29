// A release build is what staff install and keep: it must point at the real
// server over https. A debug build may point anywhere, or nowhere.
//   node scripts/check-url.js release|debug   (reads WORKBENCH_URL)
// capacitor.config.js opens workbenchOrigin(WORKBENCH_URL) + '/work', so
// the check and the build read the address the same way: the server's
// address only, without a path (codex review 979ad91 M14).

// parse answers the address the app opens /work under (scheme, host and
// port), or why the value cannot be used that way.
function parse(raw) {
  const value = (raw || '').trim()
  if (!value) return { origin: '', why: 'WORKBENCH_URL is not set: the app would open to an empty page' }
  let u
  try {
    u = new URL(value)
  } catch {
    return { origin: '', why: 'WORKBENCH_URL is not an address: ' + value }
  }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') return { origin: '', why: 'WORKBENCH_URL must start with https://, got ' + u.protocol + '//' }
  if (!u.hostname || u.username || u.password) return { origin: '', why: 'WORKBENCH_URL must be a plain https address: ' + value }
  if (u.pathname !== '/' || u.search || u.hash) {
    return { origin: '', why: 'WORKBENCH_URL must be the server address only, without a path (the app adds /work): ' + value }
  }
  return { origin: u.origin, why: '' }
}

// workbenchOrigin is the server address the app opens, '' when there is none.
function workbenchOrigin(raw) {
  return parse(raw).origin
}

function problem(kind, raw) {
  // a debug build without an address opens to an empty page on purpose
  if (kind !== 'release' && !(raw || '').trim()) return ''
  const p = parse(raw)
  if (p.why) return p.why
  if (kind === 'release' && !p.origin.startsWith('https://')) {
    return 'WORKBENCH_URL must start with https:// for a release build, got http://'
  }
  return ''
}
module.exports = { problem, workbenchOrigin }
if (require.main === module) {
  const msg = problem(process.argv[2] || 'debug', process.env.WORKBENCH_URL)
  if (msg) {
    console.error('::error::' + msg)
    process.exit(1)
  }
}
