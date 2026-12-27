// Asking that what an account of the platform wrote be taken down
// (docs/OPS_API_DESIGN.md YY92): one's information or one's work, from
// anyone, signed in or not. The texts come with the page only.
import { extend } from './i18n'

export type TakedownKind = 'post' | 'comment' | 'account'

// what was typed or pasted, as the platform reads it: a post's address
// (…/p/123) or number, a comment's number, an account's page (…/u/name) or name
export function takedownTarget(kind: TakedownKind, raw: string): { id?: number; handle?: string } | null {
  const v = raw.trim()
  if (!v) return null
  if (kind === 'account') {
    const m = v.match(/\/u\/([^/?#\s]+)/)
    const h = decodeURIComponent(m ? m[1] : v.replace(/^@/, ''))
    return /^[^\s/?#]{1,60}$/.test(h) ? { handle: h } : null
  }
  const m = kind === 'post' ? v.match(/\/p\/(\d+)/) ?? v.match(/^#?(\d+)$/) : v.match(/(\d+)\D*$/)
  const id = m ? Number(m[1]) : 0
  return id > 0 && Number.isSafeInteger(id) ? { id } : null
}

extend({
  'ops.td.title': ['请求删除运营号的内容', 'Ask to take down a platform account’s post'],
  'ops.td.intro': ['运营号发的内容里有你的个人信息，或者没经你同意用了你的作品（文字、照片、视频），填这张表。不用登录；平台 2 个工作日内处理，结果发到你的邮箱。', 'If something a platform account posted has your personal information in it, or uses your work (words, photos, video) without your leave, fill this in. No sign-in needed; the platform deals with it within 2 working days and emails you the result.'],
  'ops.td.kind': ['是哪一条', 'Which one'],
  'ops.td.k.post': ['一条动态', 'A post'],
  'ops.td.k.comment': ['一条评论', 'A comment'],
  'ops.td.k.account': ['整个运营号', 'The whole account'],
  'ops.td.link': ['链接或编号', 'Its link or number'],
  'ops.td.link_post': ['动态的网址（…/p/123）或编号', 'The post’s address (…/p/123) or number'],
  'ops.td.link_comment': ['评论的编号', 'The comment’s number'],
  'ops.td.link_account': ['运营号主页的网址（…/u/名字）', 'The account’s page (…/u/name)'],
  'ops.td.reason': ['为什么要删除', 'Why'],
  'ops.td.r.mine': ['这是我的个人信息', 'It is my personal information'],
  'ops.td.r.work': ['这是我的作品', 'It is my work'],
  'ops.td.body': ['说明', 'Tell us more'],
  'ops.td.body_ph': ['哪一部分是你的、你是谁；作品请写原作在哪里发表', 'Which part is yours and who you are; for a work, where the original was published'],
  'ops.td.email': ['你的邮箱', 'Your email'],
  'ops.td.email_hint': ['只用来告诉你处理结果', 'Only to tell you the result'],
  'ops.td.send': ['提交', 'Send'],
  'ops.td.sent': ['收到了。平台会在 2 个工作日内处理，结果发到 {email}。', 'Received. The platform will deal with it within 2 working days and email the result to {email}.'],
  'ops.td.bad_link': ['认不出这个链接或编号。', 'This link or number is not one we can read.'],
  'ops.td.not_found': ['没找到运营号的这条内容。这里只收运营号发的东西；别人的内容请在那条内容上点“举报”。', 'No such post of a platform account. Only what platform accounts posted is taken here; for anyone else’s, tap Report on it.'],
  'ops.td.too_many': ['提交太多次了，过一小时再试。', 'Too many requests; try again in an hour.'],
})
