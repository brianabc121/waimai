// Tables charged by the time used (台球、KTV、球场, docs/SERVICE_DESIGN.md §5.10,
// rule G6): the texts of the tables page and the plan editor, and how a plan
// reads. Every amount comes from the server; the plan is only shown here.
import { extend, money, t } from '../../i18n'
import type { TimedPlan } from '../../service'

extend({
  'vn.nav': ['场地状态', 'Tables'],
  'vn.title': ['场地状态', 'Tables'],
  'vn.sub': ['点空台“开台”开始计时；结账时按块切，平时、高峰各算一行', 'Open a free table to start its clock; at the bill the time is cut into blocks, standard and peak a line each'],
  'vn.peak_from': ['{time} 起高峰价', 'Peak price from {time}'],
  'vn.none': ['还没有计时的场地。到“排班 → 房间和床位”新建一种场地，勾上“按实际用时收钱”。', 'No tables charged by the time yet. In Schedule → Rooms and beds, add a kind and tick "Charge by the time used".'],
  'vn.setup': ['去设置场地', 'Set up tables'],
  'vn.free': ['空闲', 'Free'], 'vn.running': ['计时中', 'Timing'], 'vn.paused': ['暂停', 'Paused'],
  'vn.opened': ['{time} 开台', 'Opened {time}'],
  'vn.next': ['{time} 已预约 · {name} {n} 位', 'Booked {time} · {name}, {n}'],
  'vn.next_short': ['{time} 已预约', 'Booked {time}'],
  'vn.goods_n': ['点了 {n} 样', '{n} items ordered'],
  'vn.guests_n': ['{n} 位', '{n} guests'],
  'vn.walkin': ['散客', 'Walk-in'],
  'vn.open': ['开台', 'Open'], 'vn.open_title': ['开台：{name}', 'Open {name}'],
  'vn.open_phone': ['会员手机号（选填）', "Member's phone (optional)"],
  'vn.open_name': ['称呼（选填）', 'Name (optional)'],
  'vn.open_source': ['顾客从哪来', 'Where the guest came from'],
  'vn.open_guests': ['几位', 'Guests'],
  'vn.open_go': ['开始计时', 'Start the clock'],
  'vn.open_booking': ['预约的客人到了，开台', 'The booked guest is here: open'],
  'vn.minutes': ['用时 {n} 分钟', '{n} minutes so far'],
  'vn.blocks_hint': ['每块按开始时刻取价：{plain} / 块，高峰 {peak} / 块；最后不满一块，超过宽限 {grace} 分钟才收。', 'Each block costs what it costs when it starts: {plain} a block, {peak} at peak; a last short block counts beyond {grace} minutes of grace.'],
  'vn.blocks_hint_flat': ['每块 {plain}；最后不满一块，超过宽限 {grace} 分钟才收。', '{plain} a block; a last short block counts beyond {grace} minutes of grace.'],
  'vn.blocks_hint_on': ['每块按开始时刻取价：{plain} / 块，高峰 {peak} / 块；这一段是暂停后继续或换台后的，没有宽限，不满一块也收一块。', 'Each block costs what it costs when it starts: {plain} a block, {peak} at peak; this stretch goes on after a pause or a move, so it has no grace: a short block counts whole.'],
  'vn.blocks_hint_on_flat': ['每块 {plain}；这一段是暂停后继续或换台后的，没有宽限，不满一块也收一块。', '{plain} a block; this stretch goes on after a pause or a move, so it has no grace: a short block counts whole.'],
  'vn.if_now': ['如果现在结账', 'If billed now'],
  'vn.live_lines': ['这一段（还没写进单）', 'This stretch (not on the bill yet)'],
  'vn.on_bill': ['已在单上：前几段台费、饮料零食', 'On the bill: earlier stretches, drinks and snacks'],
  'vn.segments': ['计时记录', 'Clock record'],
  'vn.seg_row': ['{table} · {from}–{to} · {n} 分钟', '{table} · {from}–{to} · {n} min'],
  'vn.seg_running': ['{table} · {from} 起计时中', '{table} · timing since {from}'],
  'vn.reason.pause': ['暂停', 'paused'], 'vn.reason.switch': ['换台', 'moved'], 'vn.reason.end': ['结账', 'billed'],
  'vn.payable': ['应付', 'To pay'],
  'vn.tax_in': ['其中含税 {amount}', 'Incl. tax {amount}'],
  'vn.switch': ['换台', 'Move table'], 'vn.switch_to': ['换到哪张台', 'Move to'],
  'vn.pause': ['暂停计时', 'Pause'], 'vn.resume': ['继续计时', 'Resume'],
  'vn.add': ['点单', 'Order'],
  'vn.stop': ['结账', 'Bill'], 'vn.stop_total': ['结账 {s}', 'Bill {s}'],
  'vn.stop_ask': ['先停表：这张台的用时按块算进单里，再收钱。继续吗？', 'Stop the clock first: the table time goes on the bill in blocks, then payment. Go on?'],
  'vn.undo': ['开错台', 'Opened by mistake'],
  'vn.undo_ask': ['撤销这次开台？只有没用过宽限时间、也没点东西的才能撤销，单子会取消。', 'Undo this table? Only within the grace and with nothing ordered; the order is cancelled.'],
  'vn.pause_hint': ['暂停：这一段先按块算进单里，台子留给这桌；继续时从新的一段算起，不再有宽限时间（宽限整场只算一次）。', 'Pause: this stretch goes on the bill in blocks and the table stays theirs; resuming starts a new stretch with no grace (the grace is given once a visit).'],
  'vn.switch_hint': ['换到的台从新的一段算起，按那张台自己的价，没有宽限时间（宽限整场只算一次）。', 'The new table starts a new stretch at its own price, with no grace (the grace is given once a visit).'],
  'vn.err.TABLE_BUSY': ['这张台正在用，请换一张', 'This table is in use: pick another'],
  'vn.err.TABLE_USED': ['已经用过宽限时间或点了东西，不能撤销，请结账', 'Used beyond the grace or something was ordered: take the bill'],
  'vn.err.TIMER_RUNNING': ['这张台还在计时或暂停着，请先结账停表', 'The table is still timed or paused: stop it first'],
  'vn.err.TABLE_KIND': ['这张预约约的是另一种场地，请开在同一种的台上；开台以后可以换台', 'This booking is for another kind of table: open it on one of that kind, then move if needed'],
  'vn.err.NOT_TIMED': ['这不是计时的场地', 'This is not a table charged by the time'],

  // the plan editor (排班 → 房间和床位)
  'vn.timed_on': ['按实际用时收钱（台球、KTV、球场这类计时场地）', 'Charge by the time used (billiards, karaoke, courts)'],
  'vn.plan': ['计时价', 'Time price'],
  'vn.block_min': ['每块几分钟', 'Minutes a block'],
  'vn.price': ['平时每块', 'Standard, a block'],
  'vn.peak_price': ['高峰每块', 'Peak, a block'],
  'vn.peaks': ['高峰时段', 'Peak hours'],
  'vn.peaks_hint': ['结束早于开始表示到第二天（18:00–02:00）；不设就没有高峰价', 'An end before the start runs into the next morning (18:00–02:00); none means no peak price'],
  'vn.add_peak': ['加一段高峰', 'Add peak hours'],
  'vn.weekdays': ['工作日', 'Weekdays'], 'vn.weekend': ['周末', 'Weekend'],
  'vn.grace': ['宽限（分钟）', 'Grace (minutes)'],
  'vn.grace_hint': ['最后不满一块时，超出不到这几分钟不收', 'A last short block within this many minutes is free'],
  'vn.min_blocks': ['最少收几块', 'At least (blocks)'],
  'vn.label': ['费用名称（默认“台费”）', 'Name of the fee (台费 by default)'],
  'vn.plan_line': ['每 {min} 分钟一块 · 平时 {plain} · 高峰 {peak} · 宽限 {grace} 分钟 · 最少 {n} 块', 'Blocks of {min} min · {plain} · peak {peak} · {grace} min grace · at least {n}'],
  'vn.plan_line_flat': ['每 {min} 分钟一块 · {plain} · 宽限 {grace} 分钟 · 最少 {n} 块', 'Blocks of {min} min · {plain} · {grace} min grace · at least {n}'],
  'vn.late': ['迟到的客人从什么时候算台费', "A late guest's table time starts"],
  'vn.late_booked': ['从预约的时间算（迟到照算）', 'At the booked time'],
  'vn.late_arrival': ['从到店开台算', 'When the table is opened'],
})

// DAYS are the days of the week, Sunday (0) first, as the plan stores them.
export const DAYS = [0, 1, 2, 3, 4, 5, 6]
export const dayName = (d: number) => new Intl.DateTimeFormat(undefined, { weekday: 'short' }).format(new Date(2026, 0, 4 + d))

// planLine is a plan in one line: "每 30 分钟一块 · 平时 ₱90 · 高峰 ₱120 · …".
export function planLine(p: TimedPlan, currency: string): string {
  const m = (v: number) => money(v, currency)
  const v = { min: p.block_min, plain: m(p.price), peak: m(p.peak_price), grace: p.grace_min, n: p.min_blocks }
  return p.peaks.length ? t('vn.plan_line', v) : t('vn.plan_line_flat', v)
}

// venueErr is an error of the tables page in words.
export function venueErr(e: unknown): string {
  const code = (e as { code?: string }).code
  const k = 'vn.err.' + code
  return code && t(k) !== k ? t(k) : (e as Error).message
}
