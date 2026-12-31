// The names of the languages a job asks for (docs/SECONDHAND_JOBS_DESIGN.md)
// and a 黄页 entry is served in: apart from jobs.ts, so that the directory
// does not carry the jobs' words.
import { extend, t } from './i18n'

export const langName = (l: string) => t('jb.lang.' + l)

extend({
  'jb.lang.zh': ['普通话', 'Mandarin'], 'jb.lang.yue': ['粤语', 'Cantonese'], 'jb.lang.nan': ['闽南话', 'Hokkien'], 'jb.lang.hak': ['客家话', 'Hakka'],
  'jb.lang.en': ['英语', 'English'], 'jb.lang.tl': ['他加禄语', 'Tagalog'], 'jb.lang.th': ['泰语', 'Thai'], 'jb.lang.vi': ['越南语', 'Vietnamese'],
  'jb.lang.ms': ['马来语', 'Malay'], 'jb.lang.id': ['印尼语', 'Indonesian'], 'jb.lang.km': ['高棉语', 'Khmer'], 'jb.lang.my': ['缅甸语', 'Burmese'],
  'jb.lang.ja': ['日语', 'Japanese'], 'jb.lang.ko': ['韩语', 'Korean'],
})
