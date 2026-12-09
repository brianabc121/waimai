// The platform's training pages (docs/TRAINING_DESIGN.md §15, 效果图 11): the
// templates merchants copy, the space their files take, the writing help's
// switch, a merchant's line. The back office speaks Chinese and English.
import { extend } from '../../i18n'

export interface AdminTemplateStep { id?: number; title: string; body?: string; points?: string[]; timer?: number }
export interface AdminTemplate {
  id: number; title: string; icon: string; summary: string; countries: string[]; steps: AdminTemplateStep[]
  status: 'draft' | 'published'; sort: number; copies: number; published_at: string | null; updated_at: string
}
export interface SpaceRow { merchant_id: number; name: string; used: number; quota: number; custom: boolean; videos: number; docs: number }
export interface Space {
  used: number; merchants: number; db: boolean; default: number
  queue: { waiting: number; running: number; failed: number; avg_seconds: number }
  rows: SpaceRow[]
}
export interface TrainingAISettings { ai_on: boolean; ai_model: string; ai_day: number; line: boolean; pdf: boolean }
export interface MerchantTraining {
  manuals: number; published: number; must: number; must_done: number; custom: boolean
  usage: { used: number; quota: number; db?: boolean }
}

extend({
  'ad.trn.nav': ['培训模板', 'Training templates'],
  'ad.trn.intro': ['平台写的通用手册。商家点“用平台模板”复制一份到自己的手册库，之后各改各的，平台改模板不影响已复制的。平台看不到商家手册的内容。',
    'Manuals the platform writes for everyone. A merchant copies one into its own library with "Platform template"; from then on each is its own, and changing a template changes no copy. The platform never reads what merchants’ manuals say.'],
  'ad.trn.new': ['新建模板', 'New template'],
  'ad.trn.c_tpl': ['模板', 'Template'],
  'ad.trn.c_steps': ['步骤', 'Steps'],
  'ad.trn.c_countries': ['给哪些国家的商家', 'For merchants in'],
  'ad.trn.c_copies': ['复制次数', 'Copies'],
  'ad.trn.c_updated': ['更新', 'Updated'],
  'ad.trn.c_status': ['状态', 'Status'],
  'ad.trn.all_countries': ['全部国家', 'Every country'],
  'ad.trn.st.draft': ['草稿', 'Draft'],
  'ad.trn.st.published': ['上架', 'Published'],
  'ad.trn.edit': ['编辑', 'Edit'],
  'ad.trn.lang_note': ['平台用中文写，自动翻成 12 种语言，商家复制时拿到自己店铺语言的版本；各国标准不同的（保存温度、消防）按国家分开写。',
    'Write in Chinese: templates are translated into 12 languages, and a merchant’s copy is in its store’s language. Where countries differ (food temperatures, fire rules), write one per country.'],
  'ad.trn.empty': ['还没有模板', 'No templates yet'],

  'ad.trn.f_title': ['模板名', 'Title'],
  'ad.trn.f_icon': ['图标（一个表情）', 'Icon (one emoji)'],
  'ad.trn.f_summary': ['一句话介绍', 'One-line summary'],
  'ad.trn.f_countries': ['国家（两位代码，逗号隔开；不填 = 全部国家）', 'Countries (two-letter codes, comma-separated; empty = every country)'],
  'ad.trn.f_status': ['状态', 'Status'],
  'ad.trn.f_sort': ['排序（小的在前）', 'Order (smaller first)'],
  'ad.trn.f_steps': ['步骤', 'Steps'],
  'ad.trn.f_step': ['第 {n} 步', 'Step {n}'],
  'ad.trn.f_step_title': ['标题', 'Title'],
  'ad.trn.f_step_body': ['说明', 'Details'],
  'ad.trn.f_points': ['关键点（一行一条，最多 6 条）', 'Key points (one a line, at most 6)'],
  'ad.trn.f_timer': ['计时（秒，0 = 不计时）', 'Timer (seconds, 0 = none)'],
  'ad.trn.add_step': ['加一步', 'Add a step'],
  'ad.trn.up': ['上移', 'Up'],
  'ad.trn.down': ['下移', 'Down'],
  'ad.trn.remove': ['删掉', 'Remove'],
  'ad.trn.words_only': ['模板只有文字：商家复制后自己加图片和视频。', 'Templates are words only: merchants add their own pictures and videos after copying.'],
  'ad.trn.save': ['保存', 'Save'],
  'ad.trn.saved': ['已保存', 'Saved'],
  'ad.trn.delete': ['删除模板', 'Delete template'],
  'ad.trn.delete_ask': ['删除模板“{name}”？已经复制走的商家手册不受影响。', 'Delete the template "{name}"? Merchants’ copies stay.'],
  'ad.trn.close': ['关闭', 'Close'],

  'ad.trn.space': ['培训空间', 'Training space'],
  'ad.trn.space_default': ['每商户默认 {size}', '{size} a merchant by default'],
  'ad.trn.used_all': ['全平台已用', 'Used in all'],
  'ad.trn.used_all_s': ['{n} 个商户在用', '{n, plural, one {# merchant} other {# merchants}}'],
  'ad.trn.queue': ['视频和文档转换排队', 'Videos and documents waiting'],
  'ad.trn.queue_s': ['正在转 {r} · 平均 {m} 分钟转好', '{r} converting · {m} min on average'],
  'ad.trn.queue_failed': ['近 7 天转换失败 {n} 个', '{n} failed in 7 days'],
  'ad.trn.no_space': ['还没有商户上传培训视频或文档', 'No merchant has uploaded training videos or documents yet'],
  'ad.trn.files': ['视频 {v} · 文档 {d}', '{v} videos · {d} documents'],
  'ad.trn.more_space': ['加空间', 'More space'],
  'ad.trn.quota_gb': ['空间（GB）', 'Space (GB)'],
  'ad.trn.quota_default': ['恢复默认', 'Back to default'],
  'ad.trn.quota_note': ['加空间只是改一个数字，不收钱、不进账。没配对象存储时每商户只有 1 GB、单个视频 50 MB。',
    'Giving space only changes a number: nothing is charged or booked. Without object storage a merchant has 1 GB and videos up to 50 MB.'],
  'ad.trn.custom': ['平台给的', 'Set by the platform'],

  'ad.trn.ai': ['AI 帮写', 'AI writing help'],
  'ad.trn.ai_intro': ['商家在手册编辑器里用：粘贴文字或选 PDF 整理成步骤、按手册出 5 道小测题。用量记在商户名下，在“Token 用量”页看。',
    'Merchants use it in the manual editor: steps from pasted text or a PDF, five quiz questions from a manual. Usage is counted to the merchant on the Token usage page.'],
  'ad.trn.ai_on': ['打开 AI 帮写', 'Turn on AI writing help'],
  'ad.trn.ai_model': ['模型', 'Model'],
  'ad.trn.ai_day': ['每个商户每天最多用几次', 'Uses a merchant a day'],
  'ad.trn.ai_state': ['{model} · 每商户每天 {n} 次', '{model} · {n} a merchant a day'],
  'ad.trn.ai_no_line': ['还没有可用的模型线路，打开了商家也用不了。', 'No model line is set up yet: merchants cannot use it even when it is on.'],
  'ad.trn.ai_no_pdf': ['现在的线路读不了 PDF，商家只能粘贴文字。', 'The lines in use do not read PDFs: merchants can only paste text.'],
  'ad.trn.ai_usage': ['看用量', 'Usage'],
  'ad.trn.edit_settings': ['修改', 'Change'],
  'ad.trn.cancel': ['取消', 'Cancel'],

  'ad.trn.merchant': ['培训手册', 'Training manuals'],
  'ad.trn.m_manuals': ['手册', 'Manuals'],
  'ad.trn.m_manuals_s': ['已发布 {a} · 草稿 {b}', '{a} published · {b} drafts'],
  'ad.trn.m_must': ['必学完成率', 'Musts learned'],
  'ad.trn.m_must_s': ['{a} / {b} 人次学会', '{a} of {b} learned'],
  'ad.trn.m_space': ['空间用量', 'Space used'],
})
