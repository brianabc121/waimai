// Run with: node --test tests/review_r12_b3.test.mjs
// The review of main d70f746, batch 3 (docs/reviews/R12-d70f746.md §7.3).
import test from 'node:test'
import assert from 'node:assert/strict'
import { tick } from '../src/tick.ts'
import { ofWho, onSignedOut, signedOut } from '../src/signedOut.ts'
import { widerThan } from '../src/meetupWide.ts'
import { readFileSync } from 'node:fs'
import { isPrivatePage } from '../src/privatePage.ts'

test('F20-10: a tick box whose save failed shows what is kept, not what was tapped', async () => {
  const kept = { hidden: false }
  const el = { checked: true } // tapped
  await assert.rejects(tick({ target: el }, async () => { throw new Error('offline') }, () => kept.hidden))
  assert.equal(el.checked, false)
  el.checked = true
  await tick({ target: el }, async on => { kept.hidden = on }, () => kept.hidden)
  assert.equal(el.checked, true)
})

test('F22-14: what is kept for the one signed in goes when they sign out, one that fails stops no other', () => {
  const went = []
  onSignedOut(who => { went.push(['a', who]); throw new Error('x') })
  onSignedOut(who => went.push(['b', who]))
  signedOut('customer')
  signedOut('staff')
  assert.deepEqual(went, [['a', 'customer'], ['b', 'customer'], ['a', 'staff'], ['b', 'staff']])
  assert.equal(ofWho('/customer/videos'), 'customer')
  assert.equal(ofWho('/branches/3/videos'), 'staff')
})

test('B47a-10: who may see a meetup already out gets wider, never narrower', () => {
  for (const [was, now, ok] of [['', 'groups', true], ['public', 'public', true], ['groups', 'link', true], ['groups', 'public', true], ['link', 'public', true],
    ['public', 'link', false], ['public', 'groups', false], ['link', 'groups', false]]) assert.equal(widerThan(was, now), ok, `${was} to ${now}`)
})

test('F11…-13: the inbox and a news shown before it is out are pages for one person, never indexed', () => {
  for (const path of ['/messages', '/messages/12', '/news/preview/abc', '/me', '/orders/7']) assert.equal(isPrivatePage(path), true, path)
  for (const path of ['/news', '/news/12', '/s/store', '/plaza']) assert.equal(isPrivatePage(path), false, path)
  // the first words of the addresses are the same in the page, the server and nginx
  const words = file => readFileSync(new URL(file, import.meta.url), 'utf8').match(/\(merchant\|admin\|[a-z|-]+\)/)?.[0].slice(1, -1).split('|').sort()
  const page = words('../src/privatePage.ts')
  assert.ok(page.includes('messages'))
  for (const file of ['../../internal/app/seo.go', '../../deploy/nginx.conf']) assert.deepEqual(words(file), page, file)
})
