// The platform's own accounts (运营号, docs/OPS_API_DESIGN.md §6): what a
// face of one carries, what its page and card say, the customer's switch,
// and the page "关于运营号". The scripts that write as them use /ops/v1; no
// page here writes as one.
import { extend, t } from './i18n'

// on every face of an account of the platform (YY12): where its label shows
// (everywhere: beside its name wherever it is; profile: on its page and card
// only) and the label's words
export interface OpsTag { label: 'everywhere' | 'profile'; text: string }
// on its page and card, whatever the label (YY13)
export interface OpsProfile { label: 'everywhere' | 'profile'; text: string; intro?: string; topic?: string; team: string; old_name?: string }

// the label's words: the three the platform offers in the reader's language,
// any other as the platform wrote it
const presets: Record<string, string> = { 平台运营: 'ops.t.platform', 河马小编: 'ops.t.editor', 河马编辑部: 'ops.t.desk' }
export const opsText = (text: string) => presets[text] ? t(presets[text]) : text || t('ops.t.platform')

// shownHere: the label beside a name on this kind of place (YY12)
export const opsShown = (tag: OpsTag | undefined, page = false) => !!tag && (page || tag.label === 'everywhere')

export const opsAboutPath = '/about/ops-accounts'

extend({
  'ops.t.platform': ['平台运营', 'Hippo team'],
  'ops.t.editor': ['河马小编', 'Hippo editor'],
  'ops.t.desk': ['河马编辑部', 'Hippo desk'],
  'ops.hint': ['河马平台的运营账号，不是普通用户。发的是平台整理的本地信息。', 'An account run by the Hippo platform, not a regular user. It posts local information the platform puts together.'],
  'ops.about_link': ['关于运营号', 'About platform accounts'],
  // the page and the card (YY13)
  'ops.page_note': ['这是河马平台的运营账号，发的是平台整理的本地信息，每条都写了来源；不是普通用户。', 'This is an account run by the Hippo platform. It posts local information the platform puts together, each with its source. It is not a regular user.'],
  'ops.page_team': ['负责：{team}', 'Run by: {team}'],
  'ops.team': ['河马点餐运营团队', 'the Hippo Order operations team'],
  'ops.topic': ['主题：{topic}', 'Topic: {topic}'],
  'ops.old_name': ['曾用名：{name}', 'Formerly: {name}'],
  'ops.card_line': ['河马平台的运营账号', 'An account run by the Hippo platform'],
  'ops.no_see': ['不看这个运营号', 'Hide this account'],
  'ops.see_again': ['重新看这个运营号', 'Show this account again'],
  // the customer's switch (YY18)
  'ops.pv.ok': ['平台运营号可以评论、关注和私聊我', 'Platform accounts may comment, follow and message me'],
  'ops.pv.ok_s': ['关掉后运营号不能评论你的动态、关注你、私聊你，已有的关注会取消', 'Off: platform accounts cannot comment on your posts, follow you or message you, and their follows of you end'],
  // the page "关于运营号" (YY13)
  'ops.ab.title': ['关于运营号', 'About platform accounts'],
  'ops.ab.why_t': ['为什么有运营号', 'Why there are platform accounts'],
  'ops.ab.why': ['新开的城市里还没有多少人发动态。河马平台用自己的账号整理本地的信息（开业、活动、生活提醒、新闻），让大家一来就有东西可看。', 'A new city has few posts yet. The Hippo platform uses its own accounts to put together local information (new openings, events, everyday tips, news), so there is something to read from the first day.'],
  'ops.ab.what_t': ['它们发什么', 'What they post'],
  'ops.ab.what': ['平台整理的本地信息，每条都写了从哪来；回答问题、补充信息、欢迎新来的人、提醒防骗。程序或 AI 帮着写的会标出来。', 'Local information the platform puts together, each with where it came from; answers to questions, more details, a welcome to newcomers, warnings about scams. What a program or AI helped write is marked.'],
  'ops.ab.not_t': ['它们不做什么', 'What they never do'],
  'ops.ab.not': ['不下单、不打分、不写店铺评价、不点赞；不夸也不贬哪一家店；不假装是普通人或说自己吃过、买过；它们的评论和关注不算进热度、粉丝数和评分。', 'They never order, rate, review a store or like a post; they never praise or run down a store; they never pretend to be a regular person or to have eaten or bought something. Their comments and follows count in no heat, follower number or rating.'],
  'ops.ab.off_t': ['怎么不看、不让它们找我', 'How to hide them or keep them away'],
  'ops.ab.off': ['在一个运营号的主页点“⋯ → 不看这个运营号”，广场里就看不到它。到“我的 → 隐私设置”关掉“平台运营号可以评论、关注和私聊我”，所有运营号都不能再评论你的动态、关注你或私聊你。你也可以直接删掉自己动态下面运营号的评论。', 'On an account’s page tap “⋯ → Hide this account” and it is gone from your plaza. Under Me → Privacy turn off “Platform accounts may comment, follow and message me” and none of them can comment on your posts, follow you or message you again. You may also delete their comments under your own posts.'],
  'ops.ab.report_t': ['怎么投诉', 'How to complain'],
  'ops.ab.report': ['觉得运营号的内容不对，在那条内容上点“举报”，或者联系平台客服，平台的人会看。', 'If something a platform account wrote is wrong, tap Report on it or write to the platform’s support; a person on the platform will look at it.'],
  'ops.ab.support': ['联系平台客服', 'Write to support'],
})
