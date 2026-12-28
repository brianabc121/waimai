// A store's homes in Excel (docs/HOMES_DESIGN.md FY53, §23.11): the empty
// sheet, a sheet read and then listed row by row, the store's homes out.
// Loaded with the import sheet only.
import { ApiError, upload } from './api'
import { extend, has, locale, t } from './i18n'
import type { HouseDeal } from './homes'
import { storeHomesError } from './storeHomes'

export interface HouseImportRow {
  row: number; title?: string; deal?: HouseDeal; kind?: string; biz_deal?: string; price?: number; building?: string; area?: string
  beds: number; size_sqm?: number; photos: number; agent?: string
  // read: new, same, error; listed: out, held, same, error
  result: 'new' | 'same' | 'error' | 'out' | 'held'; code?: string; error?: string; home?: string
  // the numbers and words of the form's own reasons
  details?: Record<string, unknown>
}
export interface HouseImport {
  rows: HouseImportRow[]; counts: Record<string, number>; done: boolean; currency: string
  live: number; live_max: number; today: number; today_max: number
  // rows this asking had no time for: asked again without those answered, it goes on
  left?: number
}

const b = (bid: number) => `/merchant/branches/${bid}/homes`
const lang = () => encodeURIComponent(locale.value)
export const houseTemplateURL = (bid: number) => `/api/v1${b(bid)}/import/template?lang=${lang()}`
export const houseExportURL = (bid: number) => `/api/v1${b(bid)}/export?lang=${lang()}`
// skip: the rows a listing before this one answered
export const importHomes = (bid: number, file: File, apply: boolean, skip: number[] = []) =>
  upload<HouseImport>(`${b(bid)}/import?apply=${apply ? 1 : 0}&lang=${lang()}${skip.length ? '&skip=' + skip.join(',') : ''}`, file)

// why a row cannot go in, in the page's words when the reason is known
export function importWhy(r: HouseImportRow): string {
  if (!r.code || r.code === 'other') return r.error ?? ''
  if (has('fy.im.e.' + r.code)) {
    const n = /(\d+)/.exec(r.error ?? '')?.[1]
    const link = r.code === 'photo_link' ? (r.error ?? '').split(': ').slice(1).join(': ') : ''
    return t('fy.im.e.' + r.code, { n: n ?? '' }) + (link ? ` ${link}` : '')
  }
  // the form's own reasons (a banned word, the limits…), as the form says them
  return storeHomesError(new ApiError(422, r.code, r.error ?? '', r.details))
}

extend({
  'fy.im.title': ['Excel 批量导入房源', 'Import homes from Excel'],
  'fy.im.intro': ['一行一套：先下载模板照着填（“说明”那页写了每一列怎么填），选好文件后先看每一行会怎样，再导入。照片写网址，导入时平台把照片存下来；和发布表单一样要审核、算每天的数量。一次最多 50 套。',
    'One home a row: fill in the template (its Help sheet says how), pick the file, see what each row becomes, then import. Photos are web addresses; we keep a copy of each. Checks and daily limits are as on the form. Up to 50 a time.'],
  'fy.im.template': ['下载模板', 'Download the template'],
  'fy.im.choose': ['选择 Excel 文件', 'Choose an Excel file'],
  'fy.im.reading': ['正在读表…', 'Reading the sheet…'],
  'fy.im.going': ['正在导入，照片多的要等一会儿…', 'Importing; photos take a while…'],
  'fy.im.going_n': ['正在导入，已处理 {n}/{all} 套…', 'Importing, {n} of {all} done…'],
  'fy.im.cut': ['导到一半断了：下面标着“已发布”的已经发出去了，再点一次导入剩下的。', 'It stopped part way: the rows marked Listed are out. Import again for the rest.'],
  'fy.im.room': ['在架 {live}/{max} 套 · 今天发了 {today}/{day} 套', '{live}/{max} up · {today}/{day} listed today'],
  'fy.im.go': ['导入 {n} 套', 'Import {n}'],
  'fy.im.done': ['导入完了', 'Done'],
  'fy.im.r.new': ['可以导入', 'Ready'], 'fy.im.r.same': ['已经发过', 'Listed already'], 'fy.im.r.error': ['不能导入', 'Cannot import'],
  'fy.im.r.out': ['已发布', 'Listed'], 'fy.im.r.held': ['等平台看', 'In review'],
  'fy.im.photos': ['{n} 张照片', '{n} photos'],
  'fy.im.open': ['看这套', 'Open'],
  'fy.im.e.deal': ['“租售”写出租、出售或转让', 'Deal: rent, sale or transfer'],
  'fy.im.e.kind': ['“种类”写整租、合租、床位、现房、期房、商铺、写字楼或仓库厂房', 'Kind: whole, room, bed, ready, presale, shop, office or warehouse'],
  'fy.im.e.transfer': ['只有商铺、写字楼、仓库厂房能写转让', 'Only a shop, an office or a warehouse is transferred'],
  'fy.im.e.title': ['标题要 6 到 40 个字', 'A title of 6 to 40 characters'],
  'fy.im.e.price': ['价钱要写数字：出租写月租，出售写总价', 'The price is a number: the rent a month, or the whole price'],
  'fy.im.e.place': ['“位置”写谷歌地图上复制的经纬度（14.5547, 121.0244）或地图链接', 'Location: the point copied from Google Maps (14.5547, 121.0244), or its link'],
  'fy.im.e.where': ['楼盘、街道至少写一个', 'The building, or the street'],
  'fy.im.e.size': ['面积写平方米数', 'Size in square metres'],
  'fy.im.e.number': ['几房、几卫、楼层、月数要写整数（楼层也能写低层、中层、高层）', 'Bedrooms, bathrooms, floor (or low, mid, high) and months are whole numbers'],
  'fy.im.e.furnish': ['出租要写家具：全配、半配或空房', 'To rent, say the furnishing: full, half or none'],
  'fy.im.e.agent_fee': ['中介费要写：不收、几个月（1个月）或金额', 'Agent fee: none, months (1 month) or a sum'],
  'fy.im.e.transfer_fee': ['转让费要写数字', 'The transfer fee is a number'],
  'fy.im.e.title_type': ['出售要写产权：CCT、TCT、合同或其他', 'To sell, say the ownership: CCT, TCT, contract or other'],
  'fy.im.e.foreign': ['出售要写外国人能不能买：能、不能或不确定', 'To sell, say whether foreigners may buy: yes, no or unsure'],
  'fy.im.e.handover': ['期房要写交房年月，比如 2027-06', 'A presale needs its handover month, like 2027-06'],
  'fy.im.e.move_in': ['入住日期写成 2027-01-15', 'Move-in day like 2027-01-15'],
  'fy.im.e.photo': ['照片链接要是网址', 'A photo link is a web address'],
  'fy.im.e.photos': ['照片不够，至少要 {n} 张', 'Too few photos: {n} at least'],
  'fy.im.e.agent': ['没有叫这个名字的员工', 'No member of staff has this name'],
  'fy.im.e.brand': ['本店没有这个品牌', 'The store has no such brand'],
  'fy.im.e.role': ['身份写中介、开发商、物业或自己的', 'Role: agent, developer, property or own'],
  'fy.im.e.phone': ['电话要带国家区号，比如 +63917…', 'The number with its country code, +63917…'],
  'fy.im.e.agent_no': ['先在“房源”右边填门店的执照号', 'Put the store’s license number first (on Homes)'],
  'fy.im.e.staff_no': ['先填负责的经纪人自己的执照号', 'Put the agent’s own license number first'],
  'fy.im.e.license_no': ['期房要填预售许可号', 'A presale needs its license to sell'],
  'fy.im.e.same': ['本店已经发过这一套', 'The store has this home up already'],
  'fy.im.e.same_row': ['和第 {n} 行是同一套', 'The same home as row {n}'],
  'fy.im.e.photo_link': ['有照片链接打不开', 'A photo link gave no picture'],
})
