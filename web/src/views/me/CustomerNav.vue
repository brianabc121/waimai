<script setup lang="ts">
// The customer's top bar on an iPad or a computer, in the marketplace's red:
// the way home, to the orders and to "me", the messages and the language.
// A phone has the bottom navigation instead, so it does not show this. On a
// computer the message button opens the messages in a window over the page
// (imPop.ts); an iPad, or the messages page itself, goes to the page.
// Its width is that of every page (pageWidth.css, docs/PAGE_WIDTH.md).
import LangButton from '../LangButton.vue'
import { computed } from 'vue'
import { locale, pick, setLocale, t } from '../../i18n'
import { avatarUrl, displayName, me } from './me'
import { ownSite, site } from '../../site'
import { countText, inboxCount } from '../../inboxBadge'
import { imPop, openMessages } from '../../imPop'
import { customer } from '../../customer'

const props = defineProps<{ active?: 'home' | 'plaza' | 'messages' | 'orders' | 'me' }>()
function onMessages(e: MouseEvent, navigate: (e?: MouseEvent) => unknown) {
  if (props.active !== 'messages' && openMessages(e, !!me.profile || customer.verified)) return
  void navigate(e)
}
// on a store's own page the bar is the store's: its name, and the messages kept to it
const brand = computed(() => ownSite() ? pick(site.store!.name, site.store!.name_en) : t('cn.brand'))
</script>

<template>
  <header class="cnav" data-testid="customer-nav">
    <div class="cnav-in">
      <router-link to="/" class="brand" :title="brand">{{ brand }}</router-link>
      <nav class="links">
        <router-link to="/" :class="{ on: active === 'home' }" :title="t(ownSite() ? 'site.order' : 'me.home')">{{ t(ownSite() ? 'site.order' : 'me.home') }}</router-link>
        <router-link v-if="!ownSite()" to="/plaza" :class="{ on: active === 'plaza' }" data-testid="nav-plaza" :title="t('me.plaza')">{{ t('me.plaza') }}</router-link>
        <router-link to="/orders" :class="{ on: active === 'orders' }" data-testid="nav-orders" :title="t('cn.orders')">{{ t('cn.orders') }}</router-link>
        <router-link to="/me" :class="{ on: active === 'me' }" data-testid="nav-me" :title="t('cn.center')">{{ t('cn.center') }}</router-link>
      </nav>
      <span class="grow"></span>
      <LangButton class="lang" />
      <router-link v-slot="{ href, navigate }" to="/messages" custom>
       <a :href="href" class="msg" :class="{ on: active === 'messages' || imPop.open }" :aria-label="t('ix.title')" :title="t('ix.title')" data-im-pop-btn
        :aria-expanded="imPop.ever ? imPop.open : undefined" data-testid="nav-messages" @click="onMessages($event, navigate)">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4.500c4.7 0 8.5 3.1 8.5 7s-3.8 7-8.5 7c-1 0-2-.150-2.9-.400L5 20l.9-3.300C4.400 15.400 3.500 13.600 3.500 11.500c0-3.900 3.800-7 8.500-7z" /><path d="M8.5 11.500h.01M12 11.500h.01M15.5 11.500h.01" /></svg>
        <i v-if="inboxCount">{{ countText(inboxCount) }}</i>
       </a>
      </router-link>
      <router-link to="/me" class="avatar" :aria-label="t('me.me')">
        <img v-if="me.profile && avatarUrl(me.profile)" :src="avatarUrl(me.profile)" alt="" />
        <template v-else-if="me.profile?.nickname">{{ displayName(me.profile).slice(0, 1) }}</template>
        <svg v-else viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="8.5" r="3.8" /><path d="M4.5 20c1.2-3.6 4-5.4 7.5-5.400s6.3 1.8 7.5 5.4" /></svg>
      </router-link>
    </div>
  </header>
</template>

<style scoped>
.cnav { display: none; }
@media (min-width: 768px) {
  .cnav { display: block; background: var(--red-bg); color: #fff; }
  .cnav-in { max-width: var(--page-max); margin: 0 auto; display: flex; align-items: center; gap: 28px; height: 60px; padding: 0 var(--page-pad); }
  .brand { font-size: 20px; font-weight: 700; color: #fff3da; white-space: nowrap; letter-spacing: 1px; flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .links { display: flex; gap: 6px; flex: 0 1 auto; min-width: 0; }
  .links a { color: #fff; opacity: .88; padding: 6px 12px; border-radius: 9px; white-space: nowrap; font-size: 14px; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .links a:hover { opacity: 1; background: rgba(255, 255, 255, .12); }
  .links a.on { opacity: 1; background: var(--gold); color: var(--red); font-weight: 600; }
  .grow { flex: 1 0 0; }
  .lang, .msg, .avatar { flex: none; }
  .lang { border: 1px solid rgba(255, 255, 255, .7); background: none; color: #fff; border-radius: 6px; padding: 1px 8px; font-size: 12px; cursor: pointer; margin-inline-end: -12px; }
  .msg { position: relative; width: 36px; height: 36px; border-radius: 8px; background: rgba(255, 255, 255, .16); color: #fff; display: grid; place-items: center; }
  .msg.on { background: var(--gold); color: var(--red); }
  .msg i { position: absolute; inset-inline-end: -6px; top: -6px; min-width: 16px; height: 16px; padding: 0 3px; border-radius: 8px; background: var(--gold); color: var(--red); font-style: normal; font-size: 11px; font-weight: 700; display: grid; place-items: center; border: 1.5px solid var(--red); }
  .avatar { width: 36px; height: 36px; border-radius: 50%; background: var(--gold); color: var(--red); font-weight: 700; display: grid; place-items: center; overflow: hidden; margin-inline-start: -12px; }
  .avatar img { width: 100%; height: 100%; object-fit: cover; }
}
@media (min-width: 768px) and (max-width: 1023px) {
  .cnav-in { gap: 16px; }
}
</style>
