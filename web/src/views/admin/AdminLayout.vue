<script setup lang="ts">
import './strings'
import './pasteAdmin'
import './i18nStrings'
import './newStoreStrings'
import './ratingStrings'
import './fxStrings'
import './cardSendStrings'
import './stickerAdminStrings'
import './trainingAdminStrings'
import './stockAdminStrings'
import './community/community'
import './community/heat'
import './community/followAdmin'
import './community/videos'
import './levels/levels'
import './community/groupsAdmin'
import './community/ownGroupsAdmin'
import './community/meetupsAdmin'
import './community/ypAdmin'
import './community/homesAdmin'
import './openAdminStrings'
import './opsAdmin'
import './themeAdminStrings'
import './channels/channels'
import './news/newsAdmin'
import '../../officeNav'
import '../../bills'
import '../../walletLedger'
import { useRoute, useRouter } from 'vue-router'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { dropHere, keepHere } from '../../here'
import TwoStepDialog from '../TwoStepDialog.vue'
import HelperNav from '../../help/HelperNav.vue'
import { onReveal } from '../../help/walk'
import '../twoStepStrings'
import { locale, setLocale, t } from '../../i18n'
import { logout, session } from '../../session'
import { loadAIProblems, loadCommunity, loadFeePayWaiting, loadNewApplications, loadTgWaiting, loadNewStores, loadOpenAlerts, loadSupportUnread, loadThemesWaiting, loadWalletCheck, loadWorkerStatus, monitor, poll } from './monitor'
import { useShell } from '../../shell'
import { deskCounts, loadDeskCounts } from './news/newsAdmin'

const router = useRouter()
const route = useRoute()
// 在线 (docs/IM_UX_DESIGN.md §6.18): those who write to the platform see "客服在线"
onMounted(() => keepHere('/admin/presence'))
onUnmounted(() => dropHere('/admin/presence'))
const shell = useShell('admin')
// the writing page wants the room: the menu is a drawer there, opened from the top bar (docs/NEWS_DESK_DESIGN.md §4)
const compact = computed(() => !!route.meta.compactNav)
const drawer = computed(() => shell.drawer.value || compact.value)
function showNav() { if (compact.value) shell.open.value = true; else shell.show() }
const title = computed(() => t(String(route.meta.title ?? 'ad.title')))
// a news editor signs in here too and sees the news only (docs/NEWS_DESIGN.md §6.10)
const platform = computed(() => !!session.user?.is_platform_admin)
// the person's own two-step sign-in: always on here (docs/SECURITY_DESIGN.md SEC-6)
const twoStepOpen = ref(false)
const newsOnly = computed(() => !platform.value && !!session.user?.news_editor)
// the failed-job badge stays current on every page; errors here are shown by the page itself
// and so does the number of support messages nobody has read
let stop = () => {}, stopSupport = () => {}, stopNews = () => {}
onMounted(() => {
  // the inbox, its urgent leads and the complaints, for whoever works the news desk
  if (session.user?.is_platform_admin || session.user?.news_editor) stopNews = poll(() => loadDeskCounts().catch(() => {}), 60)
  if (!session.user?.is_platform_admin) return
  stop = poll(() => Promise.all([loadWorkerStatus(), loadWalletCheck(), loadNewStores(), loadAIProblems(), loadOpenAlerts(), loadThemesWaiting(), loadFeePayWaiting(), loadTgWaiting()]).catch(() => {}), 60)
  stopSupport = poll(() => Promise.all([loadSupportUnread(), loadNewApplications(), loadCommunity()]).catch(() => {}), 20)
})
// the helper's 看看在哪 (docs/HELPER_DESIGN.md ZS16, Q4): the drawer opens on a phone
const unReveal = onReveal((_p, open) => { if (open && drawer.value) shell.open.value = true })
onUnmounted(() => { stop(); stopSupport(); stopNews(); unReveal() })
async function out() { if (!(await logout())) return; session.loaded = true; router.replace('/admin/login') }
</script>

<template>
  <div class="adm" :class="{ drawer, open: shell.open.value }">
    <div class="shell-mask" @click="shell.open.value = false"></div>
    <nav class="adm-side">
      <div class="brand row between"><span>{{ t('ad.product') }}<small>{{ t('ad.title') }}</small></span>
        <button v-if="!shell.narrow.value && !compact" class="shell-fold" :title="t('nav_fold')" :aria-label="t('nav_fold')" @click="shell.fold()">«</button>
        <button v-else class="shell-fold" :aria-label="t('close')" @click="shell.open.value = false">×</button></div>
      <HelperNav v-if="!drawer" part="search" />
      <template v-if="platform">
      <div class="grp">{{ t('ad.g_monitor') }}</div>
      <router-link to="/admin/dashboard">{{ t('ad.dashboard') }}</router-link>
      <router-link to="/admin/api">{{ t('ad.api') }}</router-link>
      <router-link to="/admin/worker">{{ t('ad.worker') }}<span v-if="monitor.failedJobs" class="badge" data-testid="failed-badge">{{ monitor.failedJobs }}</span></router-link>
      <div class="grp">{{ t('ad.g_open') }}</div>
      <router-link to="/admin/open-api" data-testid="nav-open-api">{{ t('ad.oa.nav') }}<span v-if="monitor.openAlerts" class="badge" data-testid="open-alerts-badge">{{ monitor.openAlerts }}</span></router-link>
      <router-link to="/admin/open-partners" data-testid="nav-open-partners">{{ t('ad.op.nav') }}</router-link>
      <router-link to="/admin/open-limits" data-testid="nav-open-limits">{{ t('ad.ol.nav') }}</router-link>
      <router-link to="/admin/ops-keys" data-testid="nav-ops-keys">{{ t('ad.ops.keys_nav') }}</router-link>
      <div class="grp">{{ t('ad.g_merchants') }}</div>
      <router-link to="/admin/merchants">{{ t('ad.merchants') }}<span v-if="monitor.newStores" class="badge" data-testid="new-stores-badge">{{ monitor.newStores }}</span></router-link>
      <router-link to="/admin/items">{{ t('ad.items') }}</router-link>
      <router-link to="/admin/customers">{{ t('ad.customers') }}<span v-if="monitor.newApplications" class="badge" data-testid="applications-badge">{{ monitor.newApplications }}</span></router-link>
      <router-link to="/admin/levels" data-testid="nav-levels">{{ t('ad.lv.nav') }}</router-link>
      <router-link to="/admin/members" data-testid="nav-members">{{ t('ad.members') }}</router-link>
      <router-link to="/admin/memberships" data-testid="nav-memberships">{{ t('ad.mbs.nav') }}</router-link>
      <router-link to="/admin/training" data-testid="nav-training">{{ t('ad.trn.nav') }}</router-link>
      <router-link to="/admin/stickers" data-testid="nav-stickers">{{ t('ad.stk.nav') }}</router-link>
      <router-link to="/admin/addresses" data-testid="nav-addresses">{{ t('ad.addresses') }}</router-link>
      <router-link to="/admin/delivery-addresses" data-testid="nav-delivery-addresses">{{ t('ad.delivery') }}</router-link>
      <router-link to="/admin/mall">{{ t('ad.mall') }}</router-link>
      <router-link to="/admin/ratings" data-testid="nav-ratings">{{ t('ad.rt.nav') }}</router-link>
      <router-link to="/admin/coupons" data-testid="nav-coupons">{{ t('ad.coupons') }}</router-link>
      <router-link to="/admin/bills" data-testid="nav-bills">{{ t('bl.nav') }}</router-link>
      <router-link to="/admin/domains" data-testid="nav-domains">{{ t('ad.dom.nav') }}</router-link>
      <router-link to="/admin/platforms" data-testid="nav-platforms">{{ t('ad.pf.nav') }}</router-link>
      <router-link to="/admin/pay-methods" data-testid="nav-pay-methods">{{ t('ad.pay') }}</router-link>
      <router-link to="/admin/licences" data-testid="nav-licences">{{ t('ad.lc.nav') }}</router-link>
      <router-link to="/admin/parcel-rules" data-testid="nav-parcel-rules">{{ t('ad.jy.nav') }}</router-link>
      <router-link to="/admin/checklist-templates" data-testid="nav-checklist-templates">{{ t('ad.ckt.nav') }}</router-link>
      <router-link to="/admin/discipline" data-testid="nav-discipline">{{ t('ad.jg.nav') }}</router-link>
      <router-link to="/admin/stock-templates" data-testid="nav-stock-templates">{{ t('ad.kc.nav') }}</router-link>
      <router-link to="/admin/parcel-watch" data-testid="nav-parcel-watch">{{ t('ad.jw.nav') }}</router-link>
      <router-link to="/admin/home-visits" data-testid="nav-home-visits">{{ t('ad.hv.nav') }}</router-link>
      <router-link to="/admin/stored" data-testid="nav-stored">{{ t('ad.sv.nav') }}</router-link>
      <router-link to="/admin/fees" data-testid="nav-fees">{{ t('ad.fee.nav') }}<span v-if="monitor.feePayWaiting" class="badge" data-testid="fees-badge">{{ monitor.feePayWaiting > 99 ? '99+' : monitor.feePayWaiting }}</span></router-link>
      <router-link to="/admin/tg" data-testid="nav-tg">{{ t('ad.tg.nav') }}<span v-if="monitor.tgTopups + monitor.tgRefunds" class="badge" data-testid="tg-badge">{{ monitor.tgTopups + monitor.tgRefunds }}</span></router-link>
      <router-link to="/admin/tg-ads" data-testid="nav-tg-ads">{{ t('ad.tga.nav') }}</router-link>
      <router-link to="/admin/tgc" data-testid="nav-tgc">{{ t('ad.tgc.nav') }}<span v-if="monitor.tgcTopups + monitor.tgcRefunds" class="badge" data-testid="tgc-badge">{{ monitor.tgcTopups + monitor.tgcRefunds }}</span></router-link>
      <router-link to="/admin/ledger" data-testid="nav-ledger">{{ t('wl.title') }}<span v-if="monitor.walletProblems" class="badge" data-testid="ledger-badge">!</span></router-link>
      <router-link to="/admin/orders" data-testid="nav-orders">{{ t('ad.ord.nav') }}</router-link>
      <router-link to="/admin/support" data-testid="nav-support">{{ t('ad.support') }}<span v-if="monitor.supportUnread" class="badge" data-testid="support-badge">{{ monitor.supportUnread > 99 ? '99+' : monitor.supportUnread }}</span></router-link>
      <router-link to="/admin/chats" :class="{ 'router-link-active': $route.path === '/admin/rider-chats' }" data-testid="nav-chats">{{ t('ad.chats') }}</router-link>
      <router-link to="/admin/telegram" data-testid="nav-telegram">{{ t('ad.tele.nav') }}</router-link>
      <router-link to="/admin/card-sends" data-testid="nav-card-sends">{{ t('ad.cs.nav') }}</router-link>
      <router-link to="/admin/assistant" data-testid="nav-assistant">{{ t('ad.assistant') }}</router-link>
      <div class="grp">{{ t('ad.th.g') }}</div>
      <router-link to="/admin/themes" data-testid="nav-themes">{{ t('ad.th.nav') }}<span v-if="monitor.themesWaiting" class="badge soft" data-testid="themes-badge">{{ monitor.themesWaiting }}</span></router-link>
      <div class="grp">{{ t('cy.nav') }}</div>
      <router-link to="/admin/community" data-testid="nav-community">{{ t('cy.queue') }}<span v-if="monitor.community" class="badge" data-testid="community-badge">{{ monitor.community > 99 ? '99+' : monitor.community }}</span></router-link>
      <router-link to="/admin/community/people" data-testid="nav-community-people">{{ t('cy.people') }}</router-link>
      <router-link to="/admin/community/groups" data-testid="nav-community-groups">{{ t('ad.grp.nav') }}</router-link>
      <router-link to="/admin/community/own-groups" data-testid="nav-community-own-groups">{{ t('ad.ug.nav') }}</router-link>
      <router-link to="/admin/community/meetups" data-testid="nav-community-meetups">{{ t('ad.hz.nav') }}</router-link>
      <router-link to="/admin/community/yp" data-testid="nav-community-yp">{{ t('ad.yp.nav') }}</router-link>
      <router-link to="/admin/community/cold-start" data-testid="nav-cold-start">{{ t('ad.ops.cold_nav') }}</router-link>
      <router-link to="/admin/community/homes" data-testid="nav-community-homes">{{ t('ad.fy.nav') }}</router-link>
      <router-link to="/admin/community/appeals" data-testid="nav-community-appeals">{{ t('cy.appeals') }}<span v-if="monitor.appeals" class="badge">{{ monitor.appeals }}</span></router-link>
      <router-link to="/admin/community/words" data-testid="nav-community-words">{{ t('cy.words') }}</router-link>
      <router-link to="/admin/community/plazas" data-testid="nav-community-plazas">{{ t('cy.plazas') }}<span v-if="monitor.communityPaused" class="badge" data-testid="community-paused-badge">!</span></router-link>
      <router-link to="/admin/community/videos" data-testid="nav-community-videos">{{ t('cy.vd') }}</router-link>
      <router-link to="/admin/community/heat" data-testid="nav-community-heat">{{ t('cy.heat') }}<span v-if="monitor.heatWaiting" class="badge" data-testid="heat-waiting-badge">{{ monitor.heatWaiting > 99 ? '99+' : monitor.heatWaiting }}</span></router-link>
      <router-link to="/admin/community/follows" data-testid="nav-community-follows">{{ t('ad.fo.nav') }}<span v-if="monitor.followWaiting" class="badge" data-testid="follow-waiting-badge">{{ monitor.followWaiting > 99 ? '99+' : monitor.followWaiting }}</span></router-link>
      <router-link to="/admin/community/overview" data-testid="nav-community-overview">{{ t('cy.overview') }}</router-link>
      <router-link to="/admin/community/settings" data-testid="nav-community-settings">{{ t('cy.settings') }}</router-link>
      <router-link to="/admin/hire-stores" data-testid="nav-hire-stores">{{ t('ad.hs.nav') }}</router-link>
      <router-link to="/admin/channels" data-testid="nav-channels">{{ t('ad.ch.nav') }}</router-link>
      </template>
      <div class="grp">{{ t('ad.nw.g') }}</div>
      <router-link to="/admin/news" :class="{ 'router-link-active': /^\/admin\/news\/(new|\d+)$/.test($route.path) }" data-testid="nav-news">{{ t('ad.nw.nav') }}<span v-if="deskCounts.mentions" class="badge" data-testid="news-at-badge">@{{ deskCounts.mentions }}</span></router-link>
      <router-link to="/admin/news/inbox" data-testid="nav-news-inbox">{{ t('ad.nw.inbox') }}<span v-if="deskCounts.urgent" class="badge" data-testid="news-urgent-badge">{{ deskCounts.urgent }}</span>
        <span v-else-if="deskCounts.inbox" class="badge soft" data-testid="news-inbox-badge">{{ deskCounts.inbox > 99 ? '99+' : deskCounts.inbox }}</span></router-link>
      <router-link to="/admin/news/sources" data-testid="nav-news-sources">{{ t('ad.nw.sources') }}<span v-if="deskCounts.ending" class="badge soft">{{ deskCounts.ending }}</span></router-link>
      <router-link to="/admin/news/sections" data-testid="nav-news-sections">{{ t('ad.nw.sections') }}</router-link>
      <router-link to="/admin/news/topics" data-testid="nav-news-topics">{{ t('ad.nw.topics') }}</router-link>
      <router-link to="/admin/news/style" data-testid="nav-news-style">{{ t('ad.nw.style') }}</router-link>
      <router-link v-if="deskCounts.lead" to="/admin/news/stats" data-testid="nav-news-stats">{{ t('ad.nw.stats') }}</router-link>
      <router-link v-if="deskCounts.lead" to="/admin/news/complaints" data-testid="nav-news-complaints">{{ t('ad.nw.complaints') }}<span v-if="deskCounts.complaints" class="badge" :class="{ soft: !deskCounts.late }" data-testid="news-complaints-badge">{{ deskCounts.complaints }}</span></router-link>
      <router-link v-if="platform" to="/admin/news/editors" data-testid="nav-news-editors">{{ t('ad.nw.editors') }}</router-link>
      <template v-if="platform">
      <div class="grp">{{ t('ad.g_system') }}</div>
      <router-link to="/admin/settings">{{ t('ad.settings') }}</router-link>
      <router-link to="/admin/ai-relays" data-testid="nav-ai-relays">{{ t('ad.ai_relays') }}<span v-if="monitor.aiProblems" class="badge" data-testid="ai-relays-badge">{{ monitor.aiProblems }}</span></router-link>
      <router-link to="/admin/ai-usage" data-testid="nav-ai-usage">{{ t('ad.ai_usage') }}</router-link>
      <router-link to="/admin/helper" data-testid="nav-helper">{{ t('ad.fh.nav') }}</router-link>
      <router-link to="/admin/address-paste" data-testid="nav-address-paste">{{ t('ad.paste.nav') }}</router-link>
      <router-link to="/admin/storage" data-testid="nav-storage">{{ t('ad.storage') }}</router-link>
      <router-link to="/admin/rates" data-testid="nav-rates">{{ t('ad.fx.nav') }}</router-link>
      <router-link to="/admin/seo" data-testid="nav-seo">{{ t('ad.seo.nav') }}</router-link>
      <router-link to="/admin/i18n" data-testid="nav-i18n">{{ t('ad.i18n.nav') }}</router-link>
      <router-link to="/admin/slow-queries" data-testid="nav-slow-queries">{{ t('ad.sq.nav') }}</router-link>
      <router-link to="/admin/audit">{{ t('ad.audit') }}</router-link>
      <router-link to="/admin/view-logs" data-testid="nav-view-logs">{{ t('ad.views') }}</router-link>
      </template>
      <div class="adm-helper"><HelperNav part="row" /></div>
    </nav>
    <div class="adm-main">
      <div class="adm-top">
        <button class="shell-menu" data-testid="nav-open" :aria-label="t('nav_menu')" @click="showNav"><i></i><i></i><i></i></button>
        <h1 class="grow">{{ title }}</h1>
        <button class="lang" @click="setLocale(locale === 'zh' ? 'en' : 'zh')">{{ locale === 'zh' ? 'EN' : '中文' }}</button>
        <span class="who">{{ session.user?.display_name }}</span>
        <button class="btn link" data-testid="two-step-open" @click="twoStepOpen = true">{{ t('ts.menu') }}</button>
        <button class="btn link" @click="out">{{ t('sign_out') }}</button>
      </div>
      <router-link v-if="monitor.communityPaused && session.user?.is_platform_admin" to="/admin/community/plazas" class="adm-paused" data-testid="community-paused-bar">{{ t('cy.pz.paused_short') }}</router-link>
      <router-link v-if="deskCounts.urgent && route.meta.news && route.path !== '/admin/news/inbox'" to="/admin/news/inbox?weight=urgent" class="adm-paused" data-testid="news-urgent-bar">
        {{ t('ad.nw.urgent_banner', { n: deskCounts.urgent }) }} · {{ t('ad.nw.go_see') }} ›</router-link>
      <div v-if="!platform && !(newsOnly && route.meta.news)" class="adm-page"><div class="banner bad">{{ t('not_found') }}</div></div>
      <router-view v-else />
    </div>
    <TwoStepDialog v-if="twoStepOpen" @close="twoStepOpen = false" />
  </div>
</template>
