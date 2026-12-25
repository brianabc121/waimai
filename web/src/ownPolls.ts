// Polls in the groups customers make (docs/USER_GROUP_DESIGN.md §11.1;
// internal/app/owngroups_poll.go): any member starts one as a message of
// kind poll; its answers are words or the cards of stores and goods; the
// members vote and change their votes until it ends.
import { get, post } from './api'
import type { CardView } from './cards'
import type { CardRef } from './cardRefs'
import { extend } from './i18n'

export interface OwnPollVoter { handle?: string; name: string; avatar?: boolean }
// count and who: only for one who sees how the answers stand (they voted, or it ended)
export interface OwnPollOption { text: string; card?: CardView; count: number; who?: OwnPollVoter[] }
export interface OwnPoll {
  id: number; question: string; options: OwnPollOption[]; multi?: boolean; named?: boolean; ends_at: string
  state: 'open' | 'ended'; ended_by?: 'starter' | 'keeper'
  voters: number; voted?: number[]; counts?: boolean; can_end?: boolean
}
export interface OwnPollAnswer { text?: string; card?: CardRef }
export interface OwnPollIn { question: string; options: OwnPollAnswer[]; multi: boolean; named: boolean; hours: number }

export const POLL_Q_MAX = 60, POLL_OPT_MAX = 30, POLL_MIN = 2, POLL_MAX = 10
// how long a poll may stay open: an hour to a week
export const POLL_HOURS = [1, 3, 24, 72, 168]
// so many of those who chose an answer are named before "and n more"
export const POLL_NAMES = 6

export const voteOwnPoll = (id: number, choices: number[]) => post<OwnPoll>(`/customer/own-polls/${id}/vote`, { choices })
export const endOwnPoll = (id: number) => post<OwnPoll>(`/customer/own-polls/${id}/end`)
export const ownPolls = (gid: number, ids: number[]) => get<{ polls: OwnPoll[] }>(`/customer/own-groups/${gid}/polls?ids=${ids.join(',')}`)
// the stores the customer keeps or ordered from, as the cards an answer can be
export const ownPollStores = () => get<{ stores: CardView[] }>('/customer/own-polls/stores')

extend({
  'ug.pl.named': ['公开', 'Public'],
  'ug.pl.change': ['改投', 'Change my vote'],
  'ug.pl.see_after': ['投完才看到结果', 'Results show after you vote'],
  'ug.pl.see_after_named': ['投完才看到结果；这个投票会公开谁投了哪项', 'Results show after you vote; this poll shows who chose what'],
  'ug.pl.ended_starter': ['发起人提前结束了', 'Ended early by its starter'],
  'ug.pl.ended_keeper': ['群主或管理员提前结束了', 'Ended early by the owner or an admin'],
  'ug.pl.end_ask': ['现在结束这个投票？结束后不能再投，也不能重新打开。', 'End this poll now? No more votes after that, and it cannot be reopened.'],
  'ug.pl.more_who': ['等 {n} 人', '+{n} more'],
  'ug.pl.open_card': ['看看', 'Open'],
  'ug.pl.new': ['发起投票', 'New poll'],
  'ug.pl.q': ['问题', 'Question'],
  'ug.pl.q_ph': ['比如：中午吃哪家', 'e.g. Where do we eat at noon?'],
  'ug.pl.opts': ['选项', 'Answers'],
  'ug.pl.opt_ph': ['选项 {n}', 'Answer {n}'],
  'ug.pl.add': ['加一个选项', 'Add an answer'],
  'ug.pl.add_store': ['选店铺', 'Pick stores'],
  'ug.pl.paste': ['用刚复制的：{name}', 'Use what you copied: {name}'],
  'ug.pl.del': ['删掉这个选项', 'Remove this answer'],
  'ug.pl.set_multi': ['可以多选', 'Allow several answers'],
  'ug.pl.set_named': ['公开谁投了哪项', 'Show who chose what'],
  'ug.pl.set_named_hint': ['不公开时，谁也看不到别人投了什么', 'When off, nobody sees what anyone else chose'],
  'ug.pl.hours': ['多久后截止', 'Closes in'],
  'ug.pl.h1': ['1 小时', '1 hour'],
  'ug.pl.h3': ['3 小时', '3 hours'],
  'ug.pl.h24': ['1 天', '1 day'],
  'ug.pl.h72': ['3 天', '3 days'],
  'ug.pl.h168': ['7 天', '7 days'],
  'ug.pl.send': ['发到群里', 'Send to the group'],
  'ug.pl.stores_title': ['选店铺当选项', 'Pick stores as answers'],
  'ug.pl.stores_none': ['还没有关注或点过单的店铺。先去店铺页点“关注”，或者在店铺页、商品页点“复制卡片”再回来。',
    'No stores followed or ordered from yet. Follow a store on its page, or tap "Copy card" on a store or product page and come back.'],
  'ug.pl.stores_ok': ['加上（{n}）', 'Add ({n})'],
  'ug.pl.need': ['写上问题和至少 2 个选项', 'Write a question and at least 2 answers'],
  'ug.pl.same': ['有两个选项一样', 'Two answers are the same'],
  'ug.e.POLLS_OPEN': ['群里同时最多 3 个投票在进行，先结束一个再发', 'A group has at most 3 polls open; end one first'],
  'ug.e.POLL_ENDED': ['投票已经结束了', 'This poll has ended'],
})
