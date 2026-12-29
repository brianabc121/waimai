// The platform's side of the plaza's recommendations
// (docs/PLAZA_RECO_DESIGN.md §12.6): the interest tags and the keywords.
// Texts are [zh, en].
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import { qs } from '../util'

export interface RecoTag {
  id: number; code: string; group: string; life: 'fast' | 'normal' | 'ever'; sort: number
  names: Record<string, string>; words: string[]; off: boolean; merged_into?: number; posts: number
  // readers whose long ledger still holds a point of it (§12.6 "多少人感兴趣")
  fans: number
  // posts of the last 30 days the model said are about it first, and of them
  // those the rules too found it in (§25.9)
  by_model: number; by_rule: number
  // seed: came with the system; platform: added on this page; auto: grew by
  // itself (§25.11), made_of saying on what. kept: one that grew and the
  // platform has saved since; retired: one that grew, went cold and was
  // switched off by itself
  made_by: 'seed' | 'platform' | 'auto'; made_of?: { day?: string; posts?: number; writers?: number; why?: string }
  kept?: boolean; retired?: boolean
}
// the tags growing by themselves (§25.11): the numbers the daily look goes by
// and what the last one did
export interface RecoGrowMade { id: number; code: string; name: string; posts: number; writers: number }
export interface RecoGrowDropped { code: string; name: string; why: string; posts: number; writers: number }
export interface RecoGrowHot { id: number; word: string; posts: number; writers: number }
export interface RecoGrowRun {
  day: string; ran_at: string; asked: boolean; model: string; posts: number; loose: number; note: string
  made: RecoGrowMade[]; dropped: RecoGrowDropped[]; retired: RecoGrowMade[]; hot: RecoGrowHot[]
}
export interface RecoGrow {
  model_on: boolean; days: number; loose_min: number; night_max: number; live_max: number; min_posts: number; min_writers: number; keep_days: number
  last: RecoGrowRun | null
}
// how well the rules alone say what a post is about, beside the model (§25.9)
export interface RecoAgree {
  days: number; posts: number; same_first: number; share: number; none: number
  by_lang: { lang: string; posts: number; share: number }[]
}
export interface RecoTagsPage {
  groups: string[]; tags: RecoTag[]
  posts: number; tagged: number; by_model: number; waiting: number; keywords: number
  agree: RecoAgree
  grow: RecoGrow
}
export interface RecoTagIn { code?: string; group: string; life: string; sort: number; names: Record<string, string>; words: string[]; off: boolean }
export interface RecoKeyword { id: number; word: string; shown: string; off: boolean; into?: string; posts: number; posts_30: number; fans: number }
export interface RecoKeywordList { items: RecoKeyword[]; total: number; page: number; size: number }

export const RECO_LIVES = ['fast', 'normal', 'ever'] as const
// the app's languages by their own names, Chinese first
export const RECO_LANGS: [string, string][] = [
  ['zh', '中文'], ['zh-Hant', '繁體中文'], ['en', 'English'], ['th', 'ไทย'], ['vi', 'Tiếng Việt'], ['fr', 'Français'],
  ['ar', 'العربية'], ['es', 'Español'], ['ru', 'Русский'], ['ja', '日本語'], ['my', 'မြန်မာ'], ['km', 'ខ្មែរ'],
]
// the words of a tag as typed: one a line, or parted by commas
export const wordsOf = (s: string) => [...new Set(s.split(/[\n,，、;；]+/).map(x => x.trim()).filter(Boolean))]

// "总览" (docs/PLAZA_RECO_DESIGN.md §12.1): a period's numbers, where what
// "推荐" shows comes from, the cities, how evenly, today's thresholds
export interface RecoBoardNums { readers: number; views: number; opens: number; acts: number; writers: number; trials: number; trials_done: number; no: number }
export interface RecoBoardCity { id: number; name: string; country: string; readers: number; posts: number; views: number; local: number; state: '' | 'ok' | 'short' | 'few' }
export interface RecoBoard {
  country: string; days: number; at: string; now: RecoBoardNums; was: RecoBoardNums; trial_views: number
  sources: { via: string; views: number }[]; cities: RecoBoardCity[]; city_count: number; small_city: number
  even: { writers: number; seen: number; posts: number; views: number; top_posts: number; top_views: number }
  cuts: { country: string; cuts: number[]; posts: number; src: string }[]; cuts_day?: string | null; countries: string[]
}

const A = '/admin/community/reco'
export const recoBoard = (country: string, fresh = false) => get<RecoBoard>(`${A}/board${qs({ country, fresh: fresh ? 1 : 0 })}`)
export const recoTags = () => get<RecoTagsPage>(`${A}/tags`)
export const saveRecoTag = (id: number, t: RecoTagIn) => id ? put<RecoTag>(`${A}/tags/${id}`, t) : post<RecoTag>(`${A}/tags`, t)
export const mergeRecoTag = (id: number, into: number) => post(`${A}/tags/${id}/merge`, { into })
export const runRecoTags = () => post<{ tagged: number }>(`${A}/tags/run`, {})
export const growRecoTags = () => post<RecoGrowRun>(`${A}/grow`, {})
export const recoKeywords = (q: string, state: string, page: number) => get<RecoKeywordList>(`${A}/keywords${qs({ q, state, page })}`)
export const setRecoKeyword = (id: number, off: boolean) => put(`${A}/keywords/${id}`, { off })
export const mergeRecoKeyword = (id: number, into: number) => post(`${A}/keywords/${id}/merge`, { into })

extend({
  'cy.rb.all': ['全部国家', 'All countries'],
  'cy.rb.period': ['最近 {n} 天，和上一个 {n} 天比', 'The last {n} days, against the {n} before'],
  'cy.rb.at': ['{when} 算的', 'Worked out {when}'], 'cy.rb.fresh': ['重新算', 'Work out again'],
  'cy.rb.how': ['数的是“一个人某天在‘推荐’里第一次看到一条动态”，不是卡片出了多少次。同一个人同一天先在“附近”或“热门”看到、后来又在“推荐”里看到的，算前一个地方的。',
    'Counted: a person seeing a post in “For you” for the first time that day, not cards served. Seen first under “Nearby” or “Hot” and then in “For you” the same day, it counts for the first.'],
  'cy.rb.t.readers': ['看“推荐”的人', 'People reading “For you”'], 'cy.rb.t.avg': ['每人平均看几条', 'Posts seen per person'],
  'cy.rb.t.open': ['点开的比例', 'Opened'], 'cy.rb.t.act': ['互动的比例', 'Answered'],
  'cy.rb.t.writers': ['发动态的人', 'People posting'], 'cy.rb.t.trial': ['新动态保底完成', 'New posts that got their readers'],
  'cy.rb.t.no': ['被“不感兴趣”的比例', 'Marked “not interested”'],
  'cy.rb.t.no_tip': ['读者说了“不感兴趣”的次数 ÷ “推荐”里看到的条数（{n} 次）', 'Times a reader said “not interested”, against posts seen in “For you” ({n} times)'],
  'cy.rb.t.act_tip': ['看到以后点赞、收藏、评论或转发了的', 'Liked, kept, commented on or passed on after seeing it'],
  'cy.rb.t.trial_tip': ['第一天结束的新动态里，被 {n} 个人看到过的占多少（{done} / {all} 条）', 'Of the new posts whose first day is over, those seen by {n} people ({done} of {all})'],
  'cy.rb.d.pct': ['{n}%', '{n}%'], 'cy.rb.d.avg': ['{n} 条', '{n}'], 'cy.rb.d.pt': ['{n} 个点', '{n} pts'],
  'cy.rb.d.same': ['和上一个 {n} 天一样', 'Same as the {n} days before'], 'cy.rb.d.none': ['上一个 {n} 天没有数', 'Nothing in the {n} days before'],
  'cy.rb.src': ['内容从哪来', 'Where it comes from'], 'cy.rb.src_sub': ['“推荐”里看到的每 100 条', 'Of every 100 posts seen in “For you”'],
  'cy.rb.src_none': ['这几天还没有人在“推荐”里看到动态。', 'Nobody has seen a post in “For you” these days.'],
  'cy.rb.s.city': ['本城', 'The city’s own'], 'cy.rb.s.city_sub': ['新的和好的', 'new and good'],
  'cy.rb.s.follow': ['关注的人和店', 'People and stores followed'],
  'cy.rb.s.country': ['本国 · 能走远的', 'The country · of use anywhere'], 'cy.rb.s.hot': ['外地热门', 'Hot from elsewhere'],
  'cy.rb.s.world': ['各地 · 能走远的', 'Everywhere · of use anywhere'],
  'cy.rb.s.trial': ['新动态的保底位', 'Places kept for new posts'], 'cy.rb.s.trial_sub': ['大多也是本城的', 'mostly the city’s own too'],
  'cy.rb.s.fresh': ['换换口味', 'Something different'], 'cy.rb.s.fresh_sub': ['读者没看过的类别里质量好的', 'good posts of a kind the reader never read'],
  'cy.rb.s.alike': ['相似的内容', 'Posts alike'], 'cy.rb.s.alike_sub': ['和刚互动的相似、喜欢这条的人还喜欢', 'like one just liked, and what the same people liked'],
  'cy.rb.src_tip': ['{n} 次，占 {pct}%', '{n} times, {pct}%'],
  'cy.rb.city': ['每个城市内容够不够', 'Has each city enough of its own'], 'cy.rb.own': ['本城的', 'Its own'], 'cy.rb.out': ['外面补的', 'From outside'],
  'cy.rb.c.city': ['城市', 'City'], 'cy.rb.c.readers': ['看“推荐”的人', 'Readers'], 'cy.rb.c.posts': ['新动态', 'New posts'],
  'cy.rb.c.mix': ['“推荐”里本城的和外面补的', 'Its own and from outside, in “For you”'], 'cy.rb.c.state': ['状态', 'State'],
  'cy.rb.c.unread': ['没人看', 'nobody read it'],
  'cy.rb.st.ok': ['充足', 'Enough'], 'cy.rb.st.short': ['偏少', 'Short'], 'cy.rb.st.few': ['很少', 'Few'],
  'cy.rb.city_note': ['充足：“推荐”里本城的占一半以上。偏少：不到一半。很少：{days} 天不到 {n} 条新动态，这些城市每 10 条留 2 条新动态位。',
    'Enough: half or more of “For you” is the city’s own. Short: less than half. Few: under {n} new posts in {days} days; these cities keep 2 places in 10 for new posts.'],
  'cy.rb.city_none': ['这几天没有城市有人看“推荐”，也没有新动态。', 'No city had readers of “For you” or new posts these days.'],
  'cy.rb.city_more': ['只列了看的人最多的 {n} 个城市，一共 {all} 个。', 'The {n} cities most read, of {all}.'],
  'cy.rb.even': ['曝光分得匀不匀', 'How evenly readers are shared'],
  'cy.rb.even_seen': ['发过动态的 {all} 人里，{n} 人的动态有人看到', 'Of {all} who posted, {n} had a post seen'],
  'cy.rb.even_top': ['看得最多的前 10% 的动态（{n} 条）拿走的曝光', 'Taken by the tenth of the posts most seen ({n})'],
  'cy.rb.even_note': ['只有少数人拿到曝光，其他人就不发了。第二个数越低越匀，超过 60% 会标黄。', 'When few get the readers, the others stop posting. The lower the second number the better; over 60% it turns yellow.'],
  'cy.rb.cuts': ['今天的档位门槛', 'Today’s thresholds'], 'cy.rb.cuts_sub': ['每天夜里自动算', 'worked out every night'],
  'cy.rb.cuts_day': ['{day} 的', 'of {day}'],
  'cy.rb.k.country': ['国家', 'Country'], 'cy.rb.k.cuts': ['各档从多少热度起', 'Each tier starts at'], 'cy.rb.k.src': ['按什么算的', 'From'],
  'cy.rb.k.posts': ['{n} 条动态', '{n} posts'],
  'cy.rb.cuts_none': ['还没算过，今晚算过以后才有。', 'Not worked out yet: after tonight.'],
  'cy.rt.tab_tags': ['标签', 'Tags'], 'cy.rt.tab_kw': ['关键词', 'Keywords'],
  'cy.rt.intro': ['每条动态发布时自动打 1–3 个兴趣标签，“推荐”按它们找喜欢这类内容的人。作者和读者都看不到标签。不设健康、宗教、政治、性取向、收入债务这些敏感的标签。',
    'Each post gets one to three interest tags when it is published; "For you" uses them to find the readers who like such content. Neither writers nor readers see the tags. There are no tags for health, religion, politics, orientation, income or debt.'],
  'cy.rt.sum': ['最近 30 天发出 {posts} 条动态：{tagged} 条有标签，其中 {ai} 条是 AI 审核时判断的，其余按规则；{waiting} 条还没算。',
    '{posts} posts in the last 30 days: {tagged} tagged, {ai} of them by the model during review and the rest by rule; {waiting} not worked out yet.'],
  'cy.rt.ai_off_hint': ['AI 审核没开的时候按规则打：话题、店铺的大类，和下面每个标签的关键词。', 'While AI review is off, tags come from the rules: the topic, the kind of store, and each tag\'s words below.'],
  'cy.rt.run': ['现在补算', 'Work them out now'], 'cy.rt.ran': ['补算了 {n} 条', '{n} worked out'],
  'cy.rt.add': ['新增标签', 'Add a tag'], 'cy.rt.edit': ['编辑', 'Edit'], 'cy.rt.merge': ['合并到…', 'Merge into…'],
  'cy.rt.ag_title': ['规则和 AI 对得上吗', 'The rules beside the model'],
  'cy.rt.ag_none': ['最近 {days} 天还没有 AI 读过并给了标签的动态，暂时比不了。', 'No post was tagged by the model in the last {days} days: nothing to compare yet.'],
  'cy.rt.ag_sum': ['最近 {days} 天 AI 给了标签的 {posts} 条动态里，只按规则算：第一个标签和 AI 一样的占 {first}%，至少有一个标签相同的占 {share}%，一个标签都认不出的占 {none}%。',
    'Of the {posts} posts the model tagged in the last {days} days, by the rules alone: the first tag is the model\'s in {first}%, at least one tag is shared in {share}%, and no tag is found in {none}%.'],
  'cy.rt.ag_lang': ['按动态的语言（至少一个标签相同）', 'By the language of the post (at least one tag shared)'],
  'cy.rt.ag_lang_row': ['{lang} {posts} 条 · {pct}%', '{lang}: {posts} posts · {pct}%'],
  'cy.rt.ag_lang_none': ['没标语言', 'No language'],
  'cy.rt.ag_hint': ['对得上的比例够高，可以到“社区 → 设置”打开“分类按规则来”，AI 就只判能走多远和内容好坏，每条动态少用约 750 个 token。哪个标签认得出的少，就给它补关键词。AI 能看图片和视频，规则只看文字，没有字的动态规则认不出，所以这个比例到不了 100%。',
    'When they agree often enough, turn on “Tags by the rules” under Community → Settings: the model then only says how far a post may travel and how good it is, some 750 tokens less a post. Add words to the tags the rules find least. The model sees pictures and video, the rules read only the words, so a post without words is never found by them: the share does not reach 100%.'],
  'cy.rt.h_rule': ['规则认得出', 'Found by the rules'],
  'cy.rt.h_rule_tip': ['最近 30 天 AI 判成这个标签（排第一）的动态里，规则也认出这个标签的比例', 'Of the posts the model put under this tag first in the last 30 days, the share in which the rules found it too'],
  'cy.rt.words_more': ['… 共 {n} 个', '… {n} in all'],
  'cy.rt.h_tag': ['标签', 'Tag'], 'cy.rt.h_life': ['时效', 'Stays useful'], 'cy.rt.h_words': ['关键词（规则用）', 'Words (for the rules)'],
  'cy.rt.h_posts': ['最近 30 天动态', 'Posts, 30 days'], 'cy.rt.h_fans': ['多少人感兴趣', 'Readers into it'],
  'cy.rt.h_fans_tip': ['长期兴趣里还记着它的读者（没有选“少看这类”的）', 'Readers whose long-term interests still hold it (and who did not ask to see less of it)'], 'cy.rt.h_state': ['状态', 'State'],
  'cy.rt.on': ['在用', 'In use'], 'cy.rt.off': ['已停用', 'Off'], 'cy.rt.merged': ['已合并到 {name}', 'Merged into {name}'],
  // the tags growing by themselves (§25.11)
  'cy.rg.title': ['分类自己长', 'Tags that grow by themselves'],
  'cy.rg.how': ['系统每天看一遍最近 {days} 天对不上任何分类的动态。同一类内容有 {posts} 条以上、出自 {writers} 个以上不同的人，就自动加一个分类（一次最多 {night} 个，在用的到 {max} 个为止）。自动加的分类过了 {keep} 天还没人发、没人感兴趣，会自动停用；你在这里改过并保存的，就归你管，不再自动停用。不会加健康、宗教、政治立场、性取向、收入债务这些分类。读者不会收到任何提示。',
    'Once a day the system looks at the last {days} days\' posts that fit no tag. Where {posts} or more of a kind were written by {writers} or more different people, it adds a tag ({night} a time at most, until {max} are in use). A tag added this way that nobody writes under nor likes after {keep} days is switched off again; one you have changed and saved here is yours and stays. No tag is made about health, religion, political views, sexual orientation, income or debt. Readers are told nothing.'],
  'cy.rg.no_model': ['现在没有模型在读动态（“社区 → 设置”里的 AI 审核没开，或者模型接入没配好），系统不会自己加分类。下面的热词可以点“做成分类”手工加。',
    'No model is reading posts now (AI review is off under Community → Settings, or no model line is set up), so no tag is added by itself. A busy keyword below can be made a tag by hand.'],
  'cy.rg.never': ['还没看过。每天自动看一遍，也可以点“现在看一遍”。', 'Not looked at yet. It is looked at once a day; “Look now” does it at once.'],
  'cy.rg.last': ['上一次 {when}：看了 {posts} 条动态，其中 {loose} 条的内容对不上任何分类（AI 没给它分类，正文里也没有哪个分类的关键词，只按话题或店铺类型归了类）。',
    'Last look {when}: {posts} posts, {loose} of them about nothing a tag covers (the model gave none and no tag’s word is in the text: only the topic or the kind of store placed them).'],
  'cy.rg.made': ['加了', 'Added'], 'cy.rg.made_row': ['{name}（{posts} 条动态、{writers} 个人在发）', '{name} ({posts} posts by {writers} people)'],
  'cy.rg.dropped': ['模型提了但没加', 'Proposed, not added'], 'cy.rg.dropped_row': ['{name}：{why}', '{name}: {why}'],
  'cy.rg.retired': ['冷了，自动停用', 'Went cold, switched off'],
  'cy.rg.nothing': ['模型看过了，没有该加的分类。', 'The model looked: no tag is due.'],
  'cy.rg.n.no_model': ['没有模型在读动态，这次没有问模型。', 'No model reads posts, so none was asked.'],
  'cy.rg.n.full': ['在用的分类已经到 {max} 个，不再自动加。', '{max} tags are in use: no more are added by themselves.'],
  'cy.rg.n.few': ['对不上分类的动态不到 {n} 条，不用加。', 'Fewer than {n} posts fit no tag: nothing to add.'],
  'cy.rg.n.refused': ['模型没有回答。', 'The model did not answer.'], 'cy.rg.n.unread': ['模型的回答看不懂。', 'The model’s answer could not be read.'],
  'cy.rg.n.error': ['问模型时出错：{msg}', 'Asking the model failed: {msg}'],
  'cy.rg.w.taken': ['和已有的分类重了', 'a tag like it exists'], 'cy.rg.w.group': ['模型给的内容不合格式', 'not well-formed'], 'cy.rg.w.name': ['模型给的内容不合格式', 'not well-formed'],
  'cy.rg.w.sensitive': ['属于不设的敏感分类', 'a sensitive kind no tag is made of'], 'cy.rg.w.few_words': ['没有能用来认它的词', 'no words to find it by'],
  'cy.rg.w.thin': ['发的人还不够多（{posts} 条、{writers} 个人）', 'too few write about it ({posts} posts by {writers} people)'],
  'cy.rg.w.night': ['一次加够了，留到下一次', 'enough added for one look'], 'cy.rg.w.full': ['在用的分类已经够多', 'enough tags in use'],
  'cy.rg.hot': ['对不上分类的动态里常出现的词', 'Keywords busy among posts that fit no tag'], 'cy.rg.hot_none': ['没有。', 'None.'],
  'cy.rg.hot_row': ['{word} · {posts} 条', '{word} · {posts}'], 'cy.rg.hot_tip': ['最近 {days} 天 {posts} 条动态、{writers} 个人在发', '{posts} posts by {writers} people in the last {days} days'],
  'cy.rg.make': ['做成分类', 'Make a tag'], 'cy.rg.run': ['现在看一遍', 'Look now'], 'cy.rg.ran': ['看过了', 'Looked'],
  'cy.rg.auto': ['自动加的', 'Grew by itself'], 'cy.rg.auto_kept': ['自动加的，已归你管', 'Grew by itself, now yours'],
  'cy.rg.auto_of': ['{day} 自动加的：当时 {posts} 条动态、{writers} 个人在发。', 'Added by itself on {day}: {posts} posts by {writers} people then.'],
  'cy.rg.cold': ['冷了，自动停用', 'Went cold, off'],
  'cy.rt.g.food': ['吃喝', 'Food & drink'], 'cy.rt.g.shop': ['买东西', 'Shopping'], 'cy.rt.g.life': ['海外生活', 'Life abroad'],
  'cy.rt.g.work': ['工作和生意', 'Work & business'], 'cy.rt.g.family': ['家庭', 'Family'], 'cy.rt.g.fun': ['玩', 'Fun'],
  'cy.rt.g.people': ['人和事', 'People & stories'], 'cy.rt.g.news': ['时事', 'News'], 'cy.rt.g.help': ['互助', 'Helping out'],
  'cy.rt.life.fast': ['很快过期', 'Days'], 'cy.rt.life.normal': ['一般', 'Normal'], 'cy.rt.life.ever': ['一直有用', 'Months'],
  'cy.rt.f_title_new': ['新增标签', 'New tag'], 'cy.rt.f_title': ['编辑标签', 'Edit tag'],
  'cy.rt.f_code': ['代码', 'Code'], 'cy.rt.f_code_hint': ['小写字母、数字和下划线，2–24 位，建了以后不能改。', 'Small letters, digits and _, 2 to 24; it cannot be changed later.'],
  'cy.rt.f_group': ['分组', 'Group'], 'cy.rt.f_life': ['这类内容多久过期', 'How long such posts stay useful'],
  'cy.rt.f_life_hint': ['很快过期：优惠、求助，几天后不再推荐；一直有用：做法、攻略，能推荐几个月。', 'Days: offers and requests, not recommended after a few days. Months: recipes and guides.'],
  'cy.rt.f_sort': ['排序', 'Order'], 'cy.rt.f_names': ['名字', 'Names'], 'cy.rt.f_names_hint': ['中文必填，其他语言不填就显示中文。', 'Chinese is required; a language left empty shows the Chinese name.'],
  'cy.rt.f_words': ['关键词', 'Words'], 'cy.rt.f_words_hint': ['一行一个或用逗号隔开，每个 2–20 个字，最多 200 个，哪种语言都可以写。规则靠它们认：中文、日文、泰文、高棉文、缅文、阿拉伯文在正文里出现就算；英文、越南文、法文、西班牙文、俄文要是完整的词（“visa” 不会在 “visage” 里被认出来），不带声调符号写的也认。',
    'One a line or parted by commas, 2–20 characters each, 200 at most, in any language. The rules go by them: Chinese, Japanese, Thai, Khmer, Burmese and Arabic words are found anywhere in the text; English, Vietnamese, French, Spanish and Russian ones only as whole words (“visa” is not found in “visage”), written with or without their marks.'],
  'cy.rt.f_off': ['停用（已经打上的动态不变，新动态不再打这个标签）', 'Off (posts that have it keep it; new posts do not get it)'],
  'cy.rt.save': ['保存', 'Save'], 'cy.rt.cancel': ['取消', 'Cancel'], 'cy.rt.saved': ['已保存', 'Saved'],
  'cy.rt.m_title': ['把“{name}”合并到', 'Merge "{name}" into'],
  'cy.rt.m_hint': ['合并以后：带这个标签的 {n} 条动态改成新标签，它的关键词也并过去，这个标签永久停用。不能撤销。',
    'After merging, the {n} posts with this tag carry the other one, its words go there too, and this tag is off for good. This cannot be undone.'],
  'cy.rt.m_pick': ['选一个在用的标签', 'Pick a tag in use'], 'cy.rt.m_go': ['合并', 'Merge'],
  'cy.rt.e_taken': ['这个代码已经有标签在用了', 'A tag has this code already'], 'cy.rt.e_gone': ['找不到这个标签或关键词，请刷新', 'No such tag or keyword; reload the page'],
  'cy.rt.e_words': ['两个标签的词合在一起超过 200 个。先删掉一些再合并。', 'The two have more than 200 words together: take some out, then merge.'],
  'cy.rt.e_merge': ['不能合并到自己，也不能合并到已经停用的', 'It cannot be merged into itself or into one that is off'],

  'cy.rk.intro': ['关键词比标签细一层（“重庆火锅”“9G 签证”），AI 审核时从正文里提，自动长出来，不用一个个加。同一个意思的可以合并，不合适的停用（停用后从动态上拿掉，以后也不会再长出来）。',
    'Keywords are finer than tags ("重庆火锅", "9G 签证"). The model finds them in posts during review, so the list grows by itself. Merge the ones that mean the same; switch off the ones that do not belong (they come off the posts and are not found again).'],
  'cy.rk.search': ['搜关键词', 'Search keywords'], 'cy.rk.s_on': ['在用', 'In use'], 'cy.rk.s_off': ['已停用', 'Off'], 'cy.rk.s_all': ['全部', 'All'],
  'cy.rk.h_word': ['关键词', 'Keyword'], 'cy.rk.h_key': ['归一后的写法', 'Kept as'], 'cy.rk.h_posts': ['动态数', 'Posts'], 'cy.rk.h_30': ['最近 30 天', '30 days'],
  'cy.rk.none': ['还没有关键词。打开 AI 审核以后，新动态会自动带上关键词。', 'No keywords yet. With AI review on, new posts bring them.'],
  'cy.rk.none_q': ['没有找到', 'Nothing found'],
  'cy.rk.turn_off': ['停用', 'Switch off'], 'cy.rk.turn_on': ['恢复', 'Switch on'], 'cy.rk.merge': ['合并到…', 'Merge into…'],
  'cy.rk.off_confirm': ['停用“{word}”？带这个词的 {n} 条动态会去掉它，以后也不再收这个词。', 'Switch off "{word}"? The {n} posts with it lose it, and it is not found again.'],
  'cy.rk.into': ['已合并到 {word}', 'Merged into {word}'],
  'cy.rk.m_title': ['把“{word}”合并到', 'Merge "{word}" into'], 'cy.rk.m_ph': ['输入要并入的关键词', 'Type the keyword to merge into'],
  'cy.rk.m_go': ['合并到“{word}”', 'Merge into "{word}"'],
  'cy.rk.m_hint': ['合并以后，带“{word}”的动态改成新的词，以后再出现“{word}”也记成新的词。不能撤销。',
    'After merging, posts with "{word}" carry the other word, and "{word}" found later is kept as the other. This cannot be undone.'],
  'cy.rk.total': ['共 {n} 个', '{n} in all'],
})
