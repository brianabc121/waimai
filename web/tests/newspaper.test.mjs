// The writing page's paper (docs/NEWS_DESK_DESIGN.md §5, §6.1): what typed
// and pasted words become, where a sentence is, and the check tab's rows.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { blankBlock, blockOf, blocksOf, bodyRunes, insertsFor, pasted, shortcut, slashQuery, stillMissing, systemRows, moveFacts, diffChars, diffStory } from '../src/views/admin/news/paperText.ts'

test('a line begun as in chat becomes a heading, a list or a quote', () => {
  assert.deepEqual(shortcut('## 怎么买票'), { t: 'h', rest: '怎么买票' })
  assert.deepEqual(shortcut('- 带好护照'), { t: 'ul', rest: '带好护照' })
  assert.deepEqual(shortcut('• 带好护照'), { t: 'ul', rest: '带好护照' })
  assert.deepEqual(shortcut('1. 先预约'), { t: 'ul', rest: '先预约' })
  assert.deepEqual(shortcut('> 我们会加开航班'), { t: 'quote', rest: '我们会加开航班' })
  assert.equal(shortcut('#怎么买票'), null, 'no space after: words, not a heading')
  assert.equal(shortcut('-5 度'), null)
  assert.equal(shortcut('马尼拉 - 厦门'), null, 'only at the start')
})

test('"/" at the start of an empty paragraph opens the menu, what follows narrows it', () => {
  assert.equal(slashQuery('/'), '')
  assert.equal(slashQuery('/xbt'), 'xbt')
  assert.equal(slashQuery('/小标题'), '小标题')
  assert.equal(slashQuery('马尼拉/厦门'), null)
  assert.equal(slashQuery('/ 小标题'), null, 'a space closes it')
  const label = t => ({ p: '段落', h: '小标题', ul: '列表', quote: '引用', img: '图片', store: '店铺卡', table: '表格', bars: '占比图' })[t]
  assert.deepEqual(insertsFor('', label).length, 8)
  assert.deepEqual(insertsFor('小标', label), ['h'])
  assert.deepEqual(insertsFor('xbt', label), ['h'])
  assert.deepEqual(insertsFor('tp', label), ['img'])
  assert.deepEqual(insertsFor('表格', label), ['table'])
  assert.deepEqual(insertsFor('表', label), ['ul', 'table'], '列表 and 表格 both')
  assert.deepEqual(insertsFor('zzz', label), [])
})

test('pasted words: a paragraph a line; cells split by tabs are a table', () => {
  assert.deepEqual(pasted('第一段\r\n\r\n第二段  \n'), { lines: ['第一段', '第二段'] })
  assert.deepEqual(pasted('一行'), { lines: ['一行'] })
  assert.deepEqual(pasted('#\t商品\t店铺\n1\t小炒肉\t一品湘\n2\t珍珠奶茶\t茶小白\n'),
    { head: ['#', '商品', '店铺'], rows: [['1', '小炒肉', '一品湘'], ['2', '珍珠奶茶', '茶小白']] })
  assert.deepEqual(pasted('一行有\t制表符'), { lines: ['一行有 制表符'] }, 'one line with a tab is words')
})

test('pasted lines keep what they were: headings, quotes, one list for the lines in a row', () => {
  assert.deepEqual(blocksOf(['## 怎么买票', '- 官网', '- 柜台', '记得带护照', '> 我们会加开航班', '- 另一张单子']), [
    { t: 'h', x: '怎么买票' }, { t: 'ul', items: ['官网', '柜台'] }, { t: 'p', x: '记得带护照' }, { t: 'quote', x: '我们会加开航班', by: '' }, { t: 'ul', items: ['另一张单子'] }])
})

test('the likeness check\'s sentence is found in its block', () => {
  const body = [{ t: 'p', x: '厦门航空和南方航空宣布，春运期间加开马尼拉往返厦门、广州的航班，共 12 班。' }, { t: 'h', x: '怎么买票' },
    { t: 'ul', items: ['加班机已经可以在两家航空公司的官网订票', '去年同期票价约一万八千比索'] }]
  assert.equal(blockOf(body, '春运期间加开马尼拉往返厦门、广州的航班'), 0)
  assert.equal(blockOf(body, '去年同期票价约一万八千比索'), 2)
  assert.equal(blockOf(body, '春运期间加开马尼拉往返厦门、广州的航班，共 12 班。怎么买票'), 0, 'run past the block: its first words')
  assert.equal(blockOf(body, '没有这一句'), -1)
})

test('the text counts as the server counts it', () => {
  assert.equal(bodyRunes([{ t: 'p', x: '十个字十个字十个字十' }, { t: 'img', url: 'x', x: '说明' }, { t: 'table', x: '', head: ['甲', '乙'], rows: [['1', '22']] }]), 10 + 2 + 2 + 3)
  assert.deepEqual(blankBlock('ul', '一'), { t: 'ul', items: ['一'] })
  assert.deepEqual(blankBlock('quote'), { t: 'quote', x: '', by: '' })
})

const story = { kind: 'report', title: '春运加班机：马尼拉至厦门、广州 1 月新增 12 班', dek: '一月加开航班。', body: 236, lim: [150, 5000], impact: 2, sources: 3, missing: [], similar: 0, refs: true }

test('a report that has it all: every row green', () => {
  const rows = systemRows(story)
  assert.deepEqual(rows.map(r => r.k), ['title', 'dek', 'body', 'impact', 'sources', 'pictures', 'where', 'similar_none'])
  assert.ok(rows.every(r => r.ok))
  assert.equal(stillMissing(rows, 0, 0), 0)
})

test('what is missing turns red, says what and where a click goes', () => {
  const rows = systemRows({ ...story, title: '', missing: ['title', 'cover_credit', 'where', 'impact'], similar: 2 })
  const bad = rows.filter(r => !r.ok)
  assert.deepEqual(bad.map(r => [r.k, r.jump]), [['title_none', 'title'], ['impact', 'impact'], ['cover_credit', 'cover'], ['where_none', 'set:where'], ['similar', 'similar']])
  assert.equal(stillMissing(rows, 3, 1), 5 + 1 + 1, 'the facts not checked are one thing; each box is one')
})

test('each kind has its rows: a link its address, a copy its licence, a brief no cover', () => {
  assert.deepEqual(systemRows({ ...story, kind: 'link', dek: '', missing: ['dek', 'link'] }).map(r => r.k), ['title', 'dek_none', 'link_none', 'sources', 'where'])
  assert.deepEqual(systemRows({ ...story, kind: 'repost', refs: false, missing: ['license'] }).map(r => r.k), ['title', 'dek', 'body', 'sources', 'license_none', 'where'])
  assert.deepEqual(systemRows({ ...story, kind: 'brief', refs: false }).map(r => r.k), ['title', 'dek', 'body', 'sources', 'where'])
  assert.deepEqual(systemRows({ ...story, kind: 'brief', refs: false, missing: ['img_credit'] }).find(r => r.k === 'img_credit')?.jump, 'img')
})

// A fact follows its words (docs/NEWS_DESK_DESIGN.md §6.2): changed, it is
// its new words to check again; touched only at its edge, it stays; all gone,
// it is dropped. The cases worked out by hand.
test('moveFacts', () => {
  // ₱18,000 → ₱19,000: the change is inside the fact
  assert.deepEqual(moveFacts([{ x: '₱18,000', ok: true }], '电费涨到₱18,000起', '电费涨到₱19,000起'), [{ x: '₱19,000', ok: false }])
  // typed right after it: nothing moved
  assert.equal(moveFacts([{ x: '马卡蒂市', ok: true }], '马卡蒂市停电', '马卡蒂市今天停电'), null)
  // a character put inside it
  assert.deepEqual(moveFacts([{ x: '马卡蒂市', ok: true }], '马卡蒂市', '马卡蒂新市'), [{ x: '马卡蒂新市', ok: false }])
  // deleted with what is around it: dropped; another fact kept as it is
  const other = { x: '停电', ok: true, how: 'ok' }
  assert.deepEqual(moveFacts([{ x: '马卡蒂市', ok: true }, other], '停电在马卡蒂市。', '停电在。'), [other])
})

// 和上次比 (docs/NEWS_DESK_DESIGN.md §10.2): two stories compared line by
// line, a line changed character by character; a run of changes is one
// place. Worked out by hand.
test('diffChars and diffStory', () => {
  assert.deepEqual(diffChars('₱18,000起', '₱19,000起'), [{ k: 'same', x: '₱1' }, { k: 'del', x: '8' }, { k: 'add', x: '9' }, { k: 'same', x: ',000起' }])
  assert.deepEqual(diffChars('', '新'), [{ k: 'add', x: '新' }])
  const a = { title: '台风逼近吕宋', dek: '', body: [{ t: 'p', x: '明天停课' }], impact: [] }
  const b = { title: '台风逼近吕宋岛', dek: '', body: [{ t: 'p', x: '明天停课' }, { t: 'p', x: '注意安全' }], impact: [] }
  const d = diffStory(a, b)
  assert.deepEqual(d.lines, [
    { what: 'title', parts: [{ k: 'same', x: '台风逼近吕宋' }, { k: 'add', x: '岛' }] },
    { what: 'body', parts: [{ k: 'same', x: '明天停课' }] },
    { what: 'body', parts: [{ k: 'add', x: '注意安全' }] },
  ])
  assert.equal(d.changes, 2)
  // the same story: nothing changed
  assert.equal(diffStory(a, a).changes, 0)
  // a list's line taken out, 影响 changed in two places
  const c = { title: 'T', dek: '', body: [{ t: 'ul', items: ['护照', '照片'] }], impact: ['三月一日前报到'] }
  const e = { title: 'T', dek: '', body: [{ t: 'ul', items: ['护照'] }], impact: ['三月五日后报到'] }
  const de = diffStory(c, e)
  assert.deepEqual(de.lines.slice(1), [
    { what: 'body', parts: [{ k: 'same', x: '• 护照' }] },
    { what: 'body', parts: [{ k: 'del', x: '• 照片' }] },
    { what: 'impact', parts: [{ k: 'same', x: '• 三月' }, { k: 'del', x: '一' }, { k: 'add', x: '五' }, { k: 'same', x: '日' }, { k: 'del', x: '前' }, { k: 'add', x: '后' }, { k: 'same', x: '报到' }] },
  ])
  assert.equal(de.changes, 3)
})
