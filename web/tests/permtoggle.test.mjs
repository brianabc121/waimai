// Run with: node --test tests/permtoggle.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { pinnedPerms, togglePerm } from '../src/permToggle.ts'

const catalog = [
  { code: 'order.view', locked_cashier: true },
  { code: 'order.handle', requires: ['order.view'] },
  { code: 'member.view' },
  // a locked one that needs another (review 5b80f72 F03-21)
  { code: 'shift.count', locked_cashier: true, requires: ['member.edit'] },
  { code: 'member.edit', requires: ['member.view'] },
  { code: 'card.send', requires: ['member.edit'] },
]

test('ticking ticks what it needs, unticking unticks what needs it', () => {
  assert.deepEqual(togglePerm(catalog, 'manager', [], 'card.send'), ['member.view', 'member.edit', 'card.send'])
  assert.deepEqual(togglePerm(catalog, 'manager', ['member.view', 'member.edit', 'card.send'], 'member.view'), [])
  assert.deepEqual(togglePerm(catalog, 'manager', ['order.view', 'order.handle'], 'order.view'), [])
})

test('a locked one stays, and so does what it needs', () => {
  const ticked = ['order.view', 'order.handle', 'member.view', 'shift.count', 'member.edit', 'card.send']
  assert.deepEqual([...pinnedPerms(catalog, 'cashier', ticked)].sort(), ['member.edit', 'member.view'])
  // order.view is locked for the cashier: nothing changes
  assert.deepEqual(togglePerm(catalog, 'cashier', ticked, 'order.view'), ticked)
  // member.view is needed by member.edit, which the locked shift.count needs: it stays
  assert.deepEqual(togglePerm(catalog, 'cashier', ticked, 'member.view'), ticked)
  assert.deepEqual(togglePerm(catalog, 'cashier', ticked, 'member.edit'), ticked)
  // one the locked ones do not need still goes
  assert.deepEqual(togglePerm(catalog, 'cashier', ticked, 'card.send'), ['order.view', 'order.handle', 'member.view', 'shift.count', 'member.edit'])
  // managers have nothing locked
  assert.deepEqual(pinnedPerms(catalog, 'manager', ticked).size, 0)
  assert.deepEqual(togglePerm(catalog, 'manager', ticked, 'member.view'), ['order.view', 'order.handle'])
})
