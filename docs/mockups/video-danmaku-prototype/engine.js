// 弹幕怎么排（docs/VIDEO_DANMAKU_DESIGN.md 第 5 节）。效果图和能动的样子（demo.html）用的是同一份，
// 不碰页面，只算：哪条评论、第几秒、第几行出来。位置由视频时间直接算出来，所以暂停、拖动都不用另外管。

// box: 画面有多宽多高 → 字多大、行多高、放几行（DK1、DK2）
function rowsOf(w, h) {
  const [font, line] = w < 600 ? [14, 20] : w < 1200 ? [18, 27] : [24, 36]
  return { font, line, rows: Math.max(1, Math.floor(h / 5 / line)) }
}
// 一条最多 30 个汉字那么长，英文算半个（DK7）
function clip(s, most = 30) {
  let n = 0, out = ''
  for (const c of s.replace(/\s+/g, ' ').trim()) {
    n += c.charCodeAt(0) < 0x2e80 ? 0.5 : 1
    if (n > most) return out + '…'
    out += c
  }
  return out
}
// 15 秒以内一样的话合成一条（DK8）
function merge(list) {
  const out = []
  for (const c of list) {
    const key = c.text.replace(/[\s\p{P}]/gu, '').toLowerCase()
    const old = key && out.find(o => o.key === key && !o.mine && !c.mine && (o.at === undefined) === (c.at === undefined) && (o.at === undefined || Math.abs(o.at - c.at) <= 15))
    if (old) old.n++
    else out.push({ ...c, ref: c, key, n: 1 })
  }
  return out
}
// plan: 有时间的先排；没有时间的从开头一条接一条，插进空着的地方（DK4）
// flight: 一条的头从右边走到左边要几秒；gap: 同一行前后两条至少隔多远；every: 没时间的隔几秒来一条
// rate: 倍速看的时候走得一样快（DK5）；keep: 已经在飞的，看到一半多了一条评论，它们原地不动
function plan(comments, { w, h, secs, measure, flight = 8, gap = 48, every = 2.5, wait = 3, rate = 1, keep = [] }) {
  const { rows, font, line } = rowsOf(w, h), v = w / flight / rate
  const list = merge(comments).map(c => { const s = clip(c.text) + (c.n > 1 ? ' ×' + c.n : ''); return { ...c, s, w: measure(s, font, c) } })
    .filter(c => !keep.some(k => k.ref === c.ref))
  const busy = Array.from({ length: rows }, () => []) // 每一行占着的时间段
  const free = (r, a, b) => busy[r].every(([x, y]) => b <= x || a >= y)
  const out = [...keep]
  for (const k of keep) busy[k.row].push([k.start, k.start + (k.w + gap) / v])
  const put = (c, t, most) => {
    const long = (c.w + gap) / v
    for (let k = 0; k <= most; k += 0.25) {
      const at = t + k
      if (at > secs - 1) return false
      // 空得最久的那一行
      const ok = [...Array(rows).keys()].filter(r => free(r, at, at + long))
        .sort((a, b) => last(a, at) - last(b, at) || a - b)
      if (!ok.length) continue
      busy[ok[0]].push([at, at + long]); out.push({ ...c, start: at, row: ok[0] })
      return true
    }
    return false
  }
  const last = (r, at) => Math.max(-1, ...busy[r].filter(([, y]) => y <= at).map(([, y]) => y))
  // 自己刚写的先占位置，最多等一分钟；别人的等不到空就不飘
  for (const c of list.filter(c => c.at !== undefined).sort((a, b) => !!b.mine - !!a.mine || a.at - b.at)) put(c, c.at, (c.mine ? 60 : wait) * rate)
  let t = 1
  for (const c of list.filter(c => c.at === undefined)) { if (!put(c, t, secs)) break; t = out[out.length - 1].start + every * rate }
  return { list: out.sort((a, b) => a.start - b.start), v, rows, font, line }
}
// 第 t 秒每条在哪
const shownAt = (p, t, w) => p.list.map(c => ({ ...c, x: w - (t - c.start) * p.v })).filter(c => c.x < w && c.x > -c.w)
if (typeof module !== 'undefined') module.exports = { rowsOf, clip, merge, plan, shownAt }
