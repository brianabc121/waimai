// Texts of the platform's checklist templates page (docs/CHECKLIST_DESIGN.md
// §16), [zh, en]: the platform back office speaks Chinese and English only.
import { extend } from '../../i18n'

extend({
  'ad.ckt.hint': ['店铺在“每日清单 → 模板”里看到的清单。用中文写，保存后自动翻译成各国语言；还没翻译好的语言先显示英文。店铺复制以后就是店铺自己的，改这里不影响已经复制的。', 'The checklists stores see under "Daily checklists → Templates". Write in Chinese; they are translated when saved (English is shown until a language is done). Once a store copies one it is the store\'s own: changing it here does not change those copies.'],
  'ad.ckt.new': ['新模板', 'New template'],
  'ad.ckt.builtin': ['内置', 'Built-in'],
  'ad.ckt.changed': ['改过', 'Changed'],
  'ad.ckt.own': ['平台新增', 'Added here'],
  'ad.ckt.off': ['已停用', 'Off'],
  'ad.ckt.items_n': ['{n} 项', '{n} items'],
  'ad.ckt.langs_n': ['已译 {n} 种语言', 'In {n} languages'],
  'ad.ckt.edit': ['编辑', 'Edit'],
  'ad.ckt.turn_off': ['停用', 'Turn off'],
  'ad.ckt.turn_on': ['启用', 'Turn on'],
  'ad.ckt.reset': ['恢复默认', 'Restore default'],
  'ad.ckt.reset_q': ['把“{name}”恢复成系统自带的样子？这里改过的内容会丢掉。', 'Restore "{name}" to the built-in one? What was changed here is lost.'],
  'ad.ckt.delete': ['删除', 'Delete'],
  'ad.ckt.delete_q': ['删除模板“{name}”？店铺已经复制的不受影响。', 'Delete the template "{name}"? Copies stores have made stay.'],
  'ad.ckt.kind': ['店铺类型', 'Kind of store'],
  'ad.ckt.status_on': ['店铺能看到', 'Shown to stores'],
  'ad.ckt.sort': ['排序', 'Order'],
  'ad.ckt.who_hint': ['模板只能发给岗位或角色，不能发给某个人。', 'A template goes to posts or roles, not to a person.'],
  'ad.ckt.saved': ['已保存“{name}”', 'Saved "{name}"'],
  'ad.ckt.none': ['这个类型还没有模板', 'No templates for this kind yet'],
  'ad.ckt.updated': ['{who} {at} 改', 'Changed by {who} {at}'],
})
