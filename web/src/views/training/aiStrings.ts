// Texts of the fifth batch of training manuals (docs/TRAINING_DESIGN.md §14,
// §15): the writing help in the editor (steps from words or a PDF, a quiz
// from the steps) and beginning a manual from one of the platform's templates.
import { extend } from '../../i18n'

extend({
  // the writing help
  'trn.ai.steps': ['AI 整理成步骤', 'Steps by AI'],
  'trn.ai.steps_sub': ['粘贴一段做法说明（比如微信里发的），或者选这份手册里的 PDF，AI 整理成步骤草稿，加在最后。', 'Paste instructions (say, from a chat) or pick a PDF of this manual: AI drafts steps and adds them at the end.'],
  'trn.ai.from_text': ['粘贴文字', 'Paste text'],
  'trn.ai.from_pdf': ['用 PDF', 'Use a PDF'],
  'trn.ai.text_ph': ['把做法说明粘贴到这里', 'Paste the instructions here'],
  'trn.ai.count': ['{n} / 8000 字', '{n} / 8000 characters'],
  'trn.ai.pdf_pages': ['{n} 页', '{n, plural, one {# page} other {# pages}}'],
  'trn.ai.pdf_big': ['这份 PDF 太长了，AI 最多读 50 页、20 MB，请粘贴文字。', 'This PDF is too long: AI reads at most 50 pages or 20 MB. Paste the text instead.'],
  'trn.ai.no_pdf_model': ['现在用的模型读不了 PDF，请粘贴文字。', 'The model in use cannot read PDFs. Paste the text instead.'],
  'trn.ai.no_pdfs': ['这份手册里还没有 PDF。', 'This manual has no PDF yet.'],
  'trn.ai.left': ['今天还能用 {n} 次', '{n, plural, one {# use left today} other {# uses left today}}'],
  'trn.ai.go': ['生成', 'Draft'],
  'trn.ai.working': ['AI 正在写，大约要半分钟…', 'AI is writing; about half a minute…'],
  'trn.ai.got': ['整理出 {n} 步。加进手册以后还能改：', '{n, plural, one {# step drafted} other {# steps drafted}}. You can still change them once added:'],
  'trn.ai.add': ['加到最后', 'Add at the end'],
  'trn.ai.added': ['加了 {n} 步，逐步看一遍再发布', 'Added {n, plural, one {# step} other {# steps}}. Check each before publishing'],
  'trn.ai.points': ['关键点 {n} 条', '{n, plural, one {# key point} other {# key points}}'],
  'trn.ai.timer': ['计时 {time}', 'Timer {time}'],
  'trn.ai.table': ['用料 {n} 项', '{n, plural, one {# ingredient} other {# ingredients}}'],
  'trn.ai.check': ['AI 写的是草稿，可能有错，发布前请核对。', 'What AI writes is a draft and may be wrong. Check it before publishing.'],
  'trn.ai.quiz': ['AI 出题', 'Questions by AI'],
  'trn.ai.quiz_add': ['AI 出小测题', 'Quiz by AI'],
  'trn.ai.quiz_got': ['AI 出了 {n} 道题，答案也标好了，看一遍对不对再发布', 'AI wrote {n, plural, one {# question} other {# questions}} with the answers marked. Check them before publishing'],
  'trn.ai.quiz_full': ['小测最多 20 题', 'A quiz has at most 20 questions'],
  'trn.ai.e.off': ['平台还没开通 AI 帮写', 'AI writing help is not switched on'],
  'trn.ai.e.limit': ['今天的 AI 帮写次数用完了，明天再来', 'AI writing help is used up for today. Try again tomorrow'],
  'trn.ai.e.failed': ['AI 这次没写出来，再试一次', 'AI did not manage it this time. Try again'],
  'trn.ai.e.short': ['字太少了，多写几句再让 AI 整理', 'Too few words. Write a few more sentences first'],

  // the platform's templates
  'trn.start.platform': ['用平台模板', 'Platform template'],
  'trn.start.platform_s': ['洗手、食品安全、开收店等通用手册，复制一份再改成你店里的做法。', 'Ready-made manuals on hand washing, food safety, opening and closing and more. Copy one and make it your own.'],
  'trn.ptpl.none': ['你所在的国家暂时没有平台模板', 'No platform templates for your country yet'],
  'trn.ptpl.hint': ['复制后是你自己的草稿，平台以后改模板也不会变。发布前把内容改成你店里的做法。', 'The copy is your own draft: later changes to the template leave it as it is. Make it fit your store before publishing.'],
})
