// Texts of training exams, the third batch's second half
// (docs/TRAINING_EXAM_DESIGN.md §5.1, §8.2): questions from Excel, AI
// drafts, an exam's analysis, the scores as a sheet.
import { extend } from '../../i18n'

extend({
  'exm.src.excel': ['Excel', 'Excel'],
  'exm.src.ai': ['AI', 'AI'],
  'exm.bank.import': ['Excel 导入', 'Import from Excel'],
  'exm.bank.ai': ['AI 出题', 'AI questions'],
  'exm.bank.drafts': ['AI 草稿', 'AI drafts'],
  'exm.bank.draft': ['草稿', 'Draft'],
  'exm.bank.drafts_note': ['AI 出的题先放在这里。一道道看过（可以改），点“收进题库”才会出现在练习和考试里。', 'Questions the AI wrote wait here. Look at each (change it if needed); only “Keep” puts it in practice and exams.'],
  'exm.bank.keep': ['收进题库', 'Keep'],
  'exm.bank.keep_all': ['全部收进题库（{n} 道）', 'Keep all ({n})'],
  'exm.bank.kept': ['收进题库 {n} 道', '{n, plural, one {# question kept} other {# questions kept}}'],

  // Excel (§5.1 3)
  'exm.im.title': ['Excel 导入题目', 'Import questions from Excel'],
  'exm.im.sub': ['先下载模板，一行一道题。选好文件先看每一行会怎样，确认了才导入；题库里已经有的题会跳过。', 'Download the template: a question a row. Each row is shown first with what becomes of it; questions the bank has already are left out.'],
  'exm.im.template': ['下载模板', 'Template'],
  'exm.im.choose': ['选择文件', 'Choose a file'],
  'exm.im.col.row': ['行', 'Row'],
  'exm.im.col.chapter': ['章节', 'Chapter'],
  'exm.im.col.result': ['结果', 'Result'],
  'exm.im.r.new': ['新题', 'New'],
  'exm.im.r.same': ['已有，跳过', 'Had already'],
  'exm.im.r.error': ['不能导入', 'Cannot import'],
  'exm.im.sum': ['新题 {a} · 已有 {b} · 有问题 {c}', 'New {a} · had already {b} · with problems {c}'],
  'exm.im.go': ['导入 {n} 道', 'Import {n}'],
  'exm.im.done': ['导入了 {n} 道题', '{n, plural, one {# question imported} other {# questions imported}}'],
  'exm.im.e.chapter': ['没有这个标题的手册（空着或写“其他”＝不属于哪份手册）', 'No manual has this title (empty or 其他 for no manual)'],
  'exm.im.e.kind': ['题型写“判断”“单选”或“多选”', 'Kind: 判断, 单选 or 多选 (yesno, one, many)'],
  'exm.im.e.text': ['题目空着或太长', 'The question is empty or too long'],
  'exm.im.e.options': ['单选、多选要 2–6 个选项，从选项A 起连着写', 'One and many need 2 to 6 options, from A on without gaps'],
  'exm.im.e.answer': ['答案：判断写“对”“错”，单选写一个字母，多选写几个字母', 'Answer: yes or no; one letter for one answer; letters for several'],
  'exm.im.e.explain': ['解析超过 300 字', 'The explanation is over 300 characters'],
  'exm.im.e.twice': ['和上面一行是同一道题', 'The same question as a row above'],

  // AI drafts (§5.1 4)
  'exm.ai.title': ['AI 出题', 'AI questions'],
  'exm.ai.sub': ['选手册，每份出 5 道（带答案、解析和对应的步骤）。先放进“AI 草稿”，看过才收进题库。', 'Pick manuals: 5 questions of each (with the answer, why, and the step). They wait in “AI drafts” until kept.'],
  'exm.ai.left': ['今天还能用 {n} 次，每份手册算一次', '{n, plural, one {# ask} other {# asks}} left today, one a manual'],
  'exm.ai.max': ['一次最多 {n} 份', 'At most {n} at once'],
  'exm.ai.go': ['出题', 'Write them'],
  'exm.ai.working': ['正在出题…', 'Writing…'],
  'exm.ai.made': ['出了 {n} 道，在“AI 草稿”里', '{n, plural, one {# question} other {# questions}} in “AI drafts”'],
  'exm.ai.n_made': ['{n} 道', '{n}'],
  'exm.ai.e.TRAINING_AI_SHORT': ['字太少，出不了题', 'Too few words'],
  'exm.ai.e.AI_WRITE_LIMIT': ['今天的次数用完了', 'No asks left today'],
  'exm.ai.e.AI_WRITE_FAILED': ['没写出来，稍后再试', 'Nothing written; try later'],
  'exm.ai.none': ['没有你能出题的手册', 'No manual you can write questions for'],

  // an exam's analysis (§8.2)
  'exm.an.open': ['分析', 'Analysis'],
  'exm.an.sum': ['{p} 人考过 · 交卷 {n} 次 · 合格 {a} 人 · 平均 {s} 分', '{p} took it · {n} handed in · {a} passed · average {s}'],
  'exm.an.bands': ['每人最高分', 'Each person’s best'],
  'exm.an.band0': ['60 以下', 'Below 60'],
  'exm.an.worst': ['错得最多的题', 'Most often wrong'],
  'exm.an.worst_line': ['{a} 个人里错了 {b} 个', '{b} of {a} got it wrong'],
  'exm.an.hint_step': ['手册《{title}》第 {n} 步“{step}”可能没讲清楚', 'Manual “{title}”, step {n} “{step}”, may not tell it well'],
  'exm.an.hint': ['手册《{title}》可能没讲清楚', 'Manual “{title}” may not tell it well'],
  'exm.an.go': ['去看看', 'Look'],
  'exm.an.none': ['还没有人错过题', 'Nobody got one wrong yet'],
  'exm.an.empty': ['还没有人交卷', 'Nobody handed one in yet'],
  'exm.s.export': ['导出 Excel', 'Export to Excel'],
})
