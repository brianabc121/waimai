// Texts of training exams, the third batch (docs/TRAINING_EXAM_DESIGN.md
// §6.4, §6.5, §7.3, §10): mock exams, three a day, the hardest questions,
// asking again before a pass runs out, leaving the page, one phone at a time.
import { extend } from '../../i18n'

extend({
  // practice home (效果图 05)
  'exm.mode.mock': ['模拟考试', 'Mock exam'],
  'exm.mode.daily': ['每日 3 题', 'Three a day'],
  'exm.mode.hard': ['易错题', 'Often wrong'],
  'exm.mock_sub': ['照考试的题数和时间', 'As the real one'],
  'exm.hard_sub': ['全店最难 {n} 题', 'The {n} hardest'],
  'exm.empty.hard': ['还没有易错题：一道题有 5 人次以上答过才算', 'None yet: a question counts once it was answered 5 times'],
  'exm.h.mock': ['最近一次模拟 {s} 分 · 最近 3 次平均 {a} 分', 'Last mock {s} · last 3 average {a}'],
  'exm.h.mock_one': ['最近一次模拟 {s} 分', 'Last mock {s}'],
  'exm.h.pending': ['待考', 'To take'],

  // mock exams (§6.5)
  'exm.m.choose': ['模拟哪一场？', 'Which one?'],
  'exm.m.choose_sub': ['照那场的题数、时间、及格线出题，不算成绩、不用机会。', 'Same questions, time and pass mark; no score kept, no try used.'],
  'exm.m.all': ['全题库', 'The whole bank'],
  'exm.m.all_rules': ['{n} 题 · {m} 分钟 · {p} 分及格', '{n} questions · {m} min · {p} to pass'],
  'exm.m.note': ['模拟考试：不算成绩、不用机会', 'Mock exam: no score kept, no try used'],
  'exm.m.kept': ['模拟成绩只有你自己看得到，记最近 10 次。错题已加进错题本。', 'Only you see mock scores; the last 10 are kept. The wrong ones are in your wrong book.'],
  'exm.m.again': ['再模拟一次', 'Another one'],

  // three a day (§6.4, 效果图 09)
  'exm.d.strip': ['今天 3 道题，1 分钟', 'Three questions today, a minute'],
  'exm.d.go': ['做题', 'Go'],
  'exm.d.close': ['今天不做了', 'Not today'],
  'exm.d.done': ['答对 {m} 道，错题明天再出', '{m} right; the wrong ones come back tomorrow'],

  // taking an exam (§10)
  'exm.w.left_page': ['离开了考试页面 {n} 次，已记录', 'Left the exam page {n, plural, one {# time} other {# times}}: noted'],
  'exm.e.other_phone': ['正在另一台手机上考试。那台手机 2 分钟没有动静后，才能在这里接着考。', 'This exam is open on another phone. It can go on here once that one is quiet for 2 minutes.'],

  // asking again before a pass runs out (§7.3)
  'exm.w.renew': ['复考', 'Retake'],
  'exm.w.renew_note': ['合格证 {day} 到期，请重考', 'The certificate ends {day}: take it again'],
  'exm.c.renewing': ['复考中', 'Retaking'],

  // scores (§8.2, §10)
  'exm.s.renew': ['复考 {day}', 'Retake {day}'],
  'exm.s.flag': ['有一次离开考试页面超过 3 次', 'Left the page more than 3 times in a try'],
  'exm.s.leaves': ['离开 {n} 次', 'left {n}'],
  'exm.s.mocks': ['模拟 {n} 次 · 最高 {s}', '{n} mocks · best {s}'],
  'exm.s.practice_sub3': ['30 天练了几天 · 正确率 · 模拟考', 'days in 30 · share right · mocks'],

  // settings (§8.3)
  'exm.set.daily': ['每日 3 题', 'Three a day'],
  'exm.set.daily_hint': ['员工上班后，任务页顶部出现“今天 3 道题”，不推送、可以关掉', 'After clocking in, staff see “Three questions today” on top; no push, they may close it'],

  // 我的
  'exm.my.certs': ['合格证', 'Certificates'],
})
