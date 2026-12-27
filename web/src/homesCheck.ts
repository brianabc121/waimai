// 产权核验 (docs/HOMES_DESIGN.md FY59, §23.10): a lister sends the papers of
// a home to the platform, one photo at a time, then all at once; what they
// read and send, and the page's texts ([zh, en]; the other languages in
// locales/). Kept apart from homes.ts so the channel's pages do not carry them.
import { ApiError, del, get, post, upload } from './api'
import { homesError, type HouseCheckStatus, type HousePapers } from './homes'
import { extend, t } from './i18n'
import { shrinkTo } from './photo'

export interface HouseCheck {
  code: string; title: string
  status: 'none' | HouseCheckStatus; kind?: string; note?: string; files: number[]; reason?: string
  sent_at?: string; decided_at?: string; papers?: HousePapers
  // what this lister may send, and how many photos
  kinds: string[]; max: number
}

export const CHECK_NOTE_MAX = 300
// what is kept of a photo: the papers are read off it, so as large as fits in 600 KB
export const CHECK_PHOTO_BYTES = 600 << 10

const base = (code: string, bid?: number) => bid
  ? `/merchant/branches/${bid}/homes/one/${encodeURIComponent(code)}/check`
  : `/customer/homes/${encodeURIComponent(code)}/check`

export const houseCheck = (code: string, bid?: number) => get<HouseCheck>(base(code, bid))
// a photo is sealed by the server, never sent to the bucket by the browser
export async function addCheckPhoto(code: string, file: File, bid?: number): Promise<HouseCheck> {
  const small = await shrinkTo(file, 2400, CHECK_PHOTO_BYTES)
  return upload<HouseCheck>(base(code, bid) + '/files', new File([small], 'papers.jpg', { type: 'image/jpeg' }))
}
export const dropCheckPhoto = (code: string, n: number, bid?: number) => del<HouseCheck>(`${base(code, bid)}/files/${n}`)
export const sendCheck = (code: string, kind: string, note: string, bid?: number) => post<HouseCheck>(base(code, bid), { kind, note })
export const takeBackCheck = (code: string, bid?: number) => del<HouseCheck>(base(code, bid))

export function checkError(e: unknown): string {
  if (e instanceof Error && e.message === 'photo') return t('fy.ck.e.photo')
  const code = e instanceof ApiError ? e.code : ''
  const key = ({
    HOUSE_CHECK_WAITING: 'fy.ck.e.waiting', HOUSE_CHECK_FULL: 'fy.ck.e.full', HOUSE_CHECK_EMPTY: 'fy.ck.e.empty',
    HOUSE_CHECK_NOT_FOUND: 'fy.ck.e.none', HOUSE_CHECK_DECIDED: 'fy.ck.e.decided', FILE_TOO_LARGE: 'fy.ck.e.large',
  } as Record<string, string>)[code]
  return key ? t(key) : homesError(e)
}

extend({
  'fy.ck.title': ['核验房源资料', 'Get this home verified'],
  'fy.ck.why': ['自愿的：交了资料、平台核对通过，房源上挂“产权已核验”，180 天有效。不交也照样能发房。', 'Optional: once the platform has checked your papers, the home shows "Title checked" for 180 days. You can list without it.'],
  'fy.ck.kind_h': ['交哪种资料', 'What you send'],
  'fy.ck.kind.title': ['产权证和房东证件', 'The title and the owner\'s ID'],
  'fy.ck.kind.title_d': ['产权证（CCT / TCT）拍清楚有人名和地址的那一页，再拍房东的身份证件。帮家人朋友发的，加一张房东的委托或同意书。', 'The page of the title (CCT / TCT) with the name and the address, and the owner\'s ID. Listing for family or a friend: add the owner\'s letter saying so.'],
  'fy.ck.kind.lease': ['租约和房东同意书', 'The lease and the owner\'s yes'],
  'fy.ck.kind.lease_d': ['转租的：你和房东签的租约（有双方名字和地址的那几页），加房东同意你转租的书面同意。', 'A sublet: the lease you signed with the owner (the pages with both names and the address), and the owner\'s written yes to the sublet.'],
  'fy.ck.kind.mandate': ['独家委托书', 'The exclusive mandate'],
  'fy.ck.kind.mandate_d': ['业主签给你们的独家委托书（有业主名字、房子地址和期限），再拍业主产权证有名字的那一页。', 'The exclusive mandate the owner signed with you (the owner\'s name, the address, the dates), and the page of the title with the owner\'s name.'],
  'fy.ck.photos_h': ['照片（最多 {n} 张）', 'Photos (up to {n})'],
  'fy.ck.add': ['＋ 加照片', '+ Add photos'], 'fy.ck.adding': ['正在加密上传…', 'Uploading, sealed…'],
  'fy.ck.photo_n': ['第 {n} 张', 'Photo {n}'], 'fy.ck.kept': ['已加密保存', 'Kept sealed'], 'fy.ck.drop': ['删掉', 'Remove'],
  'fy.ck.note': ['补充说明（选填）', 'A note (optional)'], 'fy.ck.note_ph': ['比如：产权证在我妈名下，附了她的委托', 'e.g. the title is in my mother\'s name; her letter is attached'],
  'fy.ck.send': ['交给平台核对', 'Send to the platform'], 'fy.ck.back': ['撤回，删掉这些照片', 'Take back and delete the photos'],
  'fy.ck.back_ok': ['撤回并删掉已经上传的照片？', 'Take back and delete the photos sent?'],
  'fy.ck.privacy': ['资料加密保存，只有平台核验员能看，每次查看都有记录；核对完 30 天自动删掉。房源页只显示标记和日期，永远不显示证件。', 'Your papers are sealed and seen only by the platform\'s checkers, each look written down; they are deleted 30 days after the check. The home\'s page shows only the mark and its date, never the papers.'],
  'fy.ck.st.none': ['还没交过', 'Nothing sent yet'],
  'fy.ck.st.draft': ['还没交：照片加好后点“交给平台核对”', 'Not sent yet: add the photos, then "Send to the platform"'],
  'fy.ck.st.pending': ['平台核对中，一般 1–2 个工作日', 'The platform is checking, usually within 1–2 working days'],
  'fy.ck.st.ok': ['核对通过', 'Checked'], 'fy.ck.st.refused': ['没有通过', 'Not enough'],
  'fy.ck.sent_on': ['{d} 交的', 'Sent {d}'], 'fy.ck.why_not': ['原因：{r}', 'Why: {r}'],
  'fy.ck.until': ['标记到 {d} 有效；房子的位置改了要重新交', 'The mark lasts till {d}; if where the home is changes, send them again'],
  'fy.ck.again': ['重新交', 'Send again'], 'fy.ck.renew': ['快到期了，重新交一次', 'Ends soon: send them again'],
  'fy.ck.e.photo': ['这张照片打不开，换一张 JPG 或 PNG', 'This photo cannot be read: pick a JPG or PNG'],
  'fy.ck.e.waiting': ['资料在等平台核对，先撤回才能改', 'The papers wait for the platform: take them back to change them'],
  'fy.ck.e.full': ['最多 8 张照片', 'At most 8 photos'], 'fy.ck.e.empty': ['先加一张资料的照片', 'Add a photo of the papers first'],
  'fy.ck.e.none': ['没有正在交的资料', 'No papers are being sent'], 'fy.ck.e.decided': ['平台已经核对过了', 'The platform has checked them already'],
  'fy.ck.e.large': ['照片太大了，换一张', 'The photo is too large: pick another'],
})
