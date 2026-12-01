// The names of "我的闲置" (docs/SECONDHAND_JOBS_DESIGN.md §5.3) and "我的新闻"
// (docs/NEWS_DESIGN.md §5.6) in the lists of "me", apart from market.ts and
// news.ts so that every page of "me" does not load them.
import { extend } from '../../i18n'

extend({ 'me.listings': ['我的闲置', 'My listings'], 'me.news': ['我的新闻', 'My news'] })
