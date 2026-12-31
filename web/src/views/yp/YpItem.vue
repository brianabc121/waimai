<script setup lang="ts">
// One entry in a list (docs/YELLOW_PAGES_DESIGN.md HY5, 效果图 02 and 03):
// like a telephone book, one line each: its picture (or its category's tile),
// its name and marks, the category, where and how far (one who comes to you:
// how far they go; never where they live), its line, open now, the languages,
// recommendations and comments; at the end "看电话" and "咨询" (its keeper takes
// messages here: on its page, the first message's sheet open, HY13). Its
// numbers show here once asked for (signed in, so many a day, HY12); an
// organisation's are on its page. still: not a link (the preview of one being
// listed); n: its number on the map beside the list, lit: its pin pointed at.
import { computed, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { prettyPhone, telHref, waHref } from '../../dial'
import { t } from '../../i18n'
import { catName, langNameYp, openText, whereText, ypError, ypIcon, ypReveal, ypTone, type YpCard, type YpNumbers } from '../../yp'
import { copyText } from '../../voids'
import { flush, postEvent } from '../../postStats'
import { storePath } from '../../site'
import { adOpened, vAdSeen } from '../../tgAd'
import AdMark from '../mall/AdMark.vue'

const props = defineProps<{ e: YpCard; still?: boolean; small?: boolean; n?: number; lit?: boolean }>()
const route = useRoute(), router = useRouter()
const to = computed(() => `/directory/${props.e.code}`)
const nums = ref<YpNumbers | null>(null), busy = ref(false), error = ref(''), copied = ref('')
const langs = computed(() => props.e.langs.slice(0, 3))
async function reveal() {
  if (props.still || busy.value) return
  opened()
  if (props.e.kind === 'org') { void router.push(to.value); return }
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  busy.value = true; error.value = ''
  try { nums.value = await ypReveal(props.e.code) } catch (err) { error.value = ypError(err) }
  busy.value = false
}
// a store's 在线点单: its page in the mall, counted as gone in from the directory (HY14, HY47)
function order() {
  if (props.still || !props.e.store) return
  opened()
  if (props.e.post_id) { postEvent(props.e.post_id, 'enter'); flush() }
  void router.push(storePath(props.e.store))
}
// 咨询: its page, with the first message's sheet (or the conversation there is)
async function askIt() {
  if (props.still) return
  opened()
  const p = `${to.value}?ask=1`
  void router.push((customer.verified || (await loadCustomer())) ? p : loginRoute(p))
}
// an ad's line (docs/LISTING_ADS_DESIGN.md TG69, TG90): opening it sends its token back
function opened() { if (props.e.ad && !props.still) adOpened(props.e.ad.token) }
async function copy(n: string) { await copyText(n); copied.value = n; setTimeout(() => { if (copied.value === n) copied.value = '' }, 1500) }
</script>

<template>
  <article v-ad-seen="e.ad?.token" class="ypi" :class="{ stale: e.stale, small, lit }" data-testid="yp-item" :data-code="e.code" :data-kind="e.kind" :data-ad="e.ad ? '1' : undefined">
    <component :is="still ? 'span' : RouterLink" :to="still ? undefined : to" class="ypi-face" :style="e.photo ? {} : { background: ypTone(e.category) }" aria-hidden="true" tabindex="-1" @click="opened">
      <img v-if="e.photo" v-small="64" :src="e.photo" alt="" loading="lazy" decoding="async" /><i v-else>{{ ypIcon(e.category) }}</i>
      <b v-if="n" class="ypi-no" data-testid="yp-item-no">{{ n }}</b>
    </component>
    <div class="ypi-bd">
      <div class="ypi-h">
        <component :is="still ? 'b' : RouterLink" :to="still ? undefined : to" class="ypi-name" data-testid="yp-item-name" @click="opened">{{ e.name }}</component>
        <AdMark v-if="e.ad" :ad="e.ad" />
        <span v-if="e.kind === 'person'" class="yk">{{ t('yp.kind.person') }}</span>
        <span v-for="m in e.marks" :key="m" class="ymk" :class="'m-' + m" :data-mark="m">{{ m === 'phone' ? '✓ ' : '' }}{{ t('yp.mark.' + m) }}</span>
        <span v-if="e.ops && !e.marks.includes('platform')" class="ymk m-ops" data-testid="yp-item-ops">{{ t('yp.ops') }}</span>
        <span v-if="e.unclaimed" class="yk dim" data-testid="yp-item-unclaimed">{{ t('yp.unclaimed') }}</span>
      </div>
      <small class="ypi-where">{{ [catName(e.category), whereText(e)].filter(Boolean).join(' · ') }}</small>
      <p v-if="e.tagline && !small" class="ypi-line">{{ e.tagline }}</p>
      <small class="ypi-foot">
        <b :class="'op-' + e.open.state">{{ openText(e.open) }}</b>
        <span v-for="l in langs" :key="l" class="yl">{{ langNameYp(l) }}</span>
        <span v-if="e.stale" class="dim" data-testid="yp-item-stale">· {{ t('yp.stale') }}</span>
      </small>
      <div v-if="nums" class="ypi-nums" data-testid="yp-item-numbers">
        <div v-for="n in nums.phones" :key="n" class="nm"><b>{{ prettyPhone(n) }}</b>
          <a class="yb solid" :href="telHref(n)" data-testid="yp-call">{{ t('yp.call') }}</a>
          <button type="button" class="yb" @click="copy(n)">{{ copied === n ? t('yp.copied') : t('yp.copy') }}</button></div>
        <div v-for="(v, k) in nums.messengers" :key="k" class="nm msg"><span>{{ t('yp.msg.' + k) }}</span><b>{{ v }}</b>
          <a v-if="k === 'whatsapp'" class="yb" :href="waHref(v)" target="_blank" rel="noopener">{{ t('yp.msg.whatsapp') }}</a></div>
        <small v-if="nums.left != null" class="dim">{{ t('yp.left', { n: nums.left }) }}</small>
      </div>
      <small v-if="error" class="bad" data-testid="yp-item-error">{{ error }}</small>
    </div>
    <div class="ypi-end">
      <a v-if="e.store && !e.hire && !small" class="yb solid" :href="still ? undefined : storePath(e.store)" data-testid="yp-item-order" @click.prevent="order">{{ t(e.homes ? 'yp.homes' : 'yp.order') }}</a>
      <span class="ypi-n"><span :title="t('yp.recs', { n: e.recs })">👍 {{ e.recs }}</span><span :title="t('yp.comments_n', { n: e.comments })">💬 {{ e.comments }}</span></span>
      <button v-if="(e.phones || e.accounts) && !nums" type="button" class="yb" :disabled="busy || still" data-testid="yp-reveal" @click="reveal">
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M5 4h4l2 5-2.5 1.5a11 11 0 0 0 5 5L15 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2z" /></svg>
        {{ t(e.phones ? 'yp.reveal' : 'yp.reveal_acct') }}</button>
      <button v-if="e.ask && !small" type="button" class="yb" :disabled="still" data-testid="yp-item-ask" @click="askIt">
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M4 5h16v11H9l-5 4z" /></svg>
        {{ t('yp.chat') }}</button>
    </div>
  </article>
</template>

<style scoped>
.ypi { display: grid; grid-template-columns: 64px minmax(0, 1fr) auto; gap: 12px; align-items: start; padding: 12px 14px; background: var(--paper); border-radius: 12px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); }
.ypi.small { grid-template-columns: 52px minmax(0, 1fr) auto; }
.ypi.stale { opacity: .72; }
.ypi.lit { box-shadow: 0 0 0 2px var(--red, #9b1c1c), 0 2px 10px rgba(90, 40, 15, .1); }
.ypi-no { position: absolute; top: -6px; inset-inline-start: -6px; min-width: 20px; height: 20px; padding: 0 5px; border-radius: 10px; background: var(--red, #9b1c1c); color: #fff; font-size: 11.5px; line-height: 20px; text-align: center; box-shadow: 0 0 0 2px var(--paper, #fff); }
.ypi-face { position: relative; width: 64px; height: 64px; border-radius: 12px; display: grid; place-items: center; text-decoration: none; }
.ypi-face img { border-radius: 12px; }
.small .ypi-face { width: 52px; height: 52px; }
.ypi-face img { width: 100%; height: 100%; object-fit: cover; display: block; }
.ypi-face i { font-style: normal; font-size: 30px; filter: drop-shadow(0 1px 1px rgba(0, 0, 0, .2)); }
.ypi-bd { display: grid; gap: 3px; min-width: 0; }
.ypi-h { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; min-width: 0; }
.ypi-name { font-weight: 700; font-size: 16px; color: var(--ink); text-decoration: none; overflow-wrap: anywhere; }
.ypi-name:hover { color: var(--red); }
.ymk, .yk { font-size: 11.5px; line-height: 1.5; padding: 0 6px; border-radius: 4px; white-space: nowrap; background: #eef0f4; color: #4b5563; }
.ymk.m-phone { background: #e6f4ec; color: #23784b; }
.ymk.m-claimed { background: #e8eefc; color: #3554a5; }
/* put in by the platform, not checked yet (YY63) */
.ymk.m-ops { background: #f3eefa; color: #5b3a8c; }
.ymk.m-store { background: var(--gold-soft, #fbe7b3); color: var(--red-deep, #7a1d14); }
.ymk.m-platform { background: var(--red, #9b1c1c); color: #fff; }
.yk.dim { background: #f3eee6; color: #8a7765; }
.ypi-where { color: var(--muted); font-size: 13px; overflow-wrap: anywhere; }
.ypi-line { margin: 0; font-size: 14px; color: #4a3a2e; overflow-wrap: anywhere; }
.ypi-foot { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; font-size: 12.5px; color: var(--muted); }
.ypi-foot b { font-weight: 600; }
.op-open { color: #23784b; }
.op-closed, .op-rest { color: #8a7765; }
.op-paused { color: #a15c07; }
.yl { background: #fbeee9; color: #a3412f; border-radius: 4px; padding: 0 5px; font-size: 11.5px; }
.dim { color: #a08f80; }
.bad { color: var(--red); }
.ypi-end { display: grid; justify-items: end; gap: 8px; }
.ypi-n { display: flex; gap: 10px; font-size: 12.5px; color: var(--muted); white-space: nowrap; }
.yb { display: inline-flex; align-items: center; gap: 4px; border: 1px solid #e0b9a8; background: #fff; color: var(--red); border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13.5px; cursor: pointer; white-space: nowrap; text-decoration: none; min-height: 0; }
.yb.solid { background: var(--red); border-color: var(--red); color: #fff; }
.yb:disabled { opacity: .55; cursor: default; }
.ypi-nums { display: grid; gap: 6px; margin-top: 6px; padding: 8px 10px; border: 1px solid #f0c9b9; border-radius: 10px; background: #fff8f4; }
.nm { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.nm b { font-size: 16px; letter-spacing: .02em; margin-inline-end: auto; }
.nm.msg b { font-size: 14px; }
.nm.msg span { font-size: 12.5px; color: var(--muted); }
@media (max-width: 520px) {
  .ypi { grid-template-columns: 52px minmax(0, 1fr); padding: 10px 12px; }
  .ypi-face { width: 52px; height: 52px; }
  .ypi-end { grid-column: 2; display: flex; align-items: center; justify-content: space-between; }
}
</style>
