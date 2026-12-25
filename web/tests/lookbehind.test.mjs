// Run with: node --test tests/lookbehind.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join } from 'node:path'

// a browser that cannot read a pattern that looks behind (iOS before 16.4)
const Real = globalThis.RegExp
function old() {
  globalThis.RegExp = new Proxy(Real, {
    construct(of, [src, flags]) {
      if (/\(\?<[=!]/.test(String(src instanceof Real ? src.source : src))) throw new SyntaxError('Invalid regular expression: invalid group specifier name')
      return new of(src, flags)
    },
  })
}

test('the address form and the address boxes open where patterns cannot look behind', async () => {
  old()
  try {
    const { saysTitle, who } = await import('../src/contacts.ts?old')
    assert.equal(saysTitle('陈志明先生'), true)
    assert.deepEqual(who('陈Mr', ''), { base: '陈', title: 'mr' })
    assert.deepEqual(who('Lisa  Wong Ms.', ''), { base: 'lisa wong', title: 'ms' })
    assert.equal(saysTitle('Williams'), false)
    // the unit is then not found, and the address stays as typed; it does not throw
    const { splitUnit, buildingIn } = await import('../src/unitSplit.ts?old')
    assert.equal(splitUnit('4001 trump tower makati'), null)
    assert.equal(buildingIn('Tower B, Ayala'), null)
  } finally { globalThis.RegExp = Real }
})

// Written as /…/ such a pattern cannot be tried first: the whole script fails to load
test('no page has such a pattern written as a literal, or outside behind()', () => {
  const root = fileURLToPath(new URL('../src', import.meta.url)), bad = []
  for (const f of readdirSync(root, { recursive: true })) {
    if (!/\.(ts|vue)$/.test(f) || /(^|\/)(unitSplit|lookbehind)\.ts$/.test(f)) continue
    readFileSync(join(root, f), 'utf8').split('\n').forEach((l, i) => { if (/\(\?<[=!]/.test(l)) bad.push(`${f}:${i + 1}`) })
  }
  assert.deepEqual(bad, [])
  const u = readFileSync(join(root, 'unitSplit.ts'), 'utf8')
  assert.ok(!/=\s*\/[^/\n]*\(\?<[=!]/.test(u))
})
