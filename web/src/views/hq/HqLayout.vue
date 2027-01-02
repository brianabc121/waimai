<script setup lang="ts">
// The head office's frame (docs/CHAIN_DESIGN.md §5.2, §5.3, mockup 01): the
// merchant and the person's head office role at the top, "进入门店" to go
// into any store in reach without signing in again, then the head office's
// pages. Its people see only what their role reaches.
import LangButton from '../LangButton.vue'
import HelperNav from '../../help/HelperNav.vue'
import { onReveal } from '../../help/walk'
import '../loginStrings'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get } from '../../api'
import { t } from '../../i18n'
import { currentHQ, enterStore, hqCan, logout, session, setAdminView } from '../../session'
import '../../hqStaff'
import '../../hqItems'
import '../../hqBrands'
import '../../hqPromos'
import '../../hqCoupons'
import '../../hqWallet'
import '../../hqStored'
import '../../hqInterstore'
import '../../hqSettings'
// the words of 平台服务费 in the menu: it read "fw.nav" until the fee page was opened (review d70f746 F06…F09b-11)
import '../../fees'
import '../../officeNav'
import '../openapi/openApiStrings'
import { useShell } from '../../shell'
import FeeLockBar from '../FeeLockBar.vue'
import { mark, markColor, type HQStore } from '../../hq'

const router = useRouter()
const shell = useShell('hq')
const hq = computed(() => currentHQ())
const roleName = computed(() => {
  const h = hq.value
  if (!h) return ''
  return h.role === 'area' && h.groups.length ? `${t('ls.role.area')}（${h.groups.join('、')}）` : t('ls.role.' + h.role)
})
const storeCount = computed(() => hq.value ? (hq.value.role === 'boss' || hq.value.role === 'admin' ? hq.value.stores : hq.value.branches.length) : 0)

// "进入门店": the stores the person has a role in, as the store's own
// owner or manager (§5.2); finance, at no store, has none
const menu = ref(false)
const stores = ref<HQStore[] | null>(null)
const canEnter = computed(() => (session.user?.roles ?? []).some(r => r.role !== 'staff' && hq.value?.branches.includes(r.branch_id)))
// read each time it opens: a store opened or closed since shows (review
// 5b80f72 F06-11); one that cannot be read keeps the last list
async function openMenu() {
  menu.value = !menu.value
  if (!menu.value || !hq.value) return
  try { stores.value = (await get<{ stores: HQStore[] }>(`/hq/${hq.value.merchant_id}/stores`)).stores } catch { stores.value ??= [] }
}
const enterable = computed(() => (stores.value ?? []).filter(s => (session.user?.roles ?? []).some(r => r.branch_id === s.id && r.role !== 'staff')))
function go(s: HQStore) {
  const r = session.user?.roles.find(x => x.branch_id === s.id)
  if (r) enterStore(r)
}
// 库存, 培训手册, 每日清单 open in the first store the person runs, on every store
const OPS = [{ key: 'stock', path: '/merchant/stock/transfer?view=stores' }, { key: 'training', path: '/merchant/training' },
  { key: 'checklists', path: '/merchant/checklists?scope=all' }]
const opsRole = computed(() => (session.user?.roles ?? []).find(r => r.role !== 'staff' && hq.value?.branches.includes(r.branch_id)) ?? null)
// 开放接口 opens in the first store that has 商家 API on, and hides while none has (GJ32)
const apiRole = computed(() => (session.user?.roles ?? []).find(r => r.role === 'owner' && hq.value?.branches.includes(r.branch_id) && !r.features?.off.includes('open_api')) ?? null)
const enterRole = computed(() => t('role.' + (hq.value?.role === 'boss' ? 'owner' : 'manager')))
function closeMenu(e: MouseEvent) { if (!(e.target as HTMLElement).closest('.hq-enter')) menu.value = false }
onMounted(() => document.addEventListener('click', closeMenu))
onBeforeUnmount(() => document.removeEventListener('click', closeMenu))
// the helper's 看看在哪 (docs/HELPER_DESIGN.md ZS16): the drawer opens on a phone
let unReveal: (() => void) | null = null
onMounted(() => { unReveal = onReveal((_p, drawer) => { if (drawer && shell.narrow.value) shell.open.value = true }) })
onBeforeUnmount(() => unReveal?.())

// the platform's read-only look (§15)
const viewing = computed(() => !!session.user?.is_platform_admin)
function backToAdmin() { const mid = hq.value?.merchant_id; setAdminView(null); location.href = mid ? `/admin/merchants/${mid}` : '/admin/merchants' }
async function out() { if (!(await logout())) return; session.loaded = true; router.replace('/login') }
</script>

<template>
  <div class="shell hq-shell" :class="{ drawer: shell.drawer.value, open: shell.open.value }">
    <header class="shell-top no-print">
      <button class="shell-menu" data-testid="nav-open" :aria-label="t('nav_menu')" @click="shell.show()"><i></i><i></i><i></i></button>
      <span class="hq-tag">{{ t('ls.hq') }}</span><b class="grow shell-name">{{ hq?.merchant_name }}</b>
    </header>
    <div class="shell-mask no-print" @click="shell.open.value = false"></div>
    <nav class="staffbar hqbar no-print" data-testid="hq-nav">
      <div class="shell-brand">
        <div class="grow hq-brand">
          <div><span class="hq-tag">{{ t('ls.hq') }}</span> <b data-testid="hq-name">{{ hq?.merchant_name }}</b></div>
          <small>{{ t('ls.n_stores', { n: storeCount }) }} · {{ roleName }}</small>
        </div>
        <button v-if="!shell.narrow.value" class="shell-fold" data-testid="nav-fold" :title="t('nav_fold')" :aria-label="t('nav_fold')" @click="shell.fold()">«</button>
        <button v-else class="shell-fold" :aria-label="t('close')" @click="shell.open.value = false">×</button>
      </div>
      <HelperNav v-if="!shell.narrow.value" part="search" />
      <div v-if="canEnter" class="hq-enter">
        <button class="hq-enter-btn" data-testid="hq-enter" :aria-expanded="menu" @click.stop="openMenu"><span class="grow">{{ t('ls.enter') }}</span><i class="caret"></i></button>
        <div v-if="menu" class="hq-menu" data-testid="hq-enter-menu">
          <div class="hq-menu-h">{{ t('ls.enter') }}</div>
          <div v-if="!stores" class="hq-menu-row muted small">…</div>
          <button v-for="s in enterable" :key="s.id" class="hq-menu-row" :data-store="s.id" @click="go(s)">
            <span class="mk" :style="{ background: markColor(s.id) }">{{ mark(s.name) }}</span>
            <span class="grow"><b>{{ s.name }}</b>
              <small><span class="st" :class="s.status">{{ s.status === 'paused' ? t('ls.st.paused0') : t('ls.st.' + s.status) }}</span>{{ s.city ? ' ' + s.city : '' }}</small></span>
          </button>
          <p class="hq-menu-f">{{ t('ls.enter_hint', { role: enterRole }) }}</p>
        </div>
      </div>
      <div class="shell-links">
        <router-link to="/hq" exact-active-class="router-link-active" active-class="" data-testid="hq-nav-home">{{ t('ls.nav.home') }}</router-link>
        <router-link to="/hq/stores" data-testid="hq-nav-stores">{{ t('ls.nav.stores') }}</router-link>
        <template v-if="hqCan('hq.items')">
          <div class="hq-nav-h">{{ t('ls.nav.catalog') }}</div>
          <router-link to="/hq/items" data-testid="hq-nav-items">{{ t('ls.nav.items') }}</router-link>
          <router-link to="/hq/plans" data-testid="hq-nav-plans">{{ t('ls.nav.plans') }}</router-link>
          <router-link to="/hq/templates" data-testid="hq-nav-templates">{{ t('ls.nav.templates') }}</router-link>
          <router-link to="/hq/publishes" data-testid="hq-nav-publishes">{{ t('ls.nav.publishes') }}</router-link>
        </template>
        <template v-if="hqCan('hq.brands')">
          <div class="hq-nav-h">{{ t('ls.nav.brands_h') }}</div>
          <router-link to="/hq/brands" data-testid="hq-nav-brands">{{ t('ls.nav.brands') }}</router-link>
          <router-link to="/hq/members" data-testid="hq-nav-members">{{ t('ls.nav.members') }}</router-link>
        </template>
        <template v-if="hqCan('hq.promos')">
          <div class="hq-nav-h">{{ t('ls.nav.promos_h') }}</div>
          <router-link to="/hq/promos" data-testid="hq-nav-promos">{{ t('ls.nav.promos') }}</router-link>
          <router-link to="/hq/coupons" data-testid="hq-nav-coupons">{{ t('ls.nav.coupons') }}</router-link>
          <router-link to="/hq/stored" data-testid="hq-nav-stored">{{ t('ls.nav.stored') }}</router-link>
        </template>
        <div class="hq-nav-h">{{ t('ls.nav.staff') }}</div>
        <router-link v-if="hqCan('hq.staff')" to="/hq/people" data-testid="hq-nav-people">{{ t('ls.nav.people') }}</router-link>
        <router-link to="/hq/roles" data-testid="hq-nav-roles">{{ t('ls.nav.roles') }}</router-link>
        <router-link v-if="hqCan('hq.perms')" to="/hq/perms" data-testid="hq-nav-perms">{{ t('ls.nav.perms') }}</router-link>
        <template v-if="hqCan('hq.finance')">
          <div class="hq-nav-h">{{ t('ls.nav.reports') }}</div>
          <router-link to="/hq/sales" data-testid="hq-nav-sales">{{ t('ls.nav.sales') }}</router-link>
          <router-link to="/hq/interstore" data-testid="hq-nav-interstore">{{ t('ls.nav.interstore') }}</router-link>
          <div class="hq-nav-h">{{ t('ls.nav.finance') }}</div>
          <router-link to="/hq/finance" data-testid="hq-nav-finance">{{ t('ls.nav.recon') }}</router-link>
          <router-link to="/hq/fees" data-testid="hq-nav-fees">{{ t('fw.nav') }}</router-link>
          <router-link to="/hq/tg" data-testid="hq-nav-tg">{{ t('tg.nav') }}</router-link>
        </template>
        <template v-if="hqCan('hq.settings') || hqCan('hq.wallet')">
          <div class="hq-nav-h">{{ t('ls.nav.settings') }}</div>
          <router-link v-if="hqCan('hq.settings')" to="/hq/settings" data-testid="hq-nav-settings">{{ t('ls.nav.hq_settings') }}</router-link>
          <router-link v-if="hqCan('hq.wallet')" to="/hq/wallet" data-testid="hq-nav-wallet">{{ t('ls.nav.wallet') }}</router-link>
          <!-- the keys are the merchant's, made on a store's page; the boss ticks the head office's work there (open API §5.2) -->
          <a v-if="hq?.role === 'boss' && apiRole" href="#" data-testid="hq-nav-open-api" :title="t('ls.nav.ops_hint', { store: apiRole.branch_name })"
            @click.prevent="enterStore(apiRole, '/merchant/open-api')">{{ t('oa.nav') }} <small class="hq-ext">›</small></a>
        </template>
        <!-- shared by the stores already (§5.3): they open in a store, on every store -->
        <template v-if="opsRole">
          <div class="hq-nav-h">{{ t('ls.nav.ops') }}</div>
          <a v-for="o in OPS" :key="o.key" href="#" :data-testid="'hq-nav-' + o.key" :title="t('ls.nav.ops_hint', { store: opsRole.branch_name })"
            @click.prevent="enterStore(opsRole, o.path)">{{ t('ls.nav.' + o.key) }} <small class="hq-ext">›</small></a>
        </template>
      </div>
      <div class="shell-foot">
        <div class="row between">
          <span class="small grow who">{{ session.user?.display_name }}</span>
          <LangButton class="lang" />
        </div>
        <HelperNav part="row" />
        <template v-if="!viewing">
          <router-link class="btn link" to="/login/pick" data-testid="switch-identity">{{ t('lg.switch') }}</router-link>
          <button class="btn link" @click="out">{{ t('sign_out') }}</button>
        </template>
      </div>
    </nav>
    <main class="shell-main">
      <FeeLockBar v-if="hq" mode="hq" />
      <div v-if="viewing" class="banner info no-print" style="border-radius:0" data-testid="admin-viewing">
        {{ t('ls.admin_viewing') }} <button class="btn small" style="margin-inline-start:8px" @click="backToAdmin">{{ t('admin_back') }}</button></div>
      <router-view v-if="hq" :key="hq.merchant_id" />
    </main>
  </div>
</template>

<style>
.hqbar { background: #241a15; }
.hqbar a:hover, .hqbar .hq-enter-btn:hover { background: #33261f; }
.hqbar a.router-link-active { background: #3a2b22; box-shadow: inset 3px 0 0 #e0b45a; }
.hq-tag { display: inline-block; background: #e0b45a; color: #2a1a0c; font-size: 11.5px; font-weight: 800; border-radius: 5px; padding: 0 6px; line-height: 18px; }
.hq-brand { display: grid; gap: 2px; min-width: 0; }
.hq-brand b { font-size: 16px; }
.hq-brand small { color: #b9a898; font-size: 12px; }
.hq-enter { position: relative; margin: 0 0 10px; }
.hq-enter-btn { display: flex; align-items: center; width: 100%; background: none; border: 1px solid #5a4536; border-radius: 9px; color: #f1e6d8; font: inherit; font-weight: 600; padding: 8px 10px; cursor: pointer; }
.hq-enter-btn .caret { width: 7px; height: 7px; border: solid currentColor; border-width: 0 1.6px 1.6px 0; transform: rotate(45deg); margin: -3px 4px 0 10px; }
/* opens under the button inside the menu column, which scrolls */
.hq-menu { margin-top: 6px; background: #fff; color: var(--ink, #222); border-radius: 12px; padding: 6px 0; max-height: 60vh; overflow-y: auto; }
.hq-menu-h { padding: 8px 14px; font-weight: 700; color: #2f1810; }
.hq-menu-row { display: flex; align-items: center; gap: 10px; width: 100%; border: 0; background: none; padding: 8px 12px; text-align: start; font: inherit; color: inherit; cursor: pointer; }
.hq-menu-row:hover { background: #fbf5ec; }
.hq-menu-row .grow { display: grid; gap: 2px; min-width: 0; }
.hq-menu-row b { overflow-wrap: anywhere; }
.hq-menu-row small { color: var(--muted); font-size: 12px; }
.hq-menu-f { margin: 4px 12px 6px; padding-top: 8px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12px; }
.mk { flex: none; display: inline-grid; place-items: center; width: 30px; height: 30px; border-radius: 8px; color: #fff; font-weight: 800; font-size: 13px; }
.st { font-size: 12px; font-weight: 700; border-radius: 999px; padding: 1px 9px; white-space: nowrap; background: #e6f4ea; color: #1a7f37; }
.st.paused { background: #fde8d3; color: #b45309; } .st.preparing { background: #eef0f2; color: #57606a; } .st.suspended { background: #fde2e1; color: #b42318; }
.hq-shell .shell-top { background: #241a15; }
/* head office role tags (人员, 总部角色) */
.rtag.hqtag.boss { background: #2a1f1a; color: #f3c969; }
.rtag.hqtag.admin, .rtag.hqtag.area, .rtag.hqtag.finance { background: #fdf3df; color: #8a5a10; }
.hq-nav-h { color: #9c8877; font-size: 12px; font-weight: 700; letter-spacing: .5px; padding: 12px 12px 4px; }
.hqbar .hq-ext { color: #9c8877; margin-inline-start: 4px; }
/* the drawers of 门店组 and 总部角色, as the back office's (StaffLayout) */
.ckdesk-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 60; display: flex; justify-content: flex-end; }
.ckdesk { width: min(440px, 100vw); height: 100%; overflow-y: auto; background: var(--bg, #faf6f0); box-shadow: -4px 0 18px rgba(0, 0, 0, .15); }
.ckdesk-h { padding: 14px 16px 0; font-size: 17px; }
.hq-drawer .hq-form { padding: 14px 16px; gap: 14px; }
.hq-drawer label.stack, .hq-drawer div.stack { gap: 6px; font-weight: 600; color: #3b2418; }
.hq-drawer .opt { display: flex; align-items: center; gap: 8px; font-weight: 400; }
.hq-drawer input:not([type=checkbox]):not([type=radio]), .hq-drawer select { width: 100%; }
.hq-drawer small, .hq-drawer .hq-form p { font-weight: 400; }
/* label and value lines in a panel (门店, 编辑总部商品) */
.hq-krow { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 9px 0; border-top: 1px solid #f0e6d8; font-size: 14px; }
.hq-krow b.good { color: #0f766e; } .hq-krow b.bad { color: #b42318; }
/* a two or three way switch (门店权限表, 对账账单's currencies) */
.hq-seg { display: flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; margin: 6px 0; background: #fff; }
.hq-seg button { flex: 1; border: 0; background: #fff; padding: 7px 10px; font: inherit; cursor: pointer; }
.hq-seg button.on { background: #2a1f1a; color: #fff; font-weight: 700; }
</style>
