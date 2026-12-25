// Preloaded by `make e2e` (node -r ./e2e/patient-login.cjs): the API allows
// about 10 sign-ins a minute from one address, and the tests run back to back
// sign in far more often than that. Every browser context retries a sign-in
// (or its second step, turning two-step sign-in on or off, a sign-up, a switch of identity, an approval code, a new password,
// adding a number, pairing a table pad or a screen) that the
// API turned away with 429, after a pause, so no single test has to.
const pw = require('playwright')

// the routes the API counts against that limit (internal/httpapi, loginLimit);
// a 429 from it comes before the request is handled, so trying again is safe
const LIMITED = /\/api\/v1\/((admin\/)?auth\/login|auth\/(login\/code|token|token\/code|entry|approve-pin|password\/reset|phone\/bind|two-step\/(on|off|backup-codes))|signup|(table-devices|queue-screens)\/pair)$/
const wait = (ms) => new Promise(r => setTimeout(r, ms))
async function patient(ctx) {
  watchConsole(ctx)
  await ctx.route(LIMITED, async route => {
    for (let i = 0; ; i++) {
      const res = await route.fetch()
      if (res.status() !== 429 || i >= 8) return route.fulfill({ response: res })
      await wait(7000)
    }
  })
  return ctx
}

// The Content Security Policy (docs/SECURITY_DESIGN.md SEC-5, Q17): whatever
// a page of any test is stopped from loading or running fails that test, so
// the whole run checks the policy against every page it opens.
// Only our own pages: another site a test opens (WhatsApp's share page)
// answers to its own policy, and its messages are not ours to fail on.
const blocked = new Set()
// The same for a text that shows in English because the page came without
// its translation (web/src/i18n.ts, docs/PERFORMANCE_DESIGN.md P13).
const untranslated = new Set()
const ownOrigin = new URL(process.env.BASE_URL || 'http://localhost:8080').origin
function watchConsole(ctx) {
  ctx.on('page', page => page.on('console', m => {
    if (/^no \S+ text: /.test(m.text())) untranslated.add(new URL(page.url()).pathname + ': ' + m.text())
    if (m.type() !== 'error' || !/Content Security Policy/i.test(m.text())) return
    const at = new URL(page.url())
    if (at.origin === ownOrigin) blocked.add(at.pathname + ': ' + m.text())
  }))
}
process.on('exit', () => {
  if (untranslated.size) {
    console.error('✗ without a translation:\n  ' + [...untranslated].join('\n  '))
    process.exitCode = 1
  }
  if (!blocked.size) return
  console.error('✗ blocked by the Content Security Policy:\n  ' + [...blocked].join('\n  '))
  process.exitCode = 1
})

const launch = pw.chromium.launch.bind(pw.chromium)
pw.chromium.launch = async (...args) => {
  const browser = await launch(...args)
  const newContext = browser.newContext.bind(browser)
  browser.newContext = async (...a) => patient(await newContext(...a))
  browser.newPage = async (...a) => (await browser.newContext(...a)).newPage()
  return browser
}
