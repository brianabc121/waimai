// What the person does with the helper once HelperRoot is there (docs/HELPER_DESIGN.md
// §7, §12): put it away and undo, open it again, move it, its look, how many
// tips, 最近问过. Kept out of helper.ts, which the first-screen button loads
// with the page (18.1): none of this is needed before HelperRoot.
import { helper, type Prefs, save, staffSide } from './helper'

// setTips: 偶尔 / 多一点 / 安静 (ZS50); hello: the hello was said (ZS49);
// unquiet: 想听提示点这里 ends the week of quiet (ZS46)
export function setTips(tips: Prefs['tips']) {
  helper.prefs = { ...helper.prefs, tips }
  void save({ tips: tips || 'some' })
}
export function hello(quiet: boolean) {
  helper.prefs = { ...helper.prefs, intro_done: true, ...(quiet ? { tips: 'quiet' as const } : {}) }
  void save(quiet ? { intro_done: true, tips: 'quiet' } : { intro_done: true })
}
export function unquiet() {
  helper.prefs = { ...helper.prefs, quiet_until: null, ignored_run: 0, ...(helper.prefs.tips === 'quiet' ? { tips: '' as const } : {}) }
  void save({ clear_quiet: true, tips: helper.prefs.tips || 'some' })
}
export const resting = () => !!helper.prefs.quiet_until && new Date(helper.prefs.quiet_until).getTime() > Date.now()

// endOfDay: the person's midnight, in their own time zone
function endOfDay(): string {
  const d = new Date()
  d.setHours(24, 0, 0, 0)
  return d.toISOString()
}

// closeAs puts the button away (ZS3): for today, or until it is opened again.
export function closeAs(state: 'today_off' | 'off') {
  helper.before = { ...helper.prefs }
  helper.prefs = { ...helper.prefs, state, off_until: state === 'today_off' ? endOfDay() : null }
  helper.asking = false
  helper.panel = false
  helper.closed = state
  void save({ state, ...(state === 'today_off' ? { off_until: helper.prefs.off_until } : {}) })
}
// undo is the toast's 撤销
export function undoClose() {
  const b = helper.before
  helper.closed = ''
  if (!b) return
  helper.prefs = b
  helper.before = null
  void save({ state: b.state, ...(b.state === 'today_off' ? { off_until: b.off_until } : {}) })
}
// reopen: the switch in 我的 → 帮助, the back office's 功能助手 row (ZS4)
export function reopen() {
  helper.prefs = { ...helper.prefs, state: 'on', off_until: null }
  helper.closed = ''
  void save({ state: 'on' })
}

// place keeps where the button was dragged to (ZS5): which side, and how
// high as a share of the screen (null: where it starts)
export function place(side: 'left' | 'right', y: number | null) {
  helper.prefs = { ...helper.prefs, side, y }
  void save(y === null ? { side, clear_y: true } : { side, y })
}
export function setLook(l: '' | 'pet' | 'plain') {
  helper.prefs = { ...helper.prefs, look: l }
  void save({ look: l })
}

// what was looked up last (最近问过), kept in this browser by side; not on a
// till or a shared screen, where the next person would see it
const RECENT = 'hm.fh.recent.'
export function recent(): string[] {
  if (!helper.side) return []
  try { return JSON.parse(localStorage.getItem(RECENT + helper.side) ?? '[]') } catch { return [] }
}
export function remember(id: string) {
  if (!helper.side || shared()) return
  const list = [id, ...recent().filter(x => x !== id)].slice(0, 5)
  try { localStorage.setItem(RECENT + helper.side, JSON.stringify(list)) } catch { /* not kept */ }
}
export function forget() {
  if (helper.side) try { localStorage.removeItem(RECENT + helper.side) } catch { /* nothing */ }
}
// shared: a device more than one person uses (ZS34): the table's tablet and
// the code on a table, the store's tills, a station's workbench
export const shared = () => /^\/(t\/|ipad)/.test(location.pathname) ||
  staffSide() && (helper.side === 'work' || /^\/merchant\/order\//.test(location.pathname))
