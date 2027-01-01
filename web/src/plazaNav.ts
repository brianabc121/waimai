// The names of the plaza's channels and of what is one's own in each, for the
// bar and the "我的" menu that every channel carries (PlazaTop.vue,
// PlazaMine.vue, PlazaFrame.vue): apart from the channels' own files, so that
// opening one does not download the words and code of all the others
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP17). 房屋 has its own (homesNav.ts);
// 动态 and 关注 are in posts.ts and follows.ts, which every channel uses.
import { extend } from './i18n'

// The names, then what more than one channel says: 选择位置, 范围, 筛选, how long,
// and why a message was not sent.
extend({
  'hz.nav': ['活动', 'Events'], 'hz.mine_nav': ['我的活动', 'My events'],
  'nw.nav': ['新闻', 'News'], 'nw.mine': ['我的新闻', 'My news'], 'nw.policy': ['编辑方针', 'Editorial policy'],
  'nw.title': ['河马新闻', 'Hippo News'],
  'xz.nav': ['二手闲置', 'Second-hand'], 'xz.mine': ['我的闲置', 'My listings'],
  'jb.nav': ['求职招聘', 'Jobs'], 'jb.mine': ['我的求职', 'My jobs'], 'jb.card': ['求职名片', 'Job card'],
  'yp.nav': ['黄页', 'Directory'], 'yp.mine': ['我的黄页', 'My directory entries'],
  'jb.choose_loc': ['选择位置', 'Choose a place'], 'jb.see_city': ['看看全城', 'See the whole city'],
  'jb.range': ['范围 {km} km', 'Within {km} km'], 'jb.city': ['全城', 'Whole city'], 'jb.city_km': ['全城（{km} 公里）', 'Whole city ({km} km)'],
  'jb.filter': ['筛选', 'Filter'], 'jb.f.reset': ['重置', 'Reset'], 'jb.all': ['全部', 'All'], 'jb.more': ['加载更多', 'Load more'], 'jb.sc.done': ['完成', 'Done'],
  'jb.years': ['{n} 年', '{n} years'], 'jb.months': ['{n} 个月', '{n} months'], 'jb.days': ['{n} 天', '{n} days'],
  'jb.e.words': ['有不允许的内容，请改一下', 'Something there is not allowed; please change it'], 'jb.e.reports': ['今天举报太多了，明天再来', 'Too many reports today; try tomorrow'],
  'dl.e.link': ['不能发链接', 'Links cannot be sent'], 'dl.e.soon': ['发得太快了，稍等一下再发', 'Too fast; wait a moment'],
  'dl.e.closed': ['会话已关闭', 'The conversation is closed'], 'dl.e.blocked': ['对方已不再接收你的消息', 'They no longer take your messages'],
  'dl.e.you_blocked': ['你屏蔽了对方，先取消屏蔽', 'You blocked them; unblock first'],
})
