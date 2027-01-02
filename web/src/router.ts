import { createRouter, createWebHistory, type LocationQuery } from 'vue-router'
import { can, homeFor, hqRoles, loadSession, officeRoles, scopeFor, session, useScope } from './session'
import { adminScope } from './i18n'
import { get } from './api'
import { ownSite, ownSiteRedirect, ownSlug, site, storeURL } from './site'
import { watchPages } from './seo'
import { urlLang } from './langs'
import { movedInApp } from './themes/stats'

// a word of the address's query, when it is there once
const one = (v: unknown) => typeof v === 'string' ? v : undefined

// how many pages were gone to, an address changed in place not one of them
let went = 0, spot: unknown

export const router = createRouter({
  // a page opened in a language (/th/…) keeps it as the visitor goes on
  // (docs/SEO_DESIGN.md §5.3): every route also works under it
  history: createWebHistory(urlLang ? `/${urlLang}` : undefined),
  // back and forward come back where the page was (docs/PLAZA_PC_DESIGN.md
  // §13): the plaza's lists are kept (App.vue) so they are there at once;
  // another page may still be reading, so wait a little for it to be tall
  // enough; a page left again meanwhile is not waited for, or the next one would
  // be scrolled. Going on to a new page leaves the scrolling as it was before.
  scrollBehavior(_to, _from, saved) {
    if (window.history.state?.position !== spot) { went++; spot = window.history.state?.position }
    const n = went
    if (!saved) return false
    return new Promise(done => {
      const t0 = Date.now()
      const tick = () => n !== went ? done(false) : document.documentElement.scrollHeight >= saved.top + window.innerHeight || Date.now() - t0 > 1500
        ? done(saved) : requestAnimationFrame(tick)
      tick()
    })
  },
  routes: [
    // the mall, or the store itself on its own page (site.ts)
    { path: '/', component: () => import('./views/HomeView.vue') },
    { path: '/checkout', component: () => import('./views/CheckoutView.vue'), props: () => ({ slug: ownSlug() }),
      beforeEnter: () => ownSite() || '/' },
    { path: '/mall/s/:slug', component: () => import('./views/StoreShell.vue'), props: true },
    // a head office brand's page: its outlets, one picked (docs/CHAIN_DESIGN.md §8.3)
    { path: '/mall/b/:slug', component: () => import('./views/mall/BrandView.vue'), props: true },
    { path: '/mall/:cc([a-z]{2})/:city?/:cat?', component: () => import('./views/mall/MallCity.vue'), props: true },
    { path: '/mall/s/:slug/checkout', component: () => import('./views/CheckoutView.vue'), props: true },
    // the store's offers: top-ups, coupons, order offers (docs/STORED_VALUE_DESIGN.md §5)
    { path: '/mall/s/:slug/offers', component: () => import('./views/StoreOffers.vue'), props: true },
    { path: '/offers', component: () => import('./views/StoreOffers.vue'), props: () => ({ slug: ownSlug() }),
      beforeEnter: () => ownSite() || '/' },
    // booking a service: services, who, when, then the service order (docs/BOOKING_DESIGN.md §7.1)
    { path: '/mall/s/:slug/book', component: () => import('./views/service/BookView.vue'), props: true },
    { path: '/book', component: () => import('./views/service/BookView.vue'), props: () => ({ slug: ownSlug() }),
      beforeEnter: () => ownSite() || '/' },
    // The link merchants used to share: now their own page, or the store in
    // the mall while the platform has no domain for those pages.
    { path: '/s/:slug', component: () => import('./views/NotFound.vue'), beforeEnter: to => oldStoreLink(to.params.slug as string, to.query, false) },
    { path: '/s/:slug/checkout', component: () => import('./views/NotFound.vue'), beforeEnter: to => oldStoreLink(to.params.slug as string, to.query, true) },
    { path: '/orders', component: () => import('./views/CustomerOrders.vue') },
    { path: '/o/:token', component: () => import('./views/OrderView.vue'), props: true },
    // one store post with every comment (docs/FEED_PLAZA_DESIGN.md §6.2)
    { path: '/p/:id', component: () => import('./views/feed/PostDetail.vue'), props: true },
    // the old tab "关注" of 动态 is a channel of its own (docs/FOLLOW_DESIGN.md GS38)
    { path: '/plaza', component: () => import('./views/plaza/PlazaHome.vue'), beforeEnter: to => to.query.tab === 'follow' ? '/plaza/following' : true },
    // 关注, the plaza's first channel, and the lists of following and followers (docs/FOLLOW_DESIGN.md §7, §8)
    { path: '/plaza/following', component: () => import('./views/plaza/FollowingHome.vue') },
    { path: '/plaza/following/list', component: () => import('./views/plaza/FollowList.vue') },
    { path: '/u/:handle/follows', component: () => import('./views/plaza/FollowList.vue'), props: true },
    // a city's plaza (docs/SEO_DESIGN.md §8.7)
    { path: '/plaza/:cc([a-z]{2})/:city', component: () => import('./views/plaza/PlazaHome.vue'), props: true },
    { path: '/plaza/write', component: () => import('./views/plaza/PlazaCompose.vue') },
    { path: '/plaza/edit/:id', component: () => import('./views/plaza/PlazaCompose.vue'), props: true },
    { path: '/u/:handle', component: () => import('./views/plaza/PersonPage.vue'), props: true },
    // the news, one of the plaza's channels (docs/NEWS_DESIGN.md §5)
    { path: '/news', component: () => import('./views/news/NewsHome.vue') },
    { path: '/news/:id(\\d+)', component: () => import('./views/news/NewsArticle.vue'), props: true },
    { path: '/news/preview/:token([A-Za-z0-9_-]{8,64})', component: () => import('./views/news/NewsArticle.vue'), props: true },
    { path: '/news/author/:slug', component: () => import('./views/news/NewsAuthor.vue'), props: true },
    { path: '/news/:which(about|policy)', component: () => import('./views/news/NewsAbout.vue'), props: true },
    { path: '/news/topic/:topic', component: () => import('./views/news/NewsList.vue'), props: true },
    { path: '/news/:place(china|world|[a-z]{2})/:sub([a-z0-9-]+)?', component: () => import('./views/news/NewsList.vue'), props: true },
    { path: '/me/news', component: () => import('./views/news/MyNews.vue') },
    // 汇率 (docs/EXCHANGE_RATE_DESIGN.md §6): only shown, nothing to buy or change
    { path: '/rates', component: () => import('./views/rates/RatesView.vue') },
    { path: '/rates/about', component: () => import('./views/rates/RatesAbout.vue') },
    // 关于运营号 (docs/OPS_API_DESIGN.md YY13)
    { path: '/about/ops-accounts', component: () => import('./views/ops/OpsAbout.vue') },
    { path: '/about/ops-accounts/takedown', component: () => import('./views/ops/OpsTakedown.vue') },
    { path: '/rates/:pair([a-zA-Z]{3}-[a-zA-Z]{3})', component: () => import('./views/rates/RatesView.vue'), props: true },
    // what a friend asked to pay an order sees (docs/PAY_FOR_ME_DESIGN.md §6)
    { path: '/pay/:code', component: () => import('./views/payfor/PayPage.vue'), props: true },
    { path: '/o/:token/append', component: () => import('./views/AddonCheckout.vue'), props: true },
    // the owner's preview of a look for the table's QR menu or tablet (docs/STORE_THEME_DESIGN.md §7.2)
    { path: '/t/preview/:slug', component: () => import('./views/TableShell.vue'),
      props: r => ({ previewSlug: String(r.params.slug), previewChannel: r.query.channel === 'ipad' ? 'ipad' : 'qr' }) },
    { path: '/t/:code', component: () => import('./views/TableShell.vue'), props: true },
    { path: '/screen', component: () => import('./views/queue/ScreenView.vue') },
    { path: '/q/t/:token', component: () => import('./views/queue/GuestTicket.vue'), props: true },
    { path: '/q/:slug', component: () => import('./views/queue/GuestTake.vue'), props: true },
    { path: '/ipad', component: () => import('./views/TableShell.vue') },
    { path: '/login', component: () => import('./views/LoginView.vue') },
    { path: '/login/forgot', component: () => import('./views/LoginForgot.vue') },
    // opening a store yourself (docs/MERCHANT_SIGNUP_DESIGN.md §5)
    { path: '/signup', component: () => import('./views/signup/SignupView.vue') },
    { path: '/login/pick', component: () => import('./views/LoginPick.vue'), meta: { staff: true } },
    { path: '/admin/login', component: () => import('./views/admin/AdminLogin.vue') },
    // the open API's developers' page (docs/OPEN_API_DESIGN.md §6.9), open to anyone
    { path: '/developers', component: () => import('./views/developers/DevelopersView.vue') },
    { path: '/account/login', component: () => import('./views/AccountLogin.vue') },
    { path: '/me', component: () => import('./views/me/MeHome.vue') },
    { path: '/me/profile', component: () => import('./views/me/MeProfile.vue') },
    { path: '/me/wallet/:account(balance|bonus)', component: () => import('./views/me/MeWallet.vue'), props: true },
    { path: '/me/store-credit/:bid?', component: () => import('./views/me/MeStoreCredit.vue'), props: true },
    { path: '/me/coupons', component: () => import('./views/me/MeOffers.vue') },
    // 寄快递: choosing a forwarder for a country (docs/PARCEL_DESIGN.md §4.1)
    // 到店服务: the stores that take bookings (docs/MALL_LISTS_DESIGN.md)
    { path: '/services', component: () => import('./views/mall/ServicesView.vue') },
    { path: '/ship/:cc([a-z]{2})?', component: () => import('./views/parcel/ShipView.vue'), props: true },
    // 我的集运 (docs/PARCEL_DESIGN.md §4.3–§4.6)
    { path: '/me/parcels', component: () => import('./views/parcel/MyParcelsView.vue') },
    { path: '/me/parcels/:slug', component: () => import('./views/parcel/ParcelStoreView.vue'), props: true },
    { path: '/me/addresses', component: () => import('./views/me/MeAddresses.vue') },
    { path: '/me/favorites', component: () => import('./views/me/MeFavorites.vue') },
    { path: '/me/memories', component: () => import('./views/me/MeMemories.vue') },
    // the cards stores keep about the customer, their pets and cars (资料卡, docs/SERVICE_DESIGN.md §5.8)
    { path: '/me/cards', component: () => import('./views/me/MeCards.vue') },
    { path: '/me/support', component: () => import('./views/me/MeSupport.vue') },
    { path: '/me/reviews', component: () => import('./views/me/MeReviews.vue') },
    // the messages (docs/IM_UX_DESIGN.md §5): every conversation in one list,
    // the notices one row of it. On an iPad or a computer the conversations
    // open on the right of the inbox (§5.10); their addresses stay as they were.
    {
      path: '/messages', component: () => import('./views/im/MessagesLayout.vue'),
      children: [
        { path: '', component: () => import('./views/im/InboxView.vue'), meta: { inbox: true } },
        { path: 'notices', component: () => import('./views/im/NoticesView.vue') },
        // a contact's card beside the list of contacts (docs/CONTACTS_DESIGN.md §4)
        { path: 'contacts/:handle', component: () => import('./views/im/ContactPage.vue'), props: true },
        // a conversation's information, and its pictures, links and cards (§6.16)
        { path: 'about/:kind/:id(\\d+)', component: () => import('./views/im/ConvAboutPage.vue'), props: true },
        { path: 'media/:kind/:id(\\d+)', component: () => import('./views/im/ConvMediaPage.vue'), props: true },
        { path: '/me/support/chat', component: () => import('./views/chat/SupportChat.vue') },
        { path: '/chat/rider/:order', component: () => import('./views/chat/RiderChat.vue'), props: r => ({ order: String(r.params.order), side: 'customer' }) },
        { path: '/chat/:slug', component: () => import('./views/chat/ChatView.vue'), props: true },
        // a group customers made (docs/USER_GROUP_DESIGN.md §14.4): making one, its invitation, settings, members and those who ask to come in
        { path: '/groups/new', component: () => import('./views/groups/OwnGroupNew.vue') },
        { path: '/groups/:id(\\d+)/invite', component: () => import('./views/groups/OwnGroupInvite.vue'), props: true },
        { path: '/groups/:id(\\d+)/settings', component: () => import('./views/groups/OwnGroupSettings.vue'), props: true },
        { path: '/groups/:id(\\d+)/members', component: () => import('./views/groups/OwnGroupMembers.vue'), props: true },
        { path: '/groups/:id(\\d+)/requests', component: () => import('./views/groups/OwnGroupRequests.vue'), props: true },
        { path: '/groups/:id(\\d+)/log', component: () => import('./views/groups/OwnGroupLog.vue'), props: true },
        { path: '/groups/:id', component: () => import('./views/groups/GroupChat.vue'), props: true },
        // a group order of a group customers made (docs/USER_GROUP_DESIGN.md §11.2): who added what, and who owes what
        { path: '/group-orders/:id(\\d+)', component: () => import('./views/groups/GroupOrderPage.vue'), props: true },
        // its link and QR, to send or to show (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX3, FX4)
        { path: '/group-orders/:id(\\d+)/invite', component: () => import('./views/groups/GroupOrderInvite.vue'), props: true },
        // a group's home and its own posts (docs/PROFILE_MOMENTS_DESIGN.md §7)
        { path: '/groups/:id(\\d+)/home', component: () => import('./views/groups/GroupHome.vue'), props: true },
        { path: '/me/deals/:id(\\d+)', component: () => import('./views/market/ListingDealPage.vue'), props: true },
        // a private chat with a group mate (docs/USER_GROUP_DESIGN.md §21)
        { path: '/me/chats/:id(\\d+)', component: () => import('./views/groups/MemberChatPage.vue'), props: true },
        // a conversation of a 黄页 entry, 站内咨询 (docs/YELLOW_PAGES_DESIGN.md HY13)
        { path: '/me/yp-chats/:id(\\d+)', component: () => import('./views/yp/YpChatPage.vue'), props: true },
        // a conversation with an account of the platform (docs/OPS_API_DESIGN.md YY51)
        { path: '/me/ops-chats/:id(\\d+)', component: () => import('./views/ops/OpsChatPage.vue'), props: true },
        // one's Telegram bot, its links, and a conversation with someone on Telegram (docs/TELEGRAM_DESIGN.md)
        { path: '/me/telegram', component: () => import('./views/telegram/MeTelegram.vue') },
        { path: '/me/telegram/links', component: () => import('./views/telegram/MeTelegramLinks.vue') },
        { path: '/me/telegram/:id(\\d+)', component: () => import('./views/telegram/TgChatPage.vue'), props: true },
        { path: '/me/jobs/:id(\\d+)', component: () => import('./views/jobs/MyApplicationPage.vue'), props: true },
        // one applicant to a person's job (docs/OPEN_HIRING_DESIGN.md §9)
        { path: '/me/hiring/a/:id(\\d+)', component: () => import('./views/jobs/HiringApplicant.vue'), props: true },
      ],
    },
    { path: '/me/messages', redirect: to => to.query.tab === 'notices' ? '/messages/notices' : '/messages' },
    { path: '/me/community', component: () => import('./views/me/MeCommunity.vue') },
    // 收藏的动态 (docs/PLAZA_RECO_DESIGN.md Q14)
    { path: '/me/saves', component: () => import('./views/me/MeSaves.vue') },
    // 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7)
    { path: '/jobs', component: () => import('./views/jobs/JobsHome.vue') },
    { path: '/jobs/:id(\\d+)', component: () => import('./views/jobs/JobView.vue'), props: true },
    // the cities' pages (docs/SEO_DESIGN.md §8)
    { path: '/jobs/:cc([a-z]{2})/:city/:cat?', component: () => import('./views/jobs/JobsCity.vue'), props: true },
    { path: '/me/jobs', component: () => import('./views/jobs/MyJobs.vue') },
    { path: '/me/jobs/card', component: () => import('./views/jobs/SeekerCardPage.vue') },
    // a person posting jobs (docs/OPEN_HIRING_DESIGN.md §6, §9)
    { path: '/me/hiring', component: () => import('./views/jobs/MyHiring.vue') },
    { path: '/me/hiring/new', component: () => import('./views/jobs/PersonJobPage.vue') },
    { path: '/me/hiring/:id(\\d+)/edit', component: () => import('./views/jobs/PersonJobPage.vue'), props: true },
    // 二手闲置 (docs/SECONDHAND_JOBS_DESIGN.md §6)
    { path: '/market', component: () => import('./views/market/MarketHome.vue') },
    { path: '/market/:cc([a-z]{2})/:city/:cat?', component: () => import('./views/market/MarketCity.vue'), props: true },
    { path: '/market/new', component: () => import('./views/market/ListingForm.vue') },
    { path: '/market/:id(\\d+)', component: () => import('./views/market/ListingView.vue'), props: true },
    { path: '/market/:id(\\d+)/edit', component: () => import('./views/market/ListingForm.vue'), props: true },
    { path: '/me/listings', component: () => import('./views/market/MyListings.vue') },
    // a person's own ads (docs/LISTING_ADS_DESIGN.md §9.2)
    { path: '/me/promote', component: () => import('./views/me/MePromote.vue') },
    { path: '/me/promote/boost', component: () => import('./views/me/PromoteBoost.vue') },
    // 活动召集 (docs/MEETUP_DESIGN.md §7, §14.4): the plaza's channel 活动, a meetup by its code
    { path: '/events', component: () => import('./views/meetups/MeetupsHome.vue') },
    // a city's (HZ68): /events/ph/makati
    { path: '/events/:cc([a-z]{2})/:city', component: () => import('./views/meetups/MeetupsHome.vue'), props: true },
    { path: '/events/new', component: () => import('./views/meetups/MeetupForm.vue') },
    { path: '/events/:code([A-Za-z0-9]{8})', component: () => import('./views/meetups/MeetupPage.vue'), props: true },
    { path: '/events/:code([A-Za-z0-9]{8})/edit', component: () => import('./views/meetups/MeetupForm.vue'), props: true },
    { path: '/events/:code([A-Za-z0-9]{8})/manage', component: () => import('./views/meetups/MeetupManage.vue'), props: true },
    { path: '/me/events', component: () => import('./views/meetups/MyMeetups.vue') },
    // 黄页 (docs/YELLOW_PAGES_DESIGN.md §16.4): the plaza's channel, a city's category (HY63), an entry by its code
    { path: '/directory', component: () => import('./views/yp/YpHome.vue') },
    { path: '/directory/search', component: () => import('./views/yp/YpList.vue'), props: r => ({ cat: one(r.query.cat), q: one(r.query.q), sort: one(r.query.sort) }) },
    { path: '/directory/:cc([a-z]{2})/:city/:cat?', component: () => import('./views/yp/YpList.vue'), props: r => ({ ...r.params, q: one(r.query.q), sort: one(r.query.sort) }) },
    { path: '/directory/new', component: () => import('./views/yp/YpEdit.vue') },
    { path: '/directory/:code([A-Za-z0-9]{8})', component: () => import('./views/yp/YpEntry.vue'), props: true },
    { path: '/directory/:code([A-Za-z0-9]{8})/edit', component: () => import('./views/yp/YpEdit.vue'), props: true },
    { path: '/me/directory', component: () => import('./views/yp/YpMine.vue') },
    // 房屋 (docs/HOMES_DESIGN.md §5–§8): the plaza's channel (租房, 买房), listing one, a home by its code, 我的房源
    { path: '/homes/:tab(sale|biz)?', component: () => import('./views/homes/HomesHome.vue'), props: true },
    // a city's homes, as search engines are given them (docs/HOMES_DESIGN.md §23.9)
    { path: '/homes/:deal(rent|sale|biz)/:cc([a-z]{2})/:city/:beds(studio|1br|2br|3br)?', component: () => import('./views/homes/HomesHome.vue'), props: true },
    { path: '/homes/new', component: () => import('./views/homes/HomeEdit.vue') },
    // 求租求购 (docs/HOMES_DESIGN.md FY41–FY45) and 我的看房 (FY35)
    { path: '/homes/wanted', component: () => import('./views/homes/HomesWanted.vue') },
    { path: '/homes/wanted/new', component: () => import('./views/homes/WantEdit.vue') },
    { path: '/homes/wanted/:code([A-Za-z0-9]{8})', component: () => import('./views/homes/WantPage.vue'), props: true, meta: { fresh: 'path' } },
    { path: '/homes/wanted/:code([A-Za-z0-9]{8})/edit', component: () => import('./views/homes/WantEdit.vue'), props: true },
    { path: '/me/viewings', component: () => import('./views/homes/MyViewings.vue') },
    { path: '/homes/:code([A-Za-z0-9]{8})', component: () => import('./views/homes/HomePage.vue'), props: true, meta: { fresh: 'path' } },
    // a building's page (FY75)
    { path: '/homes/b/:code([A-Za-z0-9]{8})', component: () => import('./views/homes/HomeBuilding.vue'), props: true },
    { path: '/homes/:code([A-Za-z0-9]{8})/edit', component: () => import('./views/homes/HomeEdit.vue'), props: true },
    { path: '/me/homes', component: () => import('./views/homes/HomeMine.vue') },
    // 交资料核验 (docs/HOMES_DESIGN.md FY59, §23.10)
    { path: '/me/homes/:code([A-Za-z0-9]{8})/check', component: () => import('./views/homes/HomeCheck.vue'), props: true },
    { path: '/me/level', component: () => import('./views/me/MyLevel.vue') },
    { path: '/me/level/perks', component: () => import('./views/me/MyLevelPerks.vue') },
    { path: '/me/level/rules', component: () => import('./views/me/MyLevelRules.vue') },
    { path: '/me/privacy', component: () => import('./views/me/MePrivacy.vue') },
    { path: '/me/reco', component: () => import('./views/me/MeReco.vue') },
    { path: '/me/blocks', component: () => import('./views/me/MeBlocks.vue') },
    { path: '/me/rules', component: () => import('./views/me/MeRules.vue') },
    { path: '/me/close', component: () => import('./views/me/MeClose.vue') },
    { path: '/me/message-settings', component: () => import('./views/me/MeMessageSettings.vue') },
    { path: '/me/apply', component: () => import('./views/me/MeApply.vue') },
    { path: '/me/about', component: () => import('./views/me/MeAbout.vue') },
    { path: '/me/feedback', component: () => import('./views/me/MeFeedback.vue') },
    // customer groups (docs/CUSTOMER_GROUP_DESIGN.md §17.4): a code's page, and a group
    { path: '/g/:code', component: () => import('./views/groups/GroupJoin.vue'), props: true },
    // the invitation to a group customers made: what it is, and one button in (docs/USER_GROUP_DESIGN.md §6.2)
    { path: '/j/:code', component: () => import('./views/groups/OwnGroupJoin.vue'), props: true },
    // a group order's link, for anyone who has it (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX5, FX8)
    { path: '/go/:code', component: () => import('./views/groups/GroupOrderLink.vue'), props: true },
    // a store's saved place by its lasting code: the runs there (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ32)
    { path: '/go/p/:code', component: () => import('./views/runs/PlacePage.vue'), props: true },
    // what a bot of ours keeps of who writes to it, and a store's link for them (docs/TELEGRAM_DESIGN.md HT21, §7)
    { path: '/tg/privacy', component: () => import('./views/telegram/TgPrivacy.vue') },
    { path: '/tg/link/:code', component: () => import('./views/telegram/TgLink.vue'), props: true },
    { path: '/me/help', component: () => import('./views/me/MeHelp.vue') },
    {
      path: '/merchant', component: () => import('./views/StaffLayout.vue'), meta: { staff: true },
      children: [
        { path: '', redirect: '/merchant/orders' },
        { path: 'orders', component: () => import('./views/OrdersView.vue') },
        // the opening guide of a new store (docs/MERCHANT_SIGNUP_DESIGN.md §7)
        { path: 'start', component: () => import('./views/start/StartView.vue') },
        // 点单 (ordering): dine-in at the tables, delivery and pickup for customers
        // who send their order. The old /merchant/orders/new is sent on below.
        { path: 'order/dine', component: () => import('./views/DineOrderView.vue') },
        { path: 'order/delivery', component: () => import('./views/ManualOrderView.vue') },
        { path: 'order/platform', component: () => import('./views/PlatformOrderView.vue') },
        { path: 'order/topup', component: () => import('./views/marketing/TopupDesk.vue') },
        { path: 'queue', component: () => import('./views/queue/QueueView.vue') },
        { path: 'orders/new', component: () => import('./views/NotFound.vue') },
        { path: 'progress', component: () => import('./views/ProgressView.vue') },
        // service orders (docs/ORDER_KIND_DESIGN.md §8.2), the booking calendar and the schedule
        { path: 'service-orders', component: () => import('./views/service/ServiceOrdersView.vue') },
        { path: 'booking', component: () => import('./views/service/ServiceCalendar.vue') },
        // the desk: who is next, the rooms, the guests waiting (排钟板, docs/SERVICE_DESIGN.md §5.7)
        { path: 'service-desk', component: () => import('./views/service/ServiceDeskView.vue') },
        { path: 'venues', component: () => import('./views/service/VenueView.vue') },
        { path: 'home-visits', component: () => import('./views/service/HomeVisitsView.vue') },
        // the timetable of classes (课表, docs/SERVICE_DESIGN.md §5.11)
        { path: 'classes', component: () => import('./views/service/ClassesView.vue') },
        // 集运 (docs/PARCEL_DESIGN.md §5)
        { path: 'parcel/desk', component: () => import('./views/parcel/ParcelDeskView.vue') },
        { path: 'parcel/pack', component: () => import('./views/parcel/ParcelOrdersView.vue'), props: { pack: true } },
        { path: 'parcel/orders', component: () => import('./views/parcel/ParcelOrdersView.vue') },
        { path: 'parcel/batches', component: () => import('./views/parcel/ParcelBatchesView.vue') },
        { path: 'parcel/arrivals', component: () => import('./views/parcel/ParcelArrivalsView.vue') },
        { path: 'parcel/setup', component: () => import('./views/parcel/ParcelSetupView.vue') },
        { path: 'parcel/claims', component: () => import('./views/parcel/ParcelClaimsView.vue') },
        { path: 'schedule', component: () => import('./views/service/ServiceSetupView.vue') },
        { path: 'voids', component: () => import('./views/VoidsView.vue') },
        { path: 'members', component: () => import('./views/MembersView.vue') },
        { path: 'addresses', component: () => import('./views/CustomerAddressesView.vue') },
        { path: 'tables', component: () => import('./views/TablesView.vue') },
        { path: 'messages', component: () => import('./views/MessagesView.vue') },
        { path: 'telegram', component: () => import('./views/telegram/TgStore.vue') },
        { path: 'groups', component: () => import('./views/groups/GroupDesk.vue') },
        // the perks a group gets, and the calendar of what is sent when with the groups' numbers (§9.5, §9.6, §10)
        { path: 'groups/perks', component: () => import('./views/groups/GroupPerks.vue') },
        { path: 'groups/plan', component: () => import('./views/groups/GroupPlan.vue') },
        { path: 'rider-chats', component: () => import('./views/RiderChatsView.vue') },
        { path: 'assistant', component: () => import('./views/AssistantSettings.vue') },
        { path: 'support', component: () => import('./views/SupportDesk.vue') },
        { path: 'menu', component: () => import('./views/MenuView.vue') },
        { path: 'templates', component: () => import('./views/TemplatesView.vue') },
        // designing one channel's look (docs/STORE_THEME_DESIGN.md §7.3); ?brand= one of the store's brands
        { path: 'templates/edit/:channel(delivery|qr|ipad)', component: () => import('./views/themes/ThemeEditor.vue'), meta: { fresh: 'brand' }, props: true },
        { path: 'templates/market/:theme([a-z][a-z0-9_]{1,30})', component: () => import('./views/themes/ThemeDetail.vue'), meta: { fresh: 'brand' }, props: true },
        { path: 'media', component: () => import('./views/MediaView.vue') },
        { path: 'site-link', component: () => import('./views/SiteLinkView.vue') },
        { path: 'brands', component: () => import('./views/brands/BrandsView.vue') },
        { path: 'brand-menu/:id', component: () => import('./views/brands/BrandMenuView.vue') },
        { path: 'promos', component: () => import('./views/PromosView.vue') },
        { path: 'item-promos', component: () => import('./views/PromosView.vue'), props: { items: true } },
        // 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §5, §14.4): the list and one run, starting one, changing one
        { path: 'group-runs', component: () => import('./views/runs/GroupRunsView.vue') },
        { path: 'group-runs/new', component: () => import('./views/runs/GroupRunForm.vue') },
        { path: 'group-runs/:id(\\d+)/edit', component: () => import('./views/runs/GroupRunForm.vue'), props: true },
        { path: 'group-runs/places', component: () => import('./views/runs/GroupRunCodes.vue') },
        // the store's posts (docs/FEED_PLAZA_DESIGN.md §5)
        { path: 'posts', component: () => import('./views/PostsView.vue') },
        // how fast this phone makes a video (docs/PLAZA_VIDEO_DESIGN.md §16)
        { path: 'video-test', component: () => import('./views/VideoTestView.vue') },
        { path: 'card-sends', component: () => import('./views/CardSendsView.vue') },
        // the store's meetups (docs/MEETUP_DESIGN.md §9)
        { path: 'meetups', component: () => import('./views/meetups/StoreMeetupsView.vue') },
        // 市场营销 → 黄页 (docs/YELLOW_PAGES_DESIGN.md §11)
        { path: 'yp', component: () => import('./views/yp/StoreYpView.vue') },
        // 房源 (docs/HOMES_DESIGN.md §11): the same form as a customer's, with the store's
        { path: 'homes', component: () => import('./views/homes/store/StoreHomes.vue') },
        { path: 'homes/new', component: () => import('./views/homes/HomeEdit.vue'), props: r => ({ bid: session.branchId ?? 0, copy: typeof r.query.copy === 'string' ? r.query.copy : undefined }) },
        { path: 'homes/:code([A-Za-z0-9]{8})/edit', component: () => import('./views/homes/HomeEdit.vue'), props: r => ({ code: r.params.code, bid: session.branchId ?? 0 }) },
        { path: 'homes/:code([A-Za-z0-9]{8})/check', component: () => import('./views/homes/HomeCheck.vue'), props: r => ({ code: r.params.code, bid: session.branchId ?? 0 }) },
        { path: 'homes/talks', component: () => import('./views/homes/store/StoreHomeTalks.vue') },
        { path: 'homes/viewings', component: () => import('./views/homes/store/StoreHomeViewings.vue') },
        { path: 'homes/stats', component: () => import('./views/homes/store/StoreHomeStats.vue') },
        { path: 'meetups/new', component: () => import('./views/meetups/StoreMeetupForm.vue') },
        { path: 'meetups/:id(\\d+)', component: () => import('./views/meetups/StoreMeetupManage.vue'), props: true },
        { path: 'meetups/:id(\\d+)/edit', component: () => import('./views/meetups/StoreMeetupForm.vue'), props: true },
        { path: 'marketing', component: () => import('./views/marketing/MarketingView.vue') },
        { path: 'packs', component: () => import('./views/marketing/PacksView.vue') },
        // 竞价推广 (docs/MALL_ADS_DESIGN.md §10): its 推广金 first
        { path: 'tg', component: () => import('./views/TgView.vue') },
        { path: 'commission', component: () => import('./views/CommissionView.vue') },
        { path: 'cash', component: () => import('./views/CashView.vue') },
        { path: 'bills', component: () => import('./views/BillsView.vue') },
        { path: 'fees', component: () => import('./views/FeesView.vue') },
        { path: 'reconcile', component: () => import('./views/ReconcileView.vue') },
        { path: 'stats', component: () => import('./views/StatsView.vue') },
        { path: 'shifts', component: () => import('./views/ShiftReportView.vue') },
        { path: 'credit', component: () => import('./views/CreditView.vue') },
        { path: 'delivery-map', component: () => import('./views/DeliveryMapView.vue') },
        { path: 'staff', component: () => import('./views/StaffView.vue') },
        { path: 'staff/roles', component: () => import('./views/staff/RolePermsView.vue') },
        { path: 'staff/attendance', component: () => import('./views/staff/AttendanceView.vue') },
        { path: 'staff/kitchen', component: () => import('./views/staff/KitchenReportView.vue') },
        { path: 'staff/riders', component: () => import('./views/staff/RiderReportView.vue') },
        { path: 'staff/trips/:id', component: () => import('./views/staff/TripView.vue') },
        // hiring for the store (docs/SECONDHAND_JOBS_DESIGN.md §7.2, §7.5)
        { path: 'hiring', component: () => import('./views/hiring/HiringView.vue') },
        // training manuals (docs/TRAINING_DESIGN.md §6, §8.4)
        { path: 'training', component: () => import('./views/training/TrainingView.vue') },
        // fresh: a page of its own for every address (a copy opened from the
        // editor, the next try of an exam) (review 5b80f72 F09a-1, F09a-5)
        { path: 'training/edit/:id(\\d+)', component: () => import('./views/training/ManualEditor.vue'), meta: { fresh: 'path' }, props: r => ({ id: Number(r.params.id) }) },
        { path: 'training/preview/:id(\\d+)', component: () => import('./views/training/ManualReader.vue'),
          props: r => ({ id: Number(r.params.id), mode: 'preview', backTo: '/merchant/training', version: Number(r.query.version) || 0 }) },
        { path: 'training/read/:id(\\d+)', component: () => import('./views/training/ManualReader.vue'),
          props: r => ({ id: Number(r.params.id), mode: 'office', backTo: '/merchant/training?tab=mine' }) },
        // practice (docs/TRAINING_EXAM_DESIGN.md §6)
        { path: 'training/practice', component: () => import('./views/training/QuestionRun.vue'),
          props: r => ({ mode: String(r.query.mode || 'order'), chapter: r.query.chapter ? String(r.query.chapter) : undefined, place: 'office', backTo: '/merchant/training?tab=mine' }) },
        // exams (docs/TRAINING_EXAM_DESIGN.md §7)
        { path: 'training/exams/new', component: () => import('./views/training/ExamEditor.vue'), props: { id: 0 } },
        { path: 'training/exams/:id(\\d+)', component: () => import('./views/training/ExamEditor.vue'), props: r => ({ id: Number(r.params.id) }) },
        { path: 'training/exam/:id(\\d+)', component: () => import('./views/training/ExamRun.vue'), meta: { fresh: 'path' },
          props: r => ({ exam: Number(r.params.id), place: 'office', backTo: '/merchant/training?tab=mine' }) },
        { path: 'training/exam-try/:id(\\d+)', component: () => import('./views/training/ExamRun.vue'), meta: { fresh: 'path' },
          props: r => ({ tryId: Number(r.params.id), place: 'office', backTo: '/merchant/training?tab=mine' }) },
        { path: 'training/mock', component: () => import('./views/training/ExamRun.vue'), meta: { fresh: 'full' },
          props: r => ({ mock: Number(r.query.exam || 0), place: 'office', backTo: '/merchant/training?tab=mine' }) },
        // daily checklists (docs/CHECKLIST_DESIGN.md §9)
        { path: 'checklists', component: () => import('./views/checklist/ChecklistView.vue') },
        // the store's stock (docs/INVENTORY_DESIGN.md §5)
        { path: 'stock', component: () => import('./views/stock/StockView.vue'), props: { tab: 'home' } },
        { path: 'stock/:tab(receive|buy|count|waste|make|transfer|templates|moves|report|settings|offsale)', component: () => import('./views/stock/StockView.vue'), props: true },
        // staff requests (docs/STAFF_REQUEST_DESIGN.md §10)
        { path: 'requests', component: () => import('./views/request/RequestView.vue') },
        // the rota (docs/STAFF_REQUEST_DESIGN.md §6.2)
        { path: 'rota', component: () => import('./views/rota/RotaView.vue') },
        { path: 'riders', component: () => import('./views/RidersView.vue') },
        // the dispatch desk (docs/DISPATCH_DESIGN.md)
        { path: 'dispatch', component: () => import('./views/DispatchView.vue') },
        { path: 'settings', component: () => import('./views/SettingsView.vue') },
        // 设置 → 开放接口 (docs/OPEN_API_DESIGN.md §5.2, §9.6)
        { path: 'open-api', component: () => import('./views/openapi/OpenApiView.vue') },
        { path: 'membership', component: () => import('./views/MembershipView.vue') },
        // 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §5)
        { path: 'features', component: () => import('./views/features/FeaturesView.vue') },
      ],
    },
    // the kitchen screen takes the whole screen, without the workbench's menu (docs/KITCHEN_SCREEN_DESIGN.md §4.2)
    { path: '/kitchen', component: () => import('./views/kitchen/KitchenScreen.vue'), meta: { staff: true } },
    { path: '/work', component: () => import('./views/WorkView.vue'), meta: { staff: true } },
    // the warehouse's and the pickup point's pages on the workbench (docs/PARCEL_DESIGN.md §5.9)
    { path: '/work/parcel/:page(desk|pack|batches|arrivals)', component: () => import('./views/parcel/WorkParcel.vue'), meta: { staff: true }, props: true },
    { path: '/work/training/:id(\\d+)', component: () => import('./views/training/ManualReader.vue'), meta: { staff: true },
      props: r => ({ id: Number(r.params.id), mode: 'work', backTo: '/work?tab=learn' }) },
    { path: '/work/practice', component: () => import('./views/training/QuestionRun.vue'), meta: { staff: true },
      props: r => ({ mode: String(r.query.mode || 'order'), chapter: r.query.chapter ? String(r.query.chapter) : undefined, place: 'work', backTo: '/work?tab=learn' }) },
    { path: '/work/exam/:id(\\d+)', component: () => import('./views/training/ExamRun.vue'), meta: { staff: true, fresh: 'path' },
      props: r => ({ exam: Number(r.params.id), place: 'work', backTo: '/work?tab=learn&seg=exam' }) },
    { path: '/work/exam-try/:id(\\d+)', component: () => import('./views/training/ExamRun.vue'), meta: { staff: true, fresh: 'path' },
      props: r => ({ tryId: Number(r.params.id), place: 'work', backTo: '/work?tab=learn&seg=exam' }) },
    // a mock exam (docs/TRAINING_EXAM_DESIGN.md §6.5): ?exam=, none for the whole bank
    { path: '/work/mock', component: () => import('./views/training/ExamRun.vue'), meta: { staff: true, fresh: 'full' },
      props: r => ({ mock: Number(r.query.exam || 0), place: 'work', backTo: '/work?tab=learn&seg=practice' }) },
    { path: '/work/chat/:order', component: () => import('./views/chat/RiderChat.vue'), meta: { staff: true }, props: r => ({ order: String(r.params.order), side: 'rider' }) },
    { path: '/rider', redirect: '/work' },
    {
      path: '/admin', component: () => import('./views/admin/AdminLayout.vue'), meta: { staff: true },
      children: [
        { path: '', redirect: '/admin/dashboard' },
        { path: 'dashboard', component: () => import('./views/admin/AdminDashboard.vue'), meta: { title: 'ad.dashboard' } },
        { path: 'api', component: () => import('./views/admin/AdminApi.vue'), meta: { title: 'ad.api' } },
        // 开放平台 (docs/OPEN_API_DESIGN.md §9.1)
        { path: 'open-api', component: () => import('./views/admin/AdminOpenApi.vue'), meta: { title: 'ad.oa.nav' } },
        { path: 'open-partners', component: () => import('./views/admin/AdminOpenPartners.vue'), meta: { title: 'ad.op.nav' } },
        { path: 'open-limits', component: () => import('./views/admin/AdminOpenLimits.vue'), meta: { title: 'ad.ol.nav' } },
        { path: 'ops-keys', component: () => import('./views/admin/AdminOpsKeys.vue'), meta: { title: 'ad.ops.keys_nav' } },
        { path: 'merchants', component: () => import('./views/admin/AdminMerchants.vue'), meta: { title: 'ad.merchants' } },
        { path: 'merchants/:id', component: () => import('./views/admin/AdminMerchantDetail.vue'), props: true, meta: { title: 'ad.merchants' } },
        { path: 'stickers', component: () => import('./views/admin/AdminStickers.vue'), meta: { title: 'ad.stk.nav' } },
        { path: 'memberships', component: () => import('./views/admin/AdminMemberships.vue'), meta: { title: 'ad.mbs.nav' } },
        { path: 'training', component: () => import('./views/admin/AdminTraining.vue'), meta: { title: 'ad.trn.nav' } },
        { path: 'items', component: () => import('./views/admin/AdminItems.vue'), meta: { title: 'ad.items' } },
        { path: 'customers', component: () => import('./views/admin/AdminCustomers.vue'), meta: { title: 'ad.customers' } },
        { path: 'levels', component: () => import('./views/admin/levels/AdminLevels.vue'), meta: { title: 'ad.lv.nav' } },
        { path: 'members', component: () => import('./views/admin/AdminMembers.vue'), meta: { title: 'ad.members' } },
        { path: 'addresses', component: () => import('./views/admin/AdminAddresses.vue'), meta: { title: 'ad.addresses' } },
        { path: 'delivery-addresses', component: () => import('./views/admin/AdminDeliveryAddresses.vue'), meta: { title: 'ad.delivery' } },
        { path: 'mall', component: () => import('./views/admin/AdminMall.vue'), meta: { title: 'ad.mall' } },
        { path: 'ratings', component: () => import('./views/admin/AdminRatings.vue'), meta: { title: 'ad.rt.nav' } },
        { path: 'coupons', component: () => import('./views/admin/AdminCoupons.vue'), meta: { title: 'ad.coupons' } },
        { path: 'bills', component: () => import('./views/admin/AdminBills.vue'), meta: { title: 'bl.nav' } },
        { path: 'domains', component: () => import('./views/admin/AdminDomains.vue'), meta: { title: 'ad.dom.nav' } },
        { path: 'platforms', component: () => import('./views/admin/AdminPlatforms.vue'), meta: { title: 'ad.pf.nav' } },
        { path: 'pay-methods', component: () => import('./views/admin/AdminPayMethods.vue'), meta: { title: 'ad.pay' } },
        { path: 'licences', component: () => import('./views/admin/AdminLicences.vue'), meta: { title: 'ad.lc.nav' } },
        { path: 'parcel-rules', component: () => import('./views/admin/AdminParcelRules.vue'), meta: { title: 'ad.jy.nav' } },
        { path: 'parcel-watch', component: () => import('./views/admin/AdminParcelWatch.vue'), meta: { title: 'ad.jw.nav' } },
        { path: 'home-visits', component: () => import('./views/admin/AdminHomeVisits.vue'), meta: { title: 'ad.hv.nav' } },
        { path: 'stored', component: () => import('./views/admin/AdminStored.vue'), meta: { title: 'ad.sv.nav' } },
        { path: 'fees', component: () => import('./views/admin/AdminFees.vue'), meta: { title: 'ad.fee.nav' } },
        { path: 'tg', component: () => import('./views/admin/AdminTg.vue'), meta: { title: 'ad.tg.nav' } },
        { path: 'tg-ads', component: () => import('./views/admin/AdminTgAds.vue'), meta: { title: 'ad.tga.nav' } },
        { path: 'tgc', component: () => import('./views/admin/AdminTgc.vue'), meta: { title: 'ad.tgc.nav' } },
        { path: 'ledger', component: () => import('./views/admin/AdminLedger.vue'), meta: { title: 'wl.title' } },
        { path: 'support', component: () => import('./views/admin/AdminSupport.vue'), meta: { title: 'ad.support' } },
        { path: 'chats', component: () => import('./views/admin/AdminChats.vue'), meta: { title: 'ad.chats' } },
        { path: 'rider-chats', component: () => import('./views/admin/AdminRiderChats.vue'), meta: { title: 'ad.chats' } },
        { path: 'card-sends', component: () => import('./views/admin/AdminCardSends.vue'), meta: { title: 'ad.cs.nav' } },
        { path: 'telegram', component: () => import('./views/admin/AdminTelegram.vue'), meta: { title: 'ad.tele.nav' } },
        // the community under store posts (docs/FEED_PLAZA_DESIGN.md §11)
        { path: 'community', component: () => import('./views/admin/community/CommunityQueue.vue'), meta: { title: 'cy.queue' } },
        { path: 'community/people', component: () => import('./views/admin/community/CommunityPeople.vue'), meta: { title: 'cy.people' } },
        { path: 'community/groups', component: () => import('./views/admin/community/CommunityGroups.vue'), meta: { title: 'ad.grp.nav' } },
        // the groups customers made (docs/USER_GROUP_DESIGN.md §10)
        { path: 'community/own-groups', component: () => import('./views/admin/community/CommunityOwnGroups.vue'), meta: { title: 'ad.ug.nav' } },
        { path: 'community/meetups', component: () => import('./views/admin/community/CommunityMeetups.vue'), meta: { title: 'ad.hz.nav' } },
        { path: 'community/yp', component: () => import('./views/admin/community/CommunityYp.vue'), meta: { title: 'ad.yp.nav' } },
        { path: 'community/cold-start', component: () => import('./views/admin/community/CommunityColdStart.vue'), meta: { title: 'ad.ops.cold_nav' } },
        { path: 'community/homes', component: () => import('./views/admin/community/CommunityHomes.vue'), meta: { title: 'ad.fy.nav' } },
        { path: 'community/appeals', component: () => import('./views/admin/community/CommunityAppeals.vue'), meta: { title: 'cy.appeals' } },
        { path: 'community/words', component: () => import('./views/admin/community/CommunityWords.vue'), meta: { title: 'cy.words' } },
        { path: 'community/settings', component: () => import('./views/admin/community/CommunitySettings.vue'), meta: { title: 'cy.settings' } },
        // the two channels of the mall (docs/SECONDHAND_JOBS_DESIGN.md §12)
        // the news desk (docs/NEWS_DESIGN.md §6): a news editor sees only these
        { path: 'news', component: () => import('./views/admin/news/NewsDesk.vue'), meta: { title: 'ad.nw.nav', news: true } },
        { path: 'news/new', component: () => import('./views/admin/news/NewsEdit.vue'), meta: { title: 'ad.nw.write', news: true, compactNav: true } },
        { path: 'news/:id(\\d+)', component: () => import('./views/admin/news/NewsEdit.vue'), props: true, meta: { title: 'ad.nw.edit', news: true, compactNav: true } },
        { path: 'news/sources', component: () => import('./views/admin/news/NewsSources.vue'), meta: { title: 'ad.nw.sources', news: true } },
        { path: 'news/sections', component: () => import('./views/admin/news/NewsSections.vue'), meta: { title: 'ad.nw.sections', news: true } },
        { path: 'news/inbox', component: () => import('./views/admin/news/NewsInbox.vue'), meta: { title: 'ad.nw.inbox', news: true } },
        { path: 'news/topics', component: () => import('./views/admin/news/NewsTopics.vue'), meta: { title: 'ad.nw.topics', news: true } },
        { path: 'news/style', component: () => import('./views/admin/news/NewsStyle.vue'), meta: { title: 'ad.nw.style', news: true } },
        { path: 'news/complaints', component: () => import('./views/admin/news/NewsComplaints.vue'), meta: { title: 'ad.nw.complaints', news: true } },
        { path: 'news/stats', component: () => import('./views/admin/news/NewsStats.vue'), meta: { title: 'ad.nw.stats', news: true } },
        { path: 'news/editors', component: () => import('./views/admin/news/NewsEditors.vue'), meta: { title: 'ad.nw.editors' } },
        { path: 'channels', component: () => import('./views/admin/channels/AdminChannels.vue'), meta: { title: 'ad.ch.nav' } },
        { path: 'hire-stores', component: () => import('./views/admin/channels/AdminHireStores.vue'), meta: { title: 'ad.hs.nav' } },
        { path: 'community/plazas', component: () => import('./views/admin/community/CommunityPlazas.vue'), meta: { title: 'cy.plazas' } },
        { path: 'community/overview', component: () => import('./views/admin/community/CommunityOverview.vue'), meta: { title: 'cy.overview' } },
        // the posts' heat (docs/PLAZA_HEAT_DESIGN.md §9)
        { path: 'community/videos', component: () => import('./views/admin/community/CommunityVideos.vue'), meta: { title: 'cy.vd' } },
        { path: 'community/heat', component: () => import('./views/admin/community/CommunityHeat.vue'), meta: { title: 'cy.heat' } },
        // following: what looks made up, the rules, the numbers (docs/FOLLOW_DESIGN.md §15)
        { path: 'community/follows', component: () => import('./views/admin/community/CommunityFollows.vue'), meta: { title: 'ad.fo.nav' } },
        { path: 'worker', component: () => import('./views/admin/AdminWorker.vue'), meta: { title: 'ad.worker' } },
        { path: 'slow-queries', component: () => import('./views/admin/AdminSlowQueries.vue'), meta: { title: 'ad.sq.nav' } },
        { path: 'settings', component: () => import('./views/admin/AdminSettings.vue'), meta: { title: 'ad.settings' } },
        { path: 'ai-relays', component: () => import('./views/admin/AdminAIRelays.vue'), meta: { title: 'ad.ai_relays' } },
        { path: 'ai-usage', component: () => import('./views/admin/AdminAIUsage.vue'), meta: { title: 'ad.ai_usage' } },
        { path: 'address-paste', component: () => import('./views/admin/AdminAddressPaste.vue'), meta: { title: 'ad.paste.nav' } },
        // 汇率 (docs/EXCHANGE_RATE_DESIGN.md §10)
        { path: 'rates', component: () => import('./views/admin/AdminRates.vue'), meta: { title: 'ad.fx.nav' } },
        { path: 'themes', component: () => import('./views/admin/AdminThemes.vue'), meta: { title: 'ad.th.nav' } },
        { path: 'themes/:key', component: () => import('./views/admin/AdminThemeDetail.vue'), meta: { title: 'ad.th.nav' } },
        { path: 'checklist-templates', component: () => import('./views/admin/AdminChecklistTemplates.vue'), meta: { title: 'ad.ckt.nav' } },
        { path: 'discipline', component: () => import('./views/admin/AdminDiscipline.vue'), meta: { title: 'ad.jg.nav' } },
        { path: 'stock-templates', component: () => import('./views/admin/AdminStockTemplates.vue'), meta: { title: 'ad.kc.nav' } },
        { path: 'assistant', component: () => import('./views/admin/AdminAssistant.vue'), meta: { title: 'ad.assistant' } },
        // the helper's page (docs/HELPER_DESIGN.md §13)
        { path: 'helper', component: () => import('./views/admin/AdminHelper.vue'), meta: { title: 'ad.fh.nav' } },
        { path: 'storage', component: () => import('./views/admin/AdminStorage.vue'), meta: { title: 'ad.storage' } },
        { path: 'seo', component: () => import('./views/admin/AdminSEO.vue'), meta: { title: 'ad.seo.nav' } },
        { path: 'i18n', component: () => import('./views/admin/AdminI18n.vue'), meta: { title: 'ad.i18n.nav' } },
        { path: 'audit', component: () => import('./views/admin/AdminAudit.vue'), meta: { title: 'ad.audit' } },
        { path: 'view-logs', component: () => import('./views/admin/AdminViewLogs.vue'), meta: { title: 'ad.views' } },
        { path: 'orders', component: () => import('./views/admin/AdminOrders.vue'), meta: { title: 'ad.ord.nav' } },
      ],
    },
    // the head office of a chain (docs/CHAIN_DESIGN.md §5.3)
    {
      path: '/hq', component: () => import('./views/hq/HqLayout.vue'), meta: { staff: true, hq: true },
      children: [
        { path: '', component: () => import('./views/hq/HqHome.vue') },
        { path: 'stores', component: () => import('./views/hq/HqStores.vue') },
        { path: 'roles', component: () => import('./views/hq/HqRoles.vue') },
        { path: 'people', component: () => import('./views/hq/HqPeople.vue') },
        { path: 'perms', component: () => import('./views/hq/HqPerms.vue') },
        { path: 'finance', component: () => import('./views/hq/HqFinance.vue') },
        { path: 'fees', component: () => import('./views/hq/HqFees.vue') },
        { path: 'tg', component: () => import('./views/hq/HqTg.vue') },
        { path: 'sales', component: () => import('./views/hq/HqSales.vue') },
        { path: 'interstore', component: () => import('./views/hq/HqInterstore.vue') },
        { path: 'settings', component: () => import('./views/hq/HqSettings.vue') },
        { path: 'brands', component: () => import('./views/hq/HqBrands.vue') },
        { path: 'brands/:id/menu', component: () => import('./views/hq/HqBrandMenu.vue') },
        { path: 'members', component: () => import('./views/hq/HqMembers.vue') },
        { path: 'promos', component: () => import('./views/hq/HqPromos.vue') },
        { path: 'coupons', component: () => import('./views/hq/HqCoupons.vue') },
        { path: 'stored', component: () => import('./views/hq/HqStored.vue') },
        { path: 'wallet', component: () => import('./views/hq/HqWallet.vue') },
        { path: 'items', component: () => import('./views/hq/HqItems.vue') },
        { path: 'items/:id', component: () => import('./views/hq/HqItemEdit.vue') },
        { path: 'plans', component: () => import('./views/hq/HqPlans.vue') },
        { path: 'templates', component: () => import('./views/hq/HqTemplates.vue') },
        { path: 'publishes', component: () => import('./views/hq/HqPublishes.vue') },
      ],
    },
    { path: '/ticket/:id', component: () => import('./views/TicketView.vue'), props: true, meta: { staff: true } },
    { path: '/run-print/:id(\\d+)', component: () => import('./views/runs/RunPrint.vue'), props: true, meta: { staff: true } },
    { path: '/:rest(.*)*', component: () => import('./views/NotFound.vue') },
  ],
})

// The store's back office needs a back-office sign-in: a workbench sign-in
// goes to the page that asks for the password again (docs/STAFF_ACCESS_DESIGN.md
// §5.4), and someone without a back-office role goes to the workbench. The
// kitchen screen and the printed ticket belong to the workbench too.
const officePage = (p: string) => /^\/(merchant|hq)(\/|$)/.test(p)

router.beforeEach(async to => {
  const own = ownSiteRedirect(to.path)
  if (own && own !== to.path) return own
  const scope = scopeFor(to.path)
  if (to.meta.staff || to.path === '/login' || to.path === '/admin/login') useScope(scope)
  if (to.path === '/admin/login') {
    const u = await loadSession()
    return u?.entry === 'admin' ? '/admin' : true
  }
  if (to.meta.staff) {
    const u = await loadSession()
    if (scope === 'admin') {
      // a news editor signs in here too, and sees the news only (docs/NEWS_DESIGN.md §6.10)
      if (!u?.is_platform_admin && u?.entry === 'admin' && u.news_editor) return to.meta.news ? true : '/admin/news'
      if (!u?.is_platform_admin) return { path: '/admin/login', query: { next: to.fullPath } }
      return true
    }
    if (!u) return { path: '/login', query: { next: to.fullPath } }
    if (officePage(to.path)) {
      if (!officeRoles(u).length && !hqRoles(u).length) return '/work'
      if (u.entry === 'work') return { path: '/login/pick', query: { next: to.fullPath } }
      // the head office of a merchant with two or more stores (Q2)
      if (to.meta.hq && !hqRoles(u).length) return homeFor(u)
      if (to.path.startsWith('/merchant') && !officeRoles(u).length) return '/hq'
    }
    if (to.path === '/merchant/orders/new') return oldOrderPage(to.query)
  }
  if (to.path === '/login') {
    const u = await loadSession()
    if (u) return homeFor(u)
  }
  return true
})

// "Order for a customer" used to be one page with a delivery | dine-in switch
// at /merchant/orders/new. Old links and bookmarks go to the page they meant:
// ?mode=dine or ?table= to dine-in, ?append= to delivery, otherwise the one this
// device last used, and someone who may use only one of them gets that one.
function oldOrderPage(q: LocationQuery) {
  const dine = { path: '/merchant/order/dine', query: { ...q, mode: undefined } }
  const delivery = { path: '/merchant/order/delivery', query: { ...q, mode: undefined } }
  if (!can('order.manual')) return dine
  if (!can('table.use') || q.append || q.mode === 'delivery') return delivery
  if (q.mode === 'dine' || q.table) return dine
  try { return localStorage.getItem('mo-mode') === 'dine' ? dine : delivery } catch { return delivery }
}

// The platform back office and the developers' page are in Chinese or
// English only (see i18n.ts).
router.afterEach(to => { adminScope.value = to.path === '/admin' || to.path.startsWith('/admin/') || to.path === '/developers' })
// a page left for another: a store's page opened from here on did not start with the tab (themes/stats.ts)
router.afterEach((to, from) => { if (from.matched.length && to.path !== from.path) movedInApp() })
// what each page tells search engines
watchPages(router)

async function oldStoreLink(slug: string, query: LocationQuery, checkout: boolean) {
  if (ownSite()) return { path: slug === ownSlug() && checkout ? '/checkout' : '/', query }
  if (site.store_domain && !query.append) {
    try {
      const s = await get<{ branch: { store_no: number; slug: string } }>(`/stores/${encodeURIComponent(slug)}`)
      if (s.branch.store_no) { location.replace(storeURL(s.branch) + (checkout ? '/checkout' : '/')); return false }
    } catch { /* not a store: the mall shows it */ }
  }
  return { path: `/mall/s/${slug}${checkout ? '/checkout' : ''}`, query }
}
