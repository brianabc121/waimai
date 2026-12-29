// The writing page's paper (docs/NEWS_DESK_DESIGN.md §5, §6.1): what typed
// and pasted words become, where a sentence is, and the check tab's rows.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { blankBlock, blockOf, blocksOf, bodyRunes, factsAgain, insertsFor, pasted, shortcut, slashQuery, stillMissing, systemRows, followFacts, markId, nearest, diffChars, diffStory, storyTexts, daysOf } from '../src/views/admin/news/paperText.ts'
import { placesOf, sortCopies } from '../src/views/admin/news/keptCopies.ts'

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
  // an empty cell at a row's end is a cell (review d70f746 F24-25)
  assert.deepEqual(pasted('线路\t票价\r\n马尼拉到宿务\t\r\n马尼拉到厦门\t18,000\r\n'),
    { head: ['线路', '票价'], rows: [['马尼拉到宿务', ''], ['马尼拉到厦门', '18,000']] })
  assert.deepEqual(pasted('第一段\t\n第二段\t\n'), { lines: ['第一段', '第二段'] }, 'a tab at the end only: words')
})

test('pasted lines keep what they were: headings, quotes, one list for the lines in a row', () => {
  assert.deepEqual(blocksOf(['## 怎么买票', '- 官网', '- 柜台', '记得带护照', '> 我们会加开航班', '- 另一张单子']), [
    { t: 'h', x: '怎么买票' }, { t: 'ul', items: ['官网', '柜台'] }, { t: 'p', x: '记得带护照' }, { t: 'quote', x: '我们会加开航班', by: '' }, { t: 'ul', items: ['另一张单子'] }])
  // numbered lines keep their numbers, the first too (review d70f746 F24-26)
  assert.deepEqual(blocksOf(['1. 先预约', '2. 再交钱', '3. 取件']), [{ t: 'p', x: '1. 先预约' }, { t: 'p', x: '2. 再交钱' }, { t: 'p', x: '3. 取件' }])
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
test('followFacts', () => {
  const one = (facts, before, after) => followFacts(facts, [before], [after])?.facts ?? null
  // ₱18,000 → ₱19,000: the change is inside the fact
  assert.deepEqual(one([{ x: '₱18,000', ok: true }], '电费涨到₱18,000起', '电费涨到₱19,000起'), [{ x: '₱19,000', ok: false }])
  // typed right after it: nothing moved
  assert.equal(one([{ x: '马卡蒂市', ok: true }], '马卡蒂市停电', '马卡蒂市今天停电'), null)
  // a character put inside it
  assert.deepEqual(one([{ x: '马卡蒂市', ok: true }], '马卡蒂市', '马卡蒂新市'), [{ x: '马卡蒂新市', ok: false }])
  // deleted with what is around it: dropped; another fact kept as it is
  const other = { x: '停电', ok: true, how: 'ok' }
  assert.deepEqual(one([{ x: '马卡蒂市', ok: true }, other], '停电在马卡蒂市。', '停电在。'), [other])
})

// Review d70f746 F24-2, -3, -23: whatever changed the words. Worked out by hand.
test('a fact is followed over the whole story', () => {
  const wage = { x: '695 比索', ok: true, how: 'ok' }, day = { x: '1 月 1 日', ok: true, how: 'ok' }
  // changed in the title only: the text still says the old one, checked; the title's is to check
  const said = ['最低工资涨到 695 比索', '一句导语', '从 1 月 1 日起，涨到 695 比索。']
  const t2 = followFacts([wage, day], said, ['最低工资涨到 700 比索', said[1], said[2]])
  assert.deepEqual(t2.facts, [wage, { x: '700 比索', ok: false }, day])
  assert.equal(t2.moved.size, 0)
  // changed where it is said once: the old words lead to the new
  const t3 = followFacts([day, wage], ['标题', '从 1 月 1 日起，涨到 695 比索。'], ['标题', '从 1 月 15 日起，涨到 695 比索。'])
  assert.deepEqual(t3.facts, [{ x: '1 月 15 日', ok: false }, wage])
  assert.deepEqual([...t3.moved], [['1 月 1 日', '1 月 15 日']])
  // a paragraph dragged elsewhere, split before it, or two joined: nothing to check again
  assert.equal(followFacts([wage], ['甲', '涨到 695 比索', '乙'], ['甲', '乙', '涨到 695 比索']), null)
  assert.equal(followFacts([wage], ['工资涨到 695 比索'], ['工资涨到', '695 比索']), null)
  assert.equal(followFacts([wage], ['工资涨到', '695 比索起'], ['工资涨到695 比索起']), null)
  // split inside it: each piece is to check
  assert.deepEqual(followFacts([wage], ['涨到 695 比索起'], ['涨到 69', '5 比索起']).facts, [{ x: '69', ok: false }, { x: '5 比索', ok: false }])
  // pasted over: the words pasted
  assert.deepEqual(followFacts([wage], ['涨到 695 比索，全国一样'], ['涨到七百，全国一样']).facts, [{ x: '七百', ok: false }])
  // a digit put before or after its number makes it another one
  assert.deepEqual(followFacts([wage], ['涨到 695 比索'], ['涨到 1695 比索']).facts, [{ x: '1695 比索', ok: false }])
  assert.deepEqual(followFacts([{ x: '7', ok: false }], ['涨到 7。'], ['涨到 70。']).facts, [{ x: '70', ok: false }])
  assert.equal(followFacts([{ x: '7', ok: true }], ['涨到 7。'], ['涨到 7。。']), null)
  // the paragraph gone, the fact with it; one no longer in the text before is left alone
  assert.deepEqual(followFacts([wage, day], ['1 月 1 日', '695 比索'], ['1 月 1 日']).facts, [day])
  assert.equal(followFacts([{ x: '没写进去的', ok: false }], ['甲'], ['乙']), null)
  // it becomes the words of another fact, checked already: that one stays, once
  assert.deepEqual(followFacts([{ x: '690 比索', ok: false }, wage], ['涨到 690 比索', '是 695 比索'], ['涨到 695 比索', '是 695 比索']).facts, [wage])
  assert.equal(followFacts([], ['甲'], ['乙']), null)
})

// F24-4, -5: a card's mark is known by what it is of; its words found again
test('a mark is known by what it is of, its words found where they are now', () => {
  const m = { field: 'body', block: 2, item: -1, from: 5, to: 8, kind: 'fact', text: '695', fact: 1 }
  assert.equal(markId(m, '695'), markId({ ...m, from: 9, to: 12, fact: 0, kind: 'fact_ok' }, '695'), 'ticked, moved, elsewhere in the list')
  assert.notEqual(markId(m, '695'), markId({ ...m, block: 3 }, '695'))
  assert.notEqual(markId(m, '695'), markId({ ...m, fact: -1, kind: 'style', rule: 'space', key: 'space||695' }, ''))
  assert.equal(nearest('涨到 695，也是 695', '695', 3), 3)
  assert.equal(nearest('已经涨到 695，也是 695', '695', 12), 12)
  assert.equal(nearest('涨到七百', '695', 3), -1)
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

// F24-8: the cover, a picture and the sources are of the story too
test('diffStory sees another cover, picture or source', () => {
  const a = { title: 'T', dek: '', body: [{ t: 'img', url: '/a.jpg', x: '机场', credit: '本站' }], impact: [], cover: { url: '/c1.jpg', credit: '本站' }, sources: [{ name: '移民局', url: 'https://a.ph', use: 'ref' }], link_url: '' }
  const b = { ...a, body: [{ t: 'img', url: '/b.jpg', x: '机场', credit: '本站' }], cover: { url: '/c2.jpg', credit: '本站' }, sources: [{ name: '移民局', url: 'https://b.ph', use: 'ref' }] }
  const d = diffStory(a, b)
  assert.equal(d.changes, 3)
  assert.deepEqual(d.lines[1], { what: 'cover', parts: [{ k: 'del', x: '▣ 本站', url: '/c1.jpg' }, { k: 'add', x: '▣ 本站', url: '/c2.jpg' }] })
  assert.deepEqual(d.lines[2], { what: 'body', parts: [{ k: 'del', x: '▣ 机场 · 本站', url: '/a.jpg' }, { k: 'add', x: '▣ 机场 · 本站', url: '/b.jpg' }] })
  assert.deepEqual(d.lines[3], { what: 'source', parts: [{ k: 'same', x: '移民局 · https://' }, { k: 'del', x: 'a' }, { k: 'add', x: 'b' }, { k: 'same', x: '.ph' }] })
  // the same picture, its caption changed: its words
  assert.deepEqual(diffStory({ ...a, sources: [] }, { ...a, sources: [], body: [{ t: 'img', url: '/a.jpg', x: '码头', credit: '本站' }] }).lines[2].parts,
    [{ k: 'same', x: '', url: '/a.jpg' }, { k: 'same', x: '▣ ' }, { k: 'del', x: '机场' }, { k: 'add', x: '码头' }, { k: 'same', x: ' · 本站' }])
  assert.equal(diffStory(a, { ...a, cover: null }).changes, 1)
  assert.equal(diffStory(a, a).changes, 0)
  // where a link goes
  assert.equal(diffStory({ ...a, link_url: 'https://x.ph/1' }, { ...a, link_url: 'https://x.ph/2' }).changes, 1)
})

// a brief past the time it holds until says so in the check tab too
test('a brief that holds until a time gone by has a row', () => {
  const r = systemRows({ ...story, kind: 'brief', refs: false, missing: ['expires'] }).find(x => !x.ok)
  assert.deepEqual([r.k, r.jump], ['expires_past', 'set:show'])
})

test('the lines a fact may be in: cells and captions too', () => {
  assert.deepEqual(storyTexts({ title: '甲', dek: '乙', body: [{ t: 'ul', items: ['丙', '丁'] }, { t: 'table', x: '戊', head: ['己'], rows: [['庚', '1\u00a0个']] }, { t: 'store', id: 3 }], impact: ['辛'] }),
    ['甲', '乙', '', '丙', '丁', '戊', '己', '庚', '1 个', '', '辛'])
  assert.deepEqual(['', null, undefined, 0, 3, 7.4, 900, NaN].map(daysOf), [7, 7, 7, 0, 3, 7, 365, 7])
})

// F24-16, -17: a copy offered back and what is typed meanwhile each have a place
test('a copy offered back is not written over', () => {
  const kept = {}
  const read = k => kept[k] ?? null, look = (now, own) => sortCopies('nwdesk:5', read, v => v === now, own)
  assert.deepEqual(placesOf('nwdesk:5'), ['nwdesk:5', 'nwdesk:5:2', 'nwdesk:5:3'])
  assert.deepEqual(look('线上的'), { offer: [], drop: [], mine: 'nwdesk:5' })
  kept['nwdesk:5'] = { at: '2026-12-25T01:00', v: '离线写的' }
  let s = look('线上的')
  assert.deepEqual([s.offer.map(c => c.v), s.mine], [['离线写的'], 'nwdesk:5:2'], 'typed now goes to a place of its own')
  kept['nwdesk:5:2'] = { at: '2026-12-25T02:00', v: '又写的' }
  s = look('线上的')
  assert.deepEqual([s.offer.map(c => c.v), s.mine], [['又写的', '离线写的'], 'nwdesk:5:3'], 'the newest first')
  // used the first: its place is the page's own now, the other still offered
  s = look('又写的', 'nwdesk:5:2')
  assert.deepEqual([s.offer.map(c => c.v), s.drop, s.mine], [['离线写的'], [], 'nwdesk:5:2'])
  // one that says what the page says is done with
  assert.deepEqual(look('离线写的').drop, ['nwdesk:5'])
  // no place left: the oldest makes room
  kept['nwdesk:5:3'] = { at: '2026-12-25T03:00', v: '第三次' }
  s = look('线上的')
  assert.deepEqual([s.offer.map(c => c.v), s.mine], [['第三次', '又写的'], 'nwdesk:5'])
})

// Review bea0966 F20+F21+F22+F23+F24+F13-4: a number said twice, the second changed.
test('the number where the change is, not one like it before', () => {
  const x = { x: '695', ok: true }
  const to = (a, b) => followFacts([x], [a], [b])?.facts
  assert.deepEqual(to('涨到695，明天还是695。', '涨到695，明天还是1695。'), [x, { x: '1695', ok: false }])
  assert.deepEqual(to('涨到695，明天还是695。', '涨到695，明天还是6950。'), [x, { x: '6950', ok: false }])
  assert.deepEqual(to('涨到695，明天还是695。', '涨到1695，明天还是695。'), [x, { x: '1695', ok: false }])
})
// F20+…-3: an undo takes back the facts with the words, not what changed elsewhere since
test('facts put back are moved on by what changed since', () => {
  const five = { x: '5人', ok: true, how: 'ok' }
  const kept = [five], lines = ['旧标题', '死了5人'] // as it was when AI's title was used
  // the text became 6 since; the undo is of the title
  const now = ['旧标题', '死了6人'], had = [{ x: '6人', ok: false }]
  assert.deepEqual(factsAgain(kept, lines, now, had), had)
  // ticked meanwhile, it stays so
  assert.deepEqual(factsAgain(kept, lines, now, [{ x: '6人', ok: true, how: 'ok' }]), [{ x: '6人', ok: true, how: 'ok' }])
  // nothing changed since: as they were
  assert.deepEqual(factsAgain(kept, lines, lines, [five]), [five])
  // one added since and still said is not lost; one no longer said is
  const added = { x: '马卡蒂市', ok: false }, gone = { x: '帕赛', ok: true }
  assert.deepEqual(factsAgain(kept, lines, ['旧标题', '死了5人', '马卡蒂市停电'], [five, added, gone]), [five, added])
})
