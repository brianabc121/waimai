<script setup lang="ts">
// The red bar of the marketplace's pages: where the customer is, the search,
// and on a computer the ways to the other pages. The home and 到店服务
// (docs/MALL_LISTS_DESIGN.md) have the same one; a page with a title of its
// own shows it on a phone, with the way back.
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loginRoute } from '../../customer'
import { imPop, openMessages } from '../../imPop'
import { t } from '../../i18n'
import { shortPlace } from '../../mall'
import LangButton from '../LangButton.vue'
import { displayName, me } from '../me/me'

// q is what was searched for; the box is the customer's until they search
const props = defineProps<{ name: string; place: string; q: string; title?: string; placeholder?: string }>()
const emit = defineEmits<{ search: [q: string]; loc: []; brand: []; back: [] }>()
const typed = ref(props.q)
watch(() => props.q, q => { typed.value = q })
const router = useRouter()
// on a computer the messages open in a window over the mall (imPop.ts)
function messages(e: MouseEvent) {
  if (openMessages(e, customer.verified || !!me.profile)) return
  void router.push(customer.verified ? '/messages' : loginRoute('/messages'))
}
</script>

<template>
  <header class="mtop" :class="{ titled: title }">
    <div class="mtop-in">
      <a class="brand" href="/" @click.prevent="typed = ''; emit('brand')">{{ name }}</a>
      <div v-if="title" class="ttl"><button :aria-label="t('back')" data-testid="mall-back" @click="emit('back')">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button><b>{{ title }}</b></div>
      <button class="loc" data-testid="mall-loc" @click="emit('loc')">
        <svg class="pin" viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><path d="M12 21.500s7-6.2 7-11.500a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.500z" /><circle cx="12" cy="10" r="2.6" /></svg>
        <span class="where" :title="place"><small v-if="!title">{{ t('ml.deliver_to') }}</small><b>{{ shortPlace(place) }}</b></span>
        <svg class="chev" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
      </button>
      <form class="msearch" role="search" @submit.prevent="emit('search', typed.trim())">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
        <input v-model="typed" type="search" enterkeyhint="search" :placeholder="placeholder || t('ml.search_ph')" :aria-label="placeholder || t('ml.search_ph')" data-testid="mall-search" />
        <button v-if="q" type="button" class="clear" :aria-label="t('close')" data-testid="mall-search-clear" @click="typed = ''; emit('search', '')">✕</button>
        <button v-else type="submit" class="go">{{ t('ml.search') }}</button>
      </form>
      <nav class="mlinks">
        <router-link to="/me/favorites" class="txt wide" :title="t('ml.favorites')">{{ t('ml.favorites') }}</router-link>
        <router-link to="/plaza" class="txt" :title="t('me.plaza')" data-testid="mall-plaza">{{ t('me.plaza') }}</router-link>
        <router-link to="/orders" class="txt" :title="t('ml.orders')">{{ t('ml.orders') }}</router-link>
        <LangButton class="mlang" />
        <button class="msg" :class="{ on: imPop.open }" :aria-label="t('ml.messages')" :aria-expanded="imPop.ever ? imPop.open : undefined" data-im-pop-btn data-testid="mall-messages" @click="messages">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4.500c4.7 0 8.5 3.1 8.5 7s-3.8 7-8.5 7c-1 0-2-.150-2.9-.400L5 20l.9-3.300C4.4 15.4 3.5 13.6 3.5 11.500c0-3.9 3.8-7 8.5-7z" /><path d="M8.5 11.500h.01M12 11.500h.01M15.5 11.500h.01" /></svg>
          <i v-if="me.profile && me.profile.unread + me.profile.chat_unread" data-testid="mall-unread">{{ me.profile.unread + me.profile.chat_unread > 99 ? '99+' : me.profile.unread + me.profile.chat_unread }}</i>
        </button>
        <router-link to="/me" class="avatar" :aria-label="t('me.me')">
          <template v-if="me.profile">{{ displayName(me.profile).slice(0, 1) }}</template>
          <svg v-else viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="8.5" r="3.8" /><path d="M4.5 20c1.2-3.6 4-5.4 7.5-5.400s6.3 1.8 7.5 5.4" /></svg>
        </router-link>
      </nav>
    </div>
  </header>
</template>

<style scoped>
.mtop { position: relative; z-index: 20; background: var(--red-bg); color: #fff; }
.mtop-in { display: grid; grid-template-columns: minmax(0, 1fr) auto; grid-template-areas: 'loc links' 'search search'; gap: 6px 10px; align-items: center; padding: 6px 12px 10px; }
.brand { display: none; font-size: 20px; font-weight: 700; color: #fff3da; white-space: nowrap; letter-spacing: 1px; }
.loc { grid-area: loc; display: flex; align-items: center; gap: 4px; min-width: 0; height: 28px; border: 0; background: none; color: #fff; padding: 0; cursor: pointer; text-align: start; justify-self: start; max-width: 100%; }
.loc svg { flex: none; }
.loc .pin { width: 16px; height: 16px; }
.loc .chev { width: 13px; height: 13px; opacity: .85; }
/* on a phone: one short line, "配送至 · street" */
.loc .where { display: flex; align-items: baseline; gap: 5px; min-width: 0; line-height: 1.2; font-size: 11px; }
.loc small { flex: none; font-size: 11px; color: var(--gold); font-weight: 700; }
.loc b { font-size: 11px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mlinks { grid-area: links; display: flex; align-items: center; gap: 18px; }
.mlinks .txt, .mlinks .avatar { display: none; color: #fff; white-space: nowrap; }
.msg { position: relative; border: 0; background: rgba(255, 255, 255, .16); width: 30px; height: 30px; border-radius: 8px; color: #fff; cursor: pointer; display: grid; place-items: center; padding: 0; }
.msg.on { background: var(--gold); color: var(--red); }
.msg i { position: absolute; inset-inline-end: -6px; top: -6px; min-width: 16px; height: 16px; padding: 0 3px; border-radius: 8px; background: var(--gold); color: var(--red); font-style: normal; font-size: 11px; font-weight: 800; display: grid; place-items: center; border: 1.5px solid var(--red); }
.avatar { width: 36px; height: 36px; border-radius: 50%; background: var(--gold); color: var(--red) !important; font-weight: 700; place-items: center; }
.msearch { grid-area: search; display: flex; align-items: center; gap: 8px; height: 40px; padding: 0 4px 0 12px; background: var(--paper); border-radius: 12px; color: var(--muted); }
.msearch input { flex: 1; min-width: 0; border: 0; padding: 0; background: none; color: var(--ink); outline: none; font-size: 16px; -webkit-appearance: none; appearance: none; }
.msearch input::-webkit-search-cancel-button { -webkit-appearance: none; appearance: none; }
.msearch input::placeholder { color: var(--muted); }
.msearch .go { border: 0; background: var(--red); color: #fff; font-weight: 800; border-radius: 9px; height: 32px; padding: 0 18px; cursor: pointer; white-space: nowrap; letter-spacing: 1px; }
.msearch .clear { border: 0; background: none; color: var(--muted); width: 36px; height: 36px; cursor: pointer; }
.mlang { height: 30px; border: 1px solid rgba(244, 207, 115, .7); background: rgba(255, 255, 255, .16); border-radius: 15px; padding: 0 10px; color: #fff; cursor: pointer; font-size: 13px; }
/* a page of its own title: "‹ 到店服务" and the place beside it */
.titled .mtop-in { grid-template-columns: minmax(0, auto) minmax(0, 1fr); grid-template-areas: 'ttl loc' 'search search'; gap: 8px 12px; padding: 8px 12px 12px; }
.ttl { grid-area: ttl; display: flex; align-items: center; gap: 2px; min-width: 0; }
.ttl button { border: 0; background: none; color: #fff; width: 32px; height: 32px; margin-inline-start: -8px; display: grid; place-items: center; cursor: pointer; padding: 0; flex: none; }
.ttl button svg { display: block; }
[dir=rtl] .ttl button svg { transform: scaleX(-1); }
.ttl b { font-size: 17px; font-weight: 600; white-space: nowrap; }
.titled .loc { justify-self: end; background: rgba(255, 255, 255, .14); border-radius: 999px; height: 28px; padding: 0 10px; }
.titled .loc b { font-size: 12.5px; }
@media (max-width: 767px) { .titled .mlinks { display: none; } }

@media (min-width: 768px) {
  .ttl { display: none; }
  .mtop-in { max-width: var(--page-max); margin: 0 auto; grid-template-columns: minmax(0, auto) minmax(0, max-content) minmax(180px, 1fr) minmax(0, auto); grid-template-areas: 'brand loc search links'; gap: 18px; padding: 10px var(--page-pad); }
  /* a long name or link in another language gives way with …, the search keeps its room */
  .brand { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mlinks { min-width: 0; }
  .mlinks .txt { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .mlinks > .mlang, .mlinks > .msg, .mlinks > .avatar { flex: none; }
  .brand { display: block; grid-area: brand; }
  .loc { background: rgba(255, 255, 255, .14); border-radius: 10px; height: 38px; padding: 0 10px; max-width: 300px; gap: 6px; }
  .loc .pin { width: 20px; height: 20px; }
  .loc .where { display: grid; gap: 0; }
  .loc b { font-size: 13.5px; font-weight: 700; } .loc small { font-size: 10.5px; }
  .msg { width: 36px; height: 36px; }
  .mlinks .txt { display: block; }
  .mlinks .txt.wide { display: none; }
  .mlinks .avatar { display: grid; }
  .titled .mtop-in { grid-template-columns: minmax(0, auto) minmax(0, max-content) minmax(180px, 1fr) minmax(0, auto); grid-template-areas: 'brand loc search links'; gap: 18px; padding: 10px var(--page-pad); }
  .titled .loc { justify-self: start; border-radius: 10px; height: 38px; }
}
/* an iPad: the search gets a row of its own under the top bar, so a long
   language never squeezes it */
@media (min-width: 768px) and (max-width: 1023px) {
  .mtop-in { grid-template-columns: minmax(0, auto) minmax(0, 1fr) minmax(0, auto); grid-template-areas: 'brand loc links' 'search search search'; gap: 10px 16px; }
  .titled .mtop-in { grid-template-columns: minmax(0, auto) minmax(0, 1fr) minmax(0, auto); grid-template-areas: 'brand loc links' 'search search search'; gap: 10px 16px; }
  .loc { max-width: none; justify-self: start; }
}
@media (min-width: 1200px) { .mlinks .txt.wide { display: block; } }
</style>
