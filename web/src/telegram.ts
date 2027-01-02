// A customer's, or a store's, own Telegram bot (docs/TELEGRAM_DESIGN.md):
// people on Telegram write to the bot, and the conversation is read and
// answered here. The customer's pages and the store's use the same paths
// under their own base, so this file and views/telegram serve both. Texts
// are [zh, en]; the other languages are in locales/. The prefix is tele.
import { ApiError, del, get, patch, post, put, upload } from './api'
import { describeChat, trTarget } from './chat'
import { extend, t } from './i18n'
import { communityError } from './posts'
import { shrink } from './photo'
import './riderChat' // its words: recording

export type TeleState = 'on' | 'paused' | 'bad_token' | 'stopped' | 'off'
export interface TeleBot {
  id: number; username: string; name: string; made_by: 'token' | 'managed'; state: TeleState; trouble?: boolean
  greeting_on: boolean; greeting: string; strangers: 'requests' | 'chats'; since: string; heard_at?: string
  chats: number; link: string; invite_link: string
}
// one_tap: the platform's manager bot is there to make one; before: the bot
// that was disconnected, whose conversations are still here
export interface TeleHome { on: boolean; one_tap: boolean; stopped?: boolean; bot: TeleBot | null; before?: string; greeting: string }
export interface TeleCheck { username: string; name: string; elsewhere: boolean }
export interface TeleSetup { code: string; url?: string; state: 'new' | 'opened' | 'done' | 'failed' | 'over'; why?: string; expires_at: string }
export interface TeleLink { id: number; url: string; remark: string; created_at: string; expires_at: string | null; used_at?: string; chat_id?: number; name?: string; by?: string }

export type TeleKind = 'text' | 'image' | 'voice' | 'video' | 'location' | 'card' | 'other' | 'note'
export interface TeleQuote { id: number; sender: string; kind: string; text?: string; recalled?: boolean }
export interface TeleMsg {
  id: number; sender: 'me' | 'them' | 'system'; kind: TeleKind; body: string; lang?: string; tr?: string; at: string
  by?: string // the store's: who of the staff wrote it
  auto?: string // what the bot said by itself: greeting, away, privacy, erased
  reply?: TeleQuote
  state?: 'sending' | 'sent' | 'failed' | 'unsure'; why?: string
  edited?: boolean; recalled?: boolean; client_id?: string
  // file: wait, it is being fetched or made; gone, it is not there (file_why: large, gone, unreadable)
  file?: 'wait' | 'gone'; file_why?: string; src?: string; small?: string; sec?: number; w?: number; h?: number; round?: boolean; sticker?: boolean
  type?: string // of "other": file, audio, contact, poll, unknown; of a card: store
  place?: { lat: number; lng: number; name?: string; address?: string }
}
export interface TeleChat {
  id: number; name: string; tg_name: string; username?: string; remark?: string; came_by: 'link' | 'invite' | 'self'; lang?: string
  stranger?: boolean; contact?: boolean; blocked?: boolean; gone?: boolean; unread: number; marked?: boolean; since: string
  kind: TeleKind | ''; text: string; mine?: boolean; state?: string; last_at: string | null
  linked?: number; linked_name?: string // the store's: the customer who said the Telegram account is theirs
}
export interface TeleView extends TeleChat {
  link_remark?: string; bot: string; bot_state: TeleState; off?: boolean
  messages: TeleMsg[]; more: boolean; voice: boolean; video: boolean; translate: boolean
}
export interface TeleSend { kind: TeleKind; body?: string; token?: string; client_id: string; lang?: string; reply?: number; lat?: number; lng?: number; name?: string; address?: string }

// whose bot: the customer's own, or a store's
export const teleBase = (bid?: number) => bid ? `/merchant/branches/${bid}/telegram` : '/customer/telegram'
export const teleHome = (base: string) => get<TeleHome>(base)
export const saveTele = (base: string, p: { greeting_on?: boolean; greeting?: string; strangers?: string; paused?: boolean }) => put(base, p)
export const dropTele = (base: string) => del(base)
export const checkTele = (base: string, token: string) => post<TeleCheck>(base + '/check', { token })
export const connectTele = (base: string, token: string, force = false) => post(base + '/connect', { token, force })
export const startTeleSetup = (base: string) => post<TeleSetup>(base + '/setup')
export const teleSetup = (base: string, code: string) => get<TeleSetup>(`${base}/setup/${code}`)
export const teleLinks = (base: string) => get<{ links: TeleLink[] }>(base + '/links')
export const addTeleLink = (base: string, remark: string) => post<{ link: TeleLink }>(base + '/links', { remark })
export const resetTeleLink = (base: string) => post(base + '/links/reset')
export const dropTeleLink = (base: string, id: number) => del(`${base}/links/${id}`)
export const teleChats = (base: string, box: '' | 'strangers' | 'blocked' | 'contacts' = '') => get<{ chats: TeleChat[]; state?: '' | 'none' | 'has' | 'bad_token' | 'stopped' }>(base + '/chats' + (box ? `?box=${box}` : ''))
export const teleChat = (base: string, id: number, before = 0) => get<TeleView>(`${base}/chats/${id}?lang=${trTarget()}` + (before ? `&before=${before}` : ''))
export const saveTeleChat = (base: string, id: number, p: { remark?: string; contact?: boolean; take?: boolean; blocked?: boolean; linked?: false }) => patch(`${base}/chats/${id}`, p)
export const readTele = (base: string, id: number, to = 0) => post(`${base}/chats/${id}/read`, to ? { to } : {})
export const markTele = (base: string, id: number) => post(`${base}/chats/${id}/mark`)
export const sendTele = (base: string, id: number, m: TeleSend) => post<{ message: TeleMsg }>(`${base}/chats/${id}/messages`, m).then(r => r.message)
export const retryTele = (base: string, id: number, msg: number) => post(`${base}/chats/${id}/messages/${msg}/retry`)
export const recallTele = (base: string, id: number, msg: number) => post(`${base}/chats/${id}/messages/${msg}/recall`)
export const translateTele = (base: string, id: number, msg: number) => post<{ tr?: string; pending?: boolean }>(`${base}/chats/${id}/messages/${msg}/translate?lang=${trTarget()}`)

// what Telegram takes from a bot, and how long a message can be taken back
export const TELE_VIDEO_MAX = 50 * 1024 * 1024
export const TELE_RECALL_MS = 48 * 3600 * 1000 - 60_000
export const TELE_REMARK_MAX = 20

const send = (base: string, id: number, kind: 'images' | 'voices' | 'videos', body: Blob) =>
  upload<{ token: string }>(`${base}/chats/${id}/${kind}`, body).then(r => r.token)
export async function addTelePhoto(base: string, id: number, file: File) {
  let small: Blob
  try { small = await shrink(file) } catch { throw new ApiError(0, 'BAD_IMAGE', describeChat('BAD_IMAGE')) }
  return send(base, id, 'images', small)
}
export const addTeleVoice = (base: string, id: number, sound: Blob) => send(base, id, 'voices', sound)
export async function addTeleVideo(base: string, id: number, file: File) {
  if (file.size > TELE_VIDEO_MAX) throw new ApiError(0, 'FILE_TOO_LARGE', t('tele.w.large'))
  return send(base, id, 'videos', file)
}

// where a customer's pages are
export const TELE_HOME = '/me/telegram', TELE_LINKS = '/me/telegram/links'
export { teleLast, teleLine, telePath } from './im/teleTalk'

// who it is: one's own name for them first
export const teleSub = (c: { username?: string }) => c.username ? `Telegram · @${c.username}` : 'Telegram'
export const teleCame = (c: Pick<TeleChat, 'came_by'> & { link_remark?: string }) =>
  c.came_by === 'link' && c.link_remark ? t('tele.came_own', { name: c.link_remark }) : t('tele.came_' + c.came_by)
// a language's name in the reader's own
export function langName(code: string | undefined, tag: string): string {
  if (!code) return ''
  try { return new Intl.DisplayNames([tag], { type: 'language' }).of(code) ?? code } catch { return code }
}

// why a message did not arrive
export function teleWhy(m: Pick<TeleMsg, 'state' | 'why'>, name: string): string {
  if (m.state === 'unsure') return t('tele.w.timeout')
  switch (m.why) {
    case 'gone': case 'large': case 'token': case 'off': case 'net': case 'file': return t('tele.w.' + m.why, { name })
    default: return t('tele.w.refused')
  }
}

export function teleError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  switch (e.code) {
    case 'TG_OFF': case 'TG_NO_BOT': case 'TG_BAD_TOKEN': case 'TG_BOT_TAKEN': case 'TG_HAVE_BOT': case 'TG_BOT_ELSEWHERE': case 'TG_STOPPED':
    case 'TG_NO_MANAGER': case 'TG_UNREACHABLE': case 'TG_SETUP_GONE': case 'TG_LINKS_FULL': case 'TG_BOT_OFF': case 'TG_BLOCKED':
      return t('tele.e.' + e.code)
    case 'TG_GONE': return t('tele.stop_gone_short')
    case 'RECALL_LATE': return t('tele.e.late')
    case 'FILE_TOO_LARGE': return t('tele.w.large')
    case 'ALREADY_REPORTED': return t('tele.e.reported')
    case 'REC_SHORT': case 'REC_DENIED': case 'BAD_FILE': return t('rc.err_' + e.code)
    case 'NOT_FOUND': return t('not_found')
    case 'NETWORK': return t('tele.e.net')
    case 'BAD_IMAGE': case 'CHAT_TOO_FAST': case 'TOO_SOON': return describeChat(e.code === 'TOO_SOON' ? 'CHAT_TOO_FAST' : e.code)
    case 'MUTED': case 'COMMUNITY_OFF': case 'WORDS_BLOCKED': return communityError(e)
  }
  return e.message
}

// the code as a picture, in the colours of ours
export async function teleQR(link: string, side = 440): Promise<string> {
  const QRCode = (await import('qrcode')).default
  return QRCode.toDataURL(link, { width: side, margin: 1, color: { dark: '#3b1f14', light: '#ffffff' } })
}

extend({
  'tele.title': ['Telegram 机器人', 'Telegram bot'],
  'tele.pics': ['图片', 'Pictures'],
  'tele.sub_store': ['顾客在 Telegram 里发来的消息进“客户消息”，店员一起回', 'What customers write on Telegram comes into the customer messages, for the staff to answer together'],
  'tele.to_msgs': ['去客户消息', 'Customer messages'],
  'tele.tag': ['Telegram', 'Telegram'],
  // not connected yet
  'tele.h': ['在这里和 Telegram 用户聊天', 'Chat with people on Telegram from here'],
  'tele.p': ['给自己设一个机器人。别人在 Telegram 里发给它的消息，会进到你的“消息”。你在这里回，对方在 Telegram 里收到。',
    'Set up a bot of your own. What people on Telegram send it comes to your Messages. You answer here, and they get it on Telegram.'],
  'tele.p_store': ['给店铺设一个机器人。顾客在 Telegram 里发给它的消息，会进到“客户消息”。店员在这里回，顾客在 Telegram 里收到。',
    'Set up a bot for the store. What customers on Telegram send it comes to Customer messages. Staff answer here, and the customer gets it on Telegram.'],
  'tele.f1': ['对方不用装河马点餐，也看不到你的手机号和 Telegram 账号', 'They need not install anything, and never see your phone number or Telegram account'],
  'tele.f1_store': ['顾客不用装河马点餐，只看到店名，看不到是哪位店员', 'Customers need not install anything. They see the store’s name, not who of the staff wrote'],
  'tele.f2': ['文字、图片、语音、视频、位置都能收发', 'Words, pictures, voice messages, videos and places go both ways'],
  'tele.f3': ['Telegram 规定：对方先打开你的机器人，或者你在 Telegram 里邀请过 TA，才能发给 TA', 'Telegram’s rule: you can write to someone only after they open your bot, or after you invite them on Telegram'],
  'tele.one': ['一键创建机器人', 'Make a bot'],
  'tele.one_hint': ['会打开 Telegram，点两下就好', 'Opens Telegram: two taps and it is done'],
  'tele.have': ['我已经有机器人', 'I already have a bot'],
  'tele.before': ['之前接过 @{name}，聊天记录还在。再接上同一个机器人，就能接着聊。', 'You had @{name} connected, and its chats are still here. Connect the same bot again to go on with them.'],
  'tele.no_one': ['还不能一键创建，先用下面的办法接。', 'Making a bot with one tap is not ready yet. Use the way below.'],
  // making one
  'tele.make_h': ['接一个 Telegram 机器人', 'Connect a Telegram bot'],
  'tele.scan': ['用手机扫，10 分钟有效', 'Scan with your phone within 10 minutes'],
  'tele.s1': ['用手机扫这个码', 'Scan this code with your phone'],
  'tele.s1_h': ['手机上要装了 Telegram。这台设备上装了的话，直接点“打开 Telegram”', 'Telegram must be on the phone. If it is on this device, just tap “Open Telegram”'],
  'tele.s2': ['在 Telegram 里点“开始”，再点“创建”', 'In Telegram tap “Start”, then “Create”'],
  'tele.s2_h': ['名字已经填好，可以改。机器人归你自己所有', 'The name is filled in and can be changed. The bot is yours'],
  'tele.s3': ['回到这里，自动接好', 'Come back here: it connects by itself'],
  'tele.s3_h': ['不用复制粘贴任何东西', 'Nothing to copy or paste'],
  'tele.open': ['打开 Telegram', 'Open Telegram'],
  'tele.waiting': ['等你在 Telegram 里点“创建”…', 'Waiting for you to tap “Create” in Telegram…'],
  'tele.waiting0': ['等你打开 Telegram…', 'Waiting for you to open Telegram…'],
  'tele.over': ['10 分钟过了，这个码不能用了', 'The 10 minutes are over and this code has ended'],
  'tele.again': ['重新来一次', 'Start again'],
  'tele.done': ['接好了', 'Connected'],
  // pasting a key
  'tele.key_h': ['粘贴机器人的钥匙', 'Paste the bot’s key'],
  'tele.key_p': ['在 Telegram 里打开 BotFather，发 /mybots，选你的机器人，点“API Token”，把那一串复制过来。', 'In Telegram open BotFather, send /mybots, pick your bot, tap “API Token”, and copy the text here.'],
  'tele.key_ph': ['123456789:AAE…', '123456789:AAE…'],
  'tele.key_safe': ['钥匙等于机器人的全部权限。存好以后谁也看不到，包括你自己和平台。不要发给任何人。', 'The key is full control of the bot. Once saved nobody can see it, not you and not the platform. Never send it to anyone.'],
  'tele.key_check': ['下一步', 'Next'],
  'tele.key_is': ['这是 {name}（@{user}），接上它？', 'This is {name} (@{user}). Connect it?'],
  'tele.key_else': ['这个机器人正在别的系统里用。接过来以后，那边就收不到消息了。', 'This bot is in use by another system. Once connected here, that system gets no more messages.'],
  'tele.key_go': ['接上', 'Connect'],
  // connected
  'tele.st.on': ['正常', 'Working'], 'tele.st.paused': ['已暂停', 'Paused'], 'tele.st.bad_token': ['要重新接', 'Needs connecting again'],
  'tele.st.stopped': ['平台停用了', 'Stopped by the platform'], 'tele.st.trouble': ['连不上 Telegram', 'Cannot reach Telegram'],
  'tele.copy': ['复制', 'Copy'], 'tele.qr': ['二维码', 'QR code'],
  'tele.invite': ['邀请 TG 用户来聊', 'Invite people on Telegram'],
  'tele.chats_n': ['有 {n} 个人来聊过', '{n} people have written'],
  'tele.where': ['自己搜到机器人的人', 'People who find the bot themselves'],
  'tele.where_h': ['从你的链接来的总是进“聊天”', 'People who come by your link always go to Chats'],
  'tele.where_requests': ['先进“陌生消息”', 'Message requests'],
  'tele.where_chats': ['直接进“聊天”', 'Chats'],
  'tele.greet': ['第一次来时自动说一句', 'Say hello the first time'],
  'tele.greet_h': ['后面会自动带上隐私说明，这是 Telegram 要求的，去不掉', 'A privacy note is added after it. Telegram asks for it, so it cannot be taken off'],
  'tele.greet_edit': ['改这句话', 'Change the words'],
  'tele.pause': ['暂停接收', 'Pause'],
  'tele.pause_h': ['对方会收到一句“暂时不收消息”，新消息不进来', 'People are told that you take no messages now, and new ones do not come in'],
  'tele.face': ['改机器人的名字和头像', 'Change the bot’s name and picture'],
  'tele.face_h': ['去 Telegram 的 BotFather 里改', 'In BotFather on Telegram'],
  'tele.newkey': ['换了钥匙？重新粘贴', 'Changed the key? Paste it again'],
  'tele.drop': ['断开机器人', 'Disconnect the bot'],
  'tele.drop_h': ['聊天记录还在', 'The chats stay'],
  'tele.drop_q': ['断开 @{name}？以后收不到它的消息，也不能再发。聊天记录留着。机器人本身还是你的，要删去 Telegram 里删。', 'Disconnect @{name}? You will get no more of its messages and cannot send any. The chats stay. The bot is still yours: delete it on Telegram if you want.'],
  'tele.stopped_p': ['平台停用了你的 Telegram 互通。有疑问请联系平台客服。', 'The platform has stopped your Telegram connection. Ask platform support if you have questions.'],
  'tele.off_p': ['Telegram 互通现在没有开放。', 'Telegram chats are not open now.'],
  'tele.no_rights': ['只有店主和有权限的店长能接或断开机器人。', 'Only the owner and managers with the right can connect or disconnect the bot.'],
  // links
  'tele.l1': ['发给某一个人', 'For one person'], 'tele.best': ['推荐', 'Best'],
  'tele.l1_p': ['先写好备注，TA 一来你就知道是谁。这条链接只有第一个点开的人能用，7 天有效。', 'Write a note first, so you know who it is when they come. Only the first person to open the link can use it, within 7 days.'],
  'tele.remark': ['备注', 'Note'], 'tele.remark_ph': ['比如：Ben 房东', 'For example: Ben, landlord'], 'tele.remark_ph_store': ['比如：订团餐的陈经理', 'For example: Mr. Chen, office lunches'],
  'tele.l1_go': ['生成链接', 'Make a link'],
  'tele.share': ['分享', 'Share'],
  'tele.words': ['点这个链接，在 Telegram 里和我聊：', 'Open this link to chat with me on Telegram:'],
  'tele.words_store': ['点这个链接，在 Telegram 里联系我们：', 'Open this link to contact us on Telegram:'],
  'tele.waiting_l': ['还没人用', 'Not used yet'], 'tele.until': ['{d} 前有效', 'Until {d}'], 'tele.used_by': ['{name} 用了', 'Used by {name}'], 'tele.ended': ['过期了', 'Ended'],
  'tele.l_drop': ['作废', 'Cancel it'],
  'tele.l2': ['公开的链接和二维码', 'Public link and QR code'],
  'tele.l2_p': ['印在名片上、发到自己的社交账号，谁都能点。', 'Print it on a card or put it on your profiles: anyone can open it.'],
  'tele.l2_reset': ['换一条新的，旧的作废', 'Make a new one and end the old one'],
  'tele.l2_reset_q': ['换一条新的公开链接？旧的链接和已经印出去的二维码都不能用了。', 'Make a new public link? The old link and every printed QR code stop working.'],
  'tele.l3': ['在 Telegram 里邀请', 'Invite on Telegram'],
  'tele.l3_p': ['打开 Telegram 勾选要邀请的人，一次最多 10 个。邀请以后，你可以先开口。', 'Pick people in Telegram, up to 10 at a time. Once invited, you can write first.'],
  'tele.l3_go': ['去 Telegram 选人', 'Pick people on Telegram'],
  'tele.no_post': ['这些链接不能贴在动态、闲置和招聘里，那里不能写外部联系方式。', 'Do not put these links in posts, second-hand listings or job ads: contacts outside are not allowed there.'],
  'tele.copied': ['已复制', 'Copied'],
  'tele.reset_done': ['换好了，旧的不能用了', 'Done. The old one no longer works'],
  // the conversation
  'tele.sees': ['TA 看到的是机器人“{bot}”，不是你的 Telegram 账号。', 'They see the bot “{bot}”, not your Telegram account.'],
  'tele.sees_store': ['顾客看到的是机器人“{bot}”，不会看到是哪位店员。', 'The customer sees the bot “{bot}”, not who of the staff writes.'],
  'tele.sent': ['已送到 Telegram', 'Delivered to Telegram'],
  'tele.retry': ['重发', 'Send again'],
  'tele.edited': ['已编辑', 'Edited'],
  'tele.w.gone': ['没送到：{name} 停用了你的机器人', 'Not delivered: {name} stopped your bot'],
  'tele.w.large': ['没有发：超过 Telegram 机器人的 50 MB 上限，压小再发', 'Not sent: over the 50 MB that Telegram allows a bot. Make it smaller and try again'],
  'tele.w.token': ['没送到：机器人的钥匙失效了', 'Not delivered: the bot’s key no longer works'],
  'tele.w.off': ['没送到：机器人断开了', 'Not delivered: the bot is disconnected'],
  'tele.w.net': ['没送到：连不上 Telegram', 'Not delivered: Telegram could not be reached'],
  'tele.w.file': ['没送到：文件打不开', 'Not delivered: the file could not be read'],
  'tele.w.refused': ['没送到：Telegram 没有接收', 'Not delivered: Telegram refused it'],
  'tele.w.timeout': ['可能没送到：Telegram 没有回应。重发的话，对方可能收到两条', 'It may not have arrived: Telegram did not answer. If you send it again they may get it twice'],
  'tele.file_wait': ['正在取…', 'Fetching…'], 'tele.file_make': ['正在处理…', 'Getting it ready…'],
  'tele.file_large': ['{kind} 超过 20 MB，Telegram 不让机器人取，请对方发小一点的', '{kind} over 20 MB: Telegram does not let bots fetch it. Ask for a smaller one'],
  'tele.file_gone': ['{kind} 已经不在了', '{kind} is no longer there'],
  'tele.file_unreadable': ['{kind} 打不开，请对方重新发', '{kind} could not be opened. Ask them to send it again'],
  'tele.o.file': ['[文件] {name}，这里打不开，请对方发图片', '[File] {name} cannot be opened here. Ask for a picture'],
  'tele.o.audio': ['[音频] {name}，这里打不开，请对方发语音', '[Audio] {name} cannot be opened here. Ask for a voice message'],
  'tele.o.contact': ['[名片] {name}', '[Contact] {name}'],
  'tele.o.poll': ['[投票] {name}，这里看不了', '[Poll] {name} cannot be shown here'],
  'tele.o.unknown': ['[这种消息这里看不了，请对方发文字或图片]', '[This kind of message cannot be shown here. Ask for words or a picture]'],
  'tele.a.greeting': ['自动问候', 'Hello'], 'tele.a.away': ['暂停时的自动回复', 'Reply while paused'], 'tele.a.privacy': ['隐私说明', 'Privacy note'], 'tele.a.erased': ['删除后的回复', 'Reply after deleting'],
  'tele.stop_gone': ['{name} 停用了你的机器人，现在发不过去。TA 在 Telegram 里重新打开，就能接着聊。', '{name} stopped your bot, so nothing can be sent. Once they open it again on Telegram you can go on.'],
  'tele.stop_gone_short': ['对方停用了你的机器人', 'They stopped your bot'],
  'tele.stop_blocked': ['你拉黑了 TA，解除后才能发', 'You blocked them. Take the block off to write'],
  'tele.stop_off': ['机器人已经断开，只能看聊天记录', 'The bot is disconnected: you can only read the chat'],
  'tele.stop_bad_token': ['机器人的钥匙失效了，重新接上才能发', 'The bot’s key no longer works. Connect it again to write'],
  'tele.stop_stopped': ['平台停用了 Telegram 互通，只能看聊天记录', 'The platform stopped the Telegram connection: you can only read the chat'],
  'tele.fix': ['去重新接', 'Connect it again'],
  'tele.paused_tip': ['你暂停了接收，对方现在发来的消息不会进来。', 'You paused the bot: what they send now does not come in.'],
  'tele.s_tip': ['{name} 自己搜到你的机器人。你接受或回复之前，TA 不知道你看过。', '{name} found your bot. Until you accept or answer, they do not know that you looked.'],
  'tele.s_take': ['接受', 'Accept'], 'tele.s_ignore': ['不理会', 'Ignore'], 'tele.s_block': ['拉黑', 'Block'],
  'tele.unblock': ['解除拉黑', 'Unblock'],
  'tele.block_q': ['拉黑 {name}？TA 再发的消息不会进来，TA 不会收到通知。', 'Block {name}? What they send will not come in, and they are not told.'],
  'tele.input': ['说点什么', 'Write something'], 'tele.input_store': ['回复顾客，回车发送', 'Answer the customer. Enter sends'],
  'tele.store_link': ['发店铺链接', 'Send the store’s link'],
  'tele.store_link_h': ['顾客点开登录一次，就能看到 TA 的订单和会员', 'Once the customer opens it and signs in, you see their orders and membership'],
  'tele.card': ['店铺链接：请顾客登录一次，对上订单和会员', 'Store link: asks the customer to sign in once'],
  'tele.more': ['更多', 'More'],
  'tele.loc_privacy': ['位置会经过 Telegram 发给对方，180 天后从我们这里删除。', 'The place goes to them through Telegram, and is deleted here after 180 days.'],
  // about them
  'tele.a_user': ['用户名', 'Username'], 'tele.a_lang': ['界面语言', 'Language'], 'tele.a_came': ['从哪来', 'Came by'], 'tele.a_since': ['第一次来', 'First came'], 'tele.a_cust': ['顾客', 'Customer'],
  'tele.a_who': ['是不是本店的顾客', 'Is this a customer of the store?'],
  'tele.a_who_p': ['还不知道。Telegram 不给手机号。请 TA 点店铺链接登录一次，这里就能看到 TA 的订单和会员。', 'Not known yet: Telegram gives no phone number. Ask them to open the store’s link and sign in once, and their orders and membership show here.'],
  'tele.a_wrong': ['不是这位顾客', 'Not this customer'], 'tele.a_wrong_q': ['和“{name}”的聊天不再对着这位顾客的订单和会员？以后可以再发一次店铺链接。', 'Stop showing this customer’s orders and membership beside the chat with “{name}”? You can send the store’s link again later.'],
  'tele.a_who_go': ['发店铺链接给 TA', 'Send them the store’s link'],
  'tele.came_link': ['你的公开链接', 'Your public link'], 'tele.came_own': ['给“{name}”的链接', 'The link for “{name}”'], 'tele.came_invite': ['你在 Telegram 里邀请的', 'You invited them on Telegram'], 'tele.came_self': ['自己搜到你的机器人', 'They found your bot'],
  'tele.add': ['加到联系人', 'Add to contacts'], 'tele.added': ['已在联系人里', 'In your contacts'],
  'tele.remark_do': ['写备注', 'Write a note'], 'tele.remark_q': ['给 TA 写个备注，只有你能看到', 'A note for them that only you see'], 'tele.remark_q_store': ['给 TA 写个备注，只有店里能看到', 'A note for them that only the store sees'],
  'tele.open_them': ['在 Telegram 里打开 TA', 'Open them on Telegram'],
  'tele.report': ['举报', 'Report'], 'tele.report_note': ['提交后，平台会看到对方最近发来的 10 条消息，看不到别的。', 'The platform will see the last 10 messages they sent, and nothing else.'],
  'tele.reported': ['已提交，平台会处理', 'Sent. The platform will look at it'],
  'tele.who': ['TA', 'them'],
  // the public pages
  'tele.cmd_privacy': ['隐私说明', 'Privacy'],
  'tele.pv_0': ['有些人和店铺用河马点餐来收发 Telegram 消息。你在 Telegram 里和他们的机器人聊天时：', 'Some people and stores use Hippo Order to read and answer Telegram messages. When you chat with their bot on Telegram:'],
  'tele.pv_1': ['你发的文字、图片、语音、视频和位置，还有你在 Telegram 的名字、用户名和界面语言，会加密存在河马点餐里。我们拿不到你的手机号。', 'The words, pictures, voice messages, videos and places you send, and your Telegram name, username and language, are kept encrypted in Hippo Order. We never get your phone number.'],
  'tele.pv_2': ['只有这个机器人的主人能看到。是店铺的话，就是店里负责回消息的店员。', 'Only the owner of the bot can see them. For a store, that is the staff who answer messages.'],
  'tele.pv_3': ['消息最多存 180 天，之后自动删除。', 'Messages are kept for up to 180 days and then deleted.'],
  'tele.pv_4': ['在聊天里发 /delete，会马上删掉你在那个机器人里的记录。', 'Send /delete in the chat to delete at once what that bot has of you.'],
  'tele.pv_5': ['对方举报你的话，平台会看到你最近发的 10 条消息，处理完就删。没有举报，平台不看内容。', 'If they report you, the platform sees the last 10 messages you sent, until it has dealt with the report. Without a report it does not read anything.'],
  'tele.pv_6': ['消息会经过 Telegram，Telegram 怎么处理以它自己的隐私政策为准。我们不拿这些内容做广告，也不卖给别人。', 'Messages pass through Telegram, whose own privacy policy applies there. We do not use them for ads and do not sell them.'],
  'tele.pv_h': ['你和机器人聊天，会留下什么', 'What is kept when you chat with a bot'],
  'tele.lk_h': ['对上你的会员', 'Match your membership'],
  'tele.lk_p': ['“{tg}”是你的 Telegram 吗？确认后，{store} 的店员在 Telegram 里和你聊天时，能看到你在这家店的订单和会员。', 'Is “{tg}” your Telegram account? Once you confirm, the staff of {store} can see your orders and membership there while chatting with you on Telegram.'],
  'tele.lk_yes': ['是我，确认', 'Yes, it is me'], 'tele.lk_no': ['不是我', 'Not me'],
  'tele.lk_done': ['已经对上了。回到 Telegram 接着聊吧。', 'Matched. Go back to Telegram and go on.'],
  'tele.lk_gone': ['这个链接过期了，请店员重新发一条。', 'This link has ended. Ask the store for a new one.'],
  'tele.lk_store': ['去店铺看看', 'Go to the store'],
  'tele.e.TG_OFF': ['Telegram 互通现在没有开放', 'Telegram chats are not open now'],
  'tele.e.TG_NO_BOT': ['还没有接机器人', 'No bot is connected'],
  'tele.e.TG_BAD_TOKEN': ['Telegram 不认识这把钥匙，检查一下有没有复制全', 'Telegram does not know this key. Check that you copied all of it'],
  'tele.e.TG_BOT_TAKEN': ['这个机器人已经接在别的账号上了，先在那边断开', 'This bot is connected to another account. Disconnect it there first'],
  'tele.e.TG_HAVE_BOT': ['你已经接了一个机器人，先断开它', 'You have a bot connected already. Disconnect it first'],
  'tele.e.TG_BOT_ELSEWHERE': ['这个机器人正在别的系统里用', 'This bot is in use by another system'],
  'tele.e.TG_STOPPED': ['平台停用了你的 Telegram 互通', 'The platform stopped your Telegram connection'],
  'tele.e.TG_NO_MANAGER': ['还不能一键创建，请用“我已经有机器人”', 'Making a bot with one tap is not ready yet. Use “I already have a bot”'],
  'tele.e.TG_UNREACHABLE': ['现在连不上 Telegram，过一会儿再试', 'Telegram cannot be reached now. Try again later'],
  'tele.e.TG_SETUP_GONE': ['这个码已经用过或过期了', 'This code was used or has ended'],
  'tele.e.TG_LINKS_FULL': ['没人用的链接太多了，先作废几条', 'Too many links wait to be used. Cancel some first'],
  'tele.e.TG_BOT_OFF': ['机器人没有接上，发不出去', 'The bot is not connected, so nothing can be sent'],
  'tele.e.TG_BLOCKED': ['先解除拉黑', 'Take the block off first'],
  'tele.e.late': ['发出超过 48 小时，撤不回来了', 'It is over 48 hours old and cannot be taken back'],
  'tele.e.reported': ['已经举报过，平台正在处理', 'You reported this already. The platform is looking at it'],
  'tele.e.net': ['没有网络，再试一次', 'No connection. Try again'],
})
