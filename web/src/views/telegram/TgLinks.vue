<script setup lang="ts">
// Inviting people on Telegram (docs/TELEGRAM_DESIGN.md §2, HT23, mockup 03):
// a link for one person with a note of who it is for, the public link with
// its QR code, and Telegram's own way of picking up to ten people.
import { computed, onMounted, ref } from 'vue'
import { intlTag, locale, t } from '../../i18n'
import { copyText } from '../../im/actions'
import {
  addTeleLink, dropTeleLink, resetTeleLink, teleError, teleHome, teleLinks, teleQR, TELE_REMARK_MAX, type TeleHome, type TeleLink,
} from '../../telegram'

const props = withDefaults(defineProps<{ base: string; side: 'customer' | 'store'; home: string; chat?: (id: number) => string; may?: boolean }>(), { may: undefined }) // home: where the bot is connected, '' when that stands beside it
const at = ref<TeleHome | null>(null), links = ref<TeleLink[]>([])
const error = ref(''), note = ref(''), busy = ref(false), remark = ref(''), made = ref<TeleLink | null>(null), qr = ref('')
const bot = computed(() => at.value?.bot ?? null)
const ready = computed(() => !!bot.value && (bot.value.state === 'on' || bot.value.state === 'paused'))
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }

async function load() {
  try {
    const [h, l] = await Promise.all([teleHome(props.base + '?lang=' + locale.value), teleLinks(props.base).catch(() => ({ links: [] }))])
    at.value = h; links.value = l.links
    qr.value = h.bot ? await teleQR(h.bot.link).catch(() => '') : ''
  } catch (e) { error.value = teleError(e) }
}
onMounted(load)
async function run(fn: () => Promise<unknown>) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await fn() } catch (e) { error.value = teleError(e) }
  await load()
  busy.value = false
}
const make = () => run(async () => { made.value = (await addTeleLink(props.base, remark.value.trim())).link; remark.value = '' })
const words = computed(() => t(props.side === 'store' ? 'tele.words_store' : 'tele.words'))
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function copy(url: string) { await copyText(url); say(t('tele.copied')) }
async function share(url: string) {
  if (!canShare) { await copy(`${words.value} ${url}`); return }
  try { await navigator.share({ text: words.value, url }) } catch (e) { if ((e as DOMException)?.name !== 'AbortError') await copy(url) }
}
async function reset() { if (confirm(t('tele.l2_reset_q'))) { await run(() => resetTeleLink(props.base)); if (!error.value) say(t('tele.reset_done')) } }
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
const ended = (l: TeleLink) => !l.used_at && !!l.expires_at && Date.parse(l.expires_at) < Date.now()
const said = (l: TeleLink) => l.used_at ? t('tele.used_by', { name: l.name || l.remark }) : ended(l) ? t('tele.ended') : `${t('tele.waiting_l')}${l.expires_at ? ' · ' + t('tele.until', { d: day(l.expires_at) }) : ''}`
</script>

<template>
  <div class="tl" data-testid="tele-links">
    <div v-if="error" class="banner bad" data-testid="tele-links-error">{{ error }}</div>
    <div v-if="!at" class="muted">{{ error ? '' : t('loading') }}</div>
    <div v-else-if="!ready && home" class="card"><p>{{ t('tele.e.TG_NO_BOT') }}</p><router-link class="btn primary" :to="home">{{ t('tele.title') }}</router-link></div>
    <template v-else-if="ready && bot">
      <section class="card" data-help="tele-link-one">
        <h3>{{ t('tele.l1') }}<em>{{ t('tele.best') }}</em></h3><p>{{ t('tele.l1_p') }}</p>
        <form class="tl-new" @submit.prevent="make"><input v-model="remark" :maxlength="TELE_REMARK_MAX" :placeholder="t(side === 'store' ? 'tele.remark_ph_store' : 'tele.remark_ph')" :aria-label="t('tele.remark')" data-testid="tele-link-remark" />
          <button class="btn primary" :disabled="busy || !remark.trim()" data-testid="tele-link-make">{{ t('tele.l1_go') }}</button></form>
        <div v-if="made" class="tl-made" data-testid="tele-link-made" :data-url="made.url"><b>{{ made.remark }}</b><span dir="ltr">{{ made.url.replace('https://', '') }}</span>
          <div><button type="button" class="btn small" @click="copy(made.url)">{{ t('tele.copy') }}</button><button type="button" class="btn small primary" data-testid="tele-link-share" @click="share(made.url)">{{ t('tele.share') }}</button></div></div>
        <ul v-if="links.length" class="tl-list">
          <li v-for="l in links" :key="l.id" data-testid="tele-link" :data-used="!!l.used_at"><span><b>{{ l.remark }}</b><small>{{ said(l) }}<template v-if="l.by"> · {{ l.by }}</template></small></span>
            <router-link v-if="l.chat_id && chat" class="btn small" :to="chat(l.chat_id)">{{ t('ix.view') }}</router-link>
            <template v-else-if="!l.used_at && !ended(l)"><button type="button" class="btn small" @click="copy(l.url)">{{ t('tele.copy') }}</button>
              <button type="button" class="btn link small" :disabled="busy" data-testid="tele-link-drop" @click="run(() => dropTeleLink(base, l.id))">{{ t('tele.l_drop') }}</button></template></li>
        </ul>
      </section>
      <section class="card">
        <h3>{{ t('tele.l2') }}</h3><p>{{ t('tele.l2_p') }}</p>
        <img v-if="qr" class="tl-qr" :src="qr" :alt="t('tele.qr')" data-testid="tele-link-qr" />
        <div class="tl-url"><span dir="ltr" data-testid="tele-link-public">{{ bot.link.replace('https://', '') }}</span><button type="button" @click="copy(bot.link)">{{ t('tele.copy') }}</button><button type="button" @click="share(bot.link)">{{ t('tele.share') }}</button></div>
        <button v-if="may !== false" type="button" class="btn link small" :disabled="busy" data-testid="tele-link-reset" @click="reset">{{ t('tele.l2_reset') }}</button>
      </section>
      <section v-if="side === 'customer'" class="card">
        <h3>{{ t('tele.l3') }}</h3><p>{{ t('tele.l3_p') }}</p>
        <a class="btn" :href="bot.invite_link" target="_blank" rel="noopener noreferrer" data-testid="tele-link-invite">{{ t('tele.l3_go') }}</a>
      </section>
      <p class="muted small tl-n">{{ t('tele.no_post') }}</p>
    </template>
    <div v-if="note" class="tl-toast" role="status" data-testid="tele-links-toast">{{ note }}</div>
  </div>
</template>

<style scoped>
.tl { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; align-content: start; }
.tl .card { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; justify-items: start; } .tl h3 { margin: 0; font-size: 15.5px; display: flex; align-items: center; gap: 8px; }
.tl h3 em { font-style: normal; font-size: 11.5px; font-weight: 500; color: #18794e; background: #e3f2e8; border-radius: 8px; padding: 2px 7px; }
.tl p { margin: 0; line-height: 1.6; color: #6b5a4c; font-size: 13.5px; }
.tl-new { display: flex; gap: 8px; width: 100%; } .tl-new input { flex: 1; min-width: 0; border: 1px solid #e3d5c3; border-radius: 999px; padding: 9px 14px; font: inherit; background: #fff; }
.tl-made { width: 100%; display: grid; gap: 4px; background: #f3f8fb; border-radius: 12px; padding: 10px 12px; } .tl-made span { font-size: 13px; color: #41637a; overflow-wrap: anywhere; } .tl-made div { display: flex; gap: 8px; justify-content: flex-end; }
.tl-list { list-style: none; margin: 0; padding: 0; width: 100%; } .tl-list li { display: flex; align-items: center; gap: 8px; padding: 9px 0; border-top: 1px solid var(--line, #eee); }
.tl-list li > span { flex: 1; min-width: 0; display: grid; } .tl-list b { font-weight: 600; font-size: 14px; overflow-wrap: anywhere; } .tl-list small { color: var(--muted); font-size: 12px; }
.tl-qr { width: 200px; height: 200px; justify-self: center; border-radius: 10px; }
.tl-url { width: 100%; display: flex; align-items: center; background: #f8f1e6; border-radius: 10px; padding: 3px 4px 3px 12px; font-size: 13px; } .tl-url span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tl-url button { border: 0; background: none; color: var(--red, #a02c20); font: inherit; padding: 8px 9px; cursor: pointer; white-space: nowrap; }
.tl-n { padding: 0 6px; }
.tl-toast { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
