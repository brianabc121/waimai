<script setup lang="ts">
// The account's Telegram bot (docs/TELEGRAM_DESIGN.md §5.1, mockups 01 and
// 05), a customer's or a store's: what it is before one is connected, making
// one with the manager bot (a link on the phone, a QR code on a computer) or
// pasting the key of one they have, and after that its link and settings.
// The key goes to the server and never comes back (HT4, HT24).
import { computed, onMounted, ref, watch } from 'vue'
import { locale, t } from '../../i18n'
import { useEvery } from '../../live'
import { copyText } from '../../im/actions'
import { tick } from '../../tick'
import {
  checkTele, connectTele, dropTele, saveTele, startTeleSetup, teleError, teleHome, teleQR, teleSetup, type TeleCheck, type TeleHome, type TeleSetup,
} from '../../telegram'
import TgBadge from './TgBadge.vue'

const props = withDefaults(defineProps<{ base: string; side: 'customer' | 'store'; links: string; may?: boolean }>(), { may: undefined }) // links: where the invitations are, '' when they stand beside it
const emit = defineEmits<{ changed: [] }>()
const store = computed(() => props.side === 'store')
const say1 = (key: string) => t(store.value ? key + '_store' : key)

const home = ref<TeleHome | null>(null), error = ref(''), busy = ref(false), note = ref('')
const bot = computed(() => home.value?.bot ?? null)
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2500) }
async function load() {
  try { home.value = await teleHome(props.base + '?lang=' + locale.value); error.value = '' } catch (e) { error.value = teleError(e) }
}
onMounted(load)
async function run(fn: () => Promise<unknown>): Promise<boolean> {
  if (busy.value) return false
  busy.value = true; error.value = ''
  let ok = false
  try { await fn(); ok = true } catch (e) { error.value = teleError(e) }
  await load()
  busy.value = false
  if (ok) emit('changed')
  return ok
}

// ---- making one: a code of 10 minutes, scanned or opened here (HT2) ----
const setup = ref<TeleSetup | null>(null), qr = ref('')
const phone = typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches
async function make() {
  if (busy.value) return
  busy.value = true; error.value = ''; way.value = 'make'
  try {
    setup.value = await startTeleSetup(props.base)
    qr.value = setup.value.url ? await teleQR(setup.value.url).catch(() => '') : ''
    // on a phone straight to Telegram; the page waits here for the way back
    if (phone && setup.value.url) window.location.href = setup.value.url
  } catch (e) { error.value = teleError(e); setup.value = null; way.value = '' }
  busy.value = false
}
const waiting = computed(() => !!setup.value && (setup.value.state === 'new' || setup.value.state === 'opened'))
async function look() {
  const s = setup.value
  if (!s || !waiting.value) return
  try {
    const n = await teleSetup(props.base, s.code)
    if (setup.value !== s) return
    setup.value = { ...s, ...n, url: s.url }
    if (n.state === 'done') { setup.value = null; way.value = ''; await load(); say(t('tele.done')); emit('changed') }
  } catch { /* asked again in a moment */ }
}
useEvery(2500, () => { void look() })
const setupWhy = computed(() => setup.value?.why ? t('tele.e.' + setup.value.why) : t('tele.e.TG_UNREACHABLE'))

// ---- a key pasted: looked at first, then connected (HT3) ----
const way = ref<'' | 'make' | 'key'>('')
const key = ref(''), found = ref<TeleCheck | null>(null)
watch(key, () => { found.value = null })
async function check() {
  if (busy.value || !key.value.trim()) return
  busy.value = true; error.value = ''
  try { found.value = await checkTele(props.base, key.value.trim()) } catch (e) { error.value = teleError(e) }
  busy.value = false
}
async function connect() {
  const k = key.value.trim(), force = !!found.value?.elsewhere
  if (await run(() => connectTele(props.base, k, force))) { key.value = ''; found.value = null; way.value = ''; say(t('tele.done')) }
}

// ---- connected ----
const showQR = ref('')
async function code() { showQR.value = showQR.value ? '' : await teleQR(bot.value!.link).catch(() => '') }
async function copy() { await copyText(bot.value!.link); say(t('tele.copied')) }
const words = ref(''), writing = ref(false)
function edit() { words.value = bot.value?.greeting || home.value?.greeting || ''; writing.value = true }
async function saveWords() {
  const w = words.value.trim()
  if (await run(() => saveTele(props.base, { greeting: w === home.value?.greeting ? '' : w }))) writing.value = false
}
function drop() { if (bot.value && confirm(t('tele.drop_q', { name: bot.value.username }))) void run(() => dropTele(props.base)) }
const state = computed(() => bot.value?.state === 'on' && bot.value.trouble ? 'trouble' : bot.value?.state ?? '')
defineExpose({ load })
</script>

<template>
  <div class="tb" data-testid="tele-bot" :data-state="bot ? state : home ? 'none' : ''">
    <div v-if="error" class="banner bad" data-testid="tele-bot-error">{{ error }}</div>
    <div v-if="!home" class="muted">{{ error ? '' : t('loading') }}</div>
    <div v-else-if="home.stopped" class="card tb-p" data-testid="tele-bot-stopped">{{ t('tele.stopped_p') }}</div>
    <div v-else-if="!home.on && !bot" class="card tb-p" data-testid="tele-bot-off">{{ t('tele.off_p') }}</div>
    <template v-else>
      <!-- connected: whose, its link, and how it behaves -->
      <template v-if="bot && way === ''">
        <div v-if="!home.on" class="banner warn">{{ t('tele.off_p') }}</div>
        <section class="card tb-card">
          <div class="tb-bot"><TgBadge :name="bot.name" :size="52" /><span class="tb-who"><b data-testid="tele-bot-name">{{ bot.name }}</b><small><bdi dir="ltr">@{{ bot.username }}</bdi></small></span>
            <em class="tb-st" :class="state" data-testid="tele-bot-state">{{ t('tele.st.' + state) }}</em></div>
          <template v-if="bot.state === 'bad_token'">
            <p class="tb-p">{{ t('tele.stop_bad_token') }}</p>
            <button v-if="may !== false" type="button" class="btn primary big" data-testid="tele-bot-again" @click="way = 'key'">{{ t('tele.fix') }}</button>
          </template>
          <template v-else>
            <div v-if="links" class="tb-link"><span dir="ltr">{{ bot.link.replace('https://', '') }}</span><button type="button" data-testid="tele-bot-copy" @click="copy">{{ t('tele.copy') }}</button>
              <button type="button" data-testid="tele-bot-qr" @click="code">{{ t('tele.qr') }}</button></div>
            <img v-if="links && showQR" class="tb-qr" :src="showQR" :alt="t('tele.qr')" data-testid="tele-bot-qr-pic" />
            <router-link v-if="links" class="btn primary big" :to="links" data-testid="tele-bot-invite">{{ t('tele.invite') }}</router-link>
            <small v-if="bot.chats" class="muted tb-n">{{ t('tele.chats_n', { n: bot.chats }) }}</small>
          </template>
        </section>
        <template v-if="may !== false">
          <section class="card tb-rows tb-set" data-help="tele-set">
            <label v-if="!store"><span class="tb-two">{{ t('tele.where') }}<small>{{ t('tele.where_h') }}</small></span>
              <select class="v" :value="bot.strangers" :disabled="busy" data-testid="tele-bot-where" @change="run(() => saveTele(base, { strangers: ($event.target as HTMLSelectElement).value }))">
                <option value="requests">{{ t('tele.where_requests') }}</option><option value="chats">{{ t('tele.where_chats') }}</option></select></label>
            <label><span class="tb-two">{{ t('tele.greet') }}<small>{{ t('tele.greet_h') }}</small></span>
              <input type="checkbox" class="tb-sw" :checked="bot.greeting_on" :disabled="busy" data-testid="tele-bot-greet"
                @change="tick($event, on => run(() => saveTele(base, { greeting_on: on })), () => !!bot?.greeting_on)" /></label>
            <div v-if="bot.greeting_on" class="tb-greet">
              <template v-if="writing"><textarea v-model="words" rows="3" maxlength="300" data-testid="tele-bot-words"></textarea>
                <span class="tb-acts"><button type="button" class="btn small" @click="writing = false">{{ t('cancel') }}</button><button type="button" class="btn small primary" :disabled="busy" data-testid="tele-bot-words-save" @click="saveWords">{{ t('save') }}</button></span></template>
              <template v-else><q>{{ bot.greeting || home.greeting }}</q><button type="button" class="btn link small" data-testid="tele-bot-words-edit" @click="edit">{{ t('tele.greet_edit') }}</button></template>
            </div>
            <label v-if="bot.state === 'on' || bot.state === 'paused'"><span class="tb-two">{{ t('tele.pause') }}<small>{{ t('tele.pause_h') }}</small></span>
              <input type="checkbox" class="tb-sw" :checked="bot.state === 'paused'" :disabled="busy" data-testid="tele-bot-pause"
                @change="tick($event, on => run(() => saveTele(base, { paused: on })), () => bot?.state === 'paused')" /></label>
            <a href="https://t.me/BotFather" target="_blank" rel="noopener noreferrer"><span class="tb-two">{{ t('tele.face') }}<small>{{ t('tele.face_h') }}</small></span><span class="v">›</span></a>
            <button v-if="bot.state !== 'bad_token'" type="button" data-testid="tele-bot-newkey" @click="way = 'key'"><span>{{ t('tele.newkey') }}</span><span class="v">›</span></button>
          </section>
          <section class="card tb-rows">
            <button type="button" class="tb-bad" :disabled="busy" data-testid="tele-bot-drop" @click="drop"><span>{{ t('tele.drop') }}</span><span class="v">{{ t('tele.drop_h') }} ›</span></button>
          </section>
        </template>
        <p v-else class="muted small tb-p">{{ t('tele.no_rights') }}</p>
      </template>

      <!-- none yet: what it is, what it cannot do, and the two ways -->
      <template v-else-if="way === '' ">
        <section class="tb-intro">
          <span class="tb-sq"><svg viewBox="0 0 24 24" width="32" height="32" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M20.500 4 3.500 10.700l5 1.900M20.500 4l-2.800 15-9.200-6.400M20.500 4 8.500 12.600v6l3-3.700" /></svg></span>
          <h2>{{ t('tele.h') }}</h2><p>{{ say1('tele.p') }}</p>
        </section>
        <ul class="card tb-facts"><li>{{ say1('tele.f1') }}</li><li>{{ t('tele.f2') }}</li><li class="no">{{ t('tele.f3') }}</li></ul>
        <p v-if="home.before" class="banner info small" data-testid="tele-bot-before">{{ t('tele.before', { name: home.before }) }}</p>
        <div v-if="may === false" class="muted small tb-p">{{ t('tele.no_rights') }}</div>
        <div v-else class="tb-go">
          <template v-if="home.one_tap"><button type="button" class="btn primary big" :disabled="busy" data-testid="tele-bot-make" @click="make">{{ t('tele.one') }}</button><small class="muted">{{ t('tele.one_hint') }}</small></template>
          <small v-else class="muted">{{ t('tele.no_one') }}</small>
          <button type="button" class="btn big" :class="{ primary: !home.one_tap }" data-testid="tele-bot-have" @click="way = 'key'">{{ t('tele.have') }}</button>
        </div>
      </template>

      <!-- making one -->
      <section v-else-if="way === 'make'" class="card tb-make" data-testid="tele-bot-making" :data-step="setup?.state">
        <h2>{{ t('tele.make_h') }}</h2>
        <template v-if="waiting && setup">
          <div class="tb-two-col">
            <div v-if="qr" class="tb-code"><img :src="qr" :alt="t('tele.qr')" data-testid="tele-bot-make-qr" /><small class="muted">{{ t('tele.scan') }}</small></div>
            <ol><li><b>{{ t('tele.s1') }}</b><small>{{ t('tele.s1_h') }}</small></li><li><b>{{ t('tele.s2') }}</b><small>{{ t('tele.s2_h') }}</small></li><li><b>{{ t('tele.s3') }}</b><small>{{ t('tele.s3_h') }}</small></li></ol>
          </div>
          <a v-if="setup.url" class="btn big" :class="{ primary: phone }" :href="setup.url" target="_blank" rel="noopener noreferrer" data-testid="tele-bot-open">{{ t('tele.open') }}</a>
          <p class="tb-wait" role="status"><i aria-hidden="true"></i>{{ t(setup.state === 'opened' ? 'tele.waiting' : 'tele.waiting0') }}</p>
        </template>
        <template v-else-if="setup">
          <p class="banner warn" data-testid="tele-bot-make-why">{{ setup.state === 'over' ? t('tele.over') : setupWhy }}</p>
          <button type="button" class="btn primary big" :disabled="busy" data-testid="tele-bot-make-again" @click="make">{{ t('tele.again') }}</button>
        </template>
        <p v-else class="muted">{{ t('loading') }}</p>
        <button type="button" class="btn link" data-testid="tele-bot-back" @click="way = ''; setup = null">{{ t('back') }}</button>
      </section>

      <!-- a key pasted -->
      <form v-else class="card tb-key" data-testid="tele-bot-key" @submit.prevent="found ? connect() : check()">
        <h2>{{ t('tele.key_h') }}</h2><p class="tb-p">{{ t('tele.key_p') }}</p>
        <input v-model="key" type="password" autocomplete="off" spellcheck="false" maxlength="200" :placeholder="t('tele.key_ph')" :aria-label="t('tele.key_h')" data-testid="tele-bot-key-in" />
        <small class="muted">{{ t('tele.key_safe') }}</small>
        <template v-if="found"><p class="tb-found" data-testid="tele-bot-found">{{ t('tele.key_is', { name: found.name, user: found.username }) }}</p>
          <p v-if="found.elsewhere" class="banner warn" data-testid="tele-bot-else">{{ t('tele.key_else') }}</p></template>
        <button class="btn primary big" :disabled="busy || !key.trim()" data-testid="tele-bot-key-go">{{ t(found ? 'tele.key_go' : 'tele.key_check') }}</button>
        <button type="button" class="btn link" @click="way = ''; key = ''; found = null">{{ t('back') }}</button>
      </form>
    </template>
    <div v-if="note" class="tb-toast" role="status" data-testid="tele-bot-toast">{{ note }}</div>
  </div>
</template>

<style scoped>
.tb { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; align-content: start; }
.tb-p { margin: 0; line-height: 1.6; font-size: 14px; }
.tb-card { display: grid; gap: 12px; }
.tb-bot { display: flex; align-items: center; gap: 12px; }
.tb-who { flex: 1; min-width: 0; display: grid; }
.tb-who b { font-size: 16px; font-weight: 600; overflow-wrap: anywhere; } .tb-who small { color: var(--muted); font-size: 13px; }
.tb-st { flex: none; font-style: normal; font-size: 12px; border-radius: 10px; padding: 3px 9px; background: #e3f2e8; color: #18794e; }
.tb-st.paused, .tb-st.trouble { background: #fff3d6; color: #8a5a00; } .tb-st.bad_token, .tb-st.stopped { background: #fdeceb; color: #b42318; }
.tb-link { display: flex; align-items: center; gap: 4px; background: #f8f1e6; border-radius: 10px; padding: 4px 4px 4px 12px; font-size: 13px; min-width: 0; }
.tb-link span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tb-link button { flex: none; border: 0; background: none; color: var(--red, #a02c20); font: inherit; padding: 8px 10px; cursor: pointer; }
.tb-qr { width: 200px; height: 200px; justify-self: center; border-radius: 10px; background: #fff; }
.tb-n { text-align: center; }
.tb .btn.big { display: grid; place-items: center; text-align: center; text-decoration: none; }
.tb-rows { padding: 0 14px !important; }
.tb-rows > * { display: flex; align-items: center; gap: 10px; min-height: 48px; padding: 7px 0; border: 0; border-bottom: 1px solid var(--line, #eee); color: var(--ink, #3b2a20); width: 100%; margin: 0; background: none; font: inherit; font-size: 14px; text-align: start; text-decoration: none; cursor: pointer; }
.tb-rows > *:last-child { border-bottom: 0; }
.tb-rows .v { margin-inline-start: auto; color: var(--muted); min-width: 0; text-align: end; }
.tb-two { flex: 1; min-width: 0; line-height: 1.4; } .tb-two small { display: block; color: var(--muted); font-size: 12px; }
.tb-set > label:has(select) { flex-wrap: wrap; } .tb-set > label:has(select) .tb-two { flex: 1 1 180px; }
.tb-set select { max-width: 100%; min-width: 0; border: 0; background: none; font: inherit; font-size: 13px; }
.tb-greet { display: grid !important; gap: 8px; cursor: default; } .tb-greet q { quotes: none; color: #5b4a3a; line-height: 1.55; background: #f8f1e6; border-radius: 10px; padding: 9px 12px; white-space: pre-wrap; overflow-wrap: anywhere; }
.tb-greet textarea { width: 100%; font: inherit; border: 1px solid #e3d5c3; border-radius: 10px; padding: 9px 12px; resize: vertical; }
.tb-greet .btn.link { justify-self: start; }
.tb-acts { display: flex; justify-content: flex-end; gap: 8px; }
.tb-bad { color: var(--bad, #b42318) !important; }
.tb-sw { appearance: none; -webkit-appearance: none; flex: none; width: 46px; height: 26px; border-radius: 13px; background: #d9d2c8; position: relative; cursor: pointer; border: 0; padding: 0; margin: 0; }
.tb-sw::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; box-shadow: 0 1px 2px rgba(0, 0, 0, .2); }
.tb-sw:checked { background: var(--brand, #a02c20); } .tb-sw:checked::after { inset-inline-start: 23px; }
.tb-intro { display: grid; justify-items: center; text-align: center; gap: 8px; padding: 18px 8px 4px; }
.tb-intro h2 { margin: 4px 0 0; font-size: 18px; } .tb-intro p { margin: 0; color: #6b5a4c; line-height: 1.6; max-width: 460px; }
.tb-sq { width: 62px; height: 62px; border-radius: 18px; background: #2a9bd6; color: #fff; display: grid; place-items: center; }
.tb-facts { list-style: none; margin: 0; display: grid; gap: 10px; }
.tb-facts li { position: relative; padding-inline-start: 28px; line-height: 1.5; }
.tb-facts li::before { content: '✓'; position: absolute; inset-inline-start: 0; top: 1px; width: 19px; height: 19px; border-radius: 50%; background: #e3f2e8; color: #18794e; font-size: 11px; display: grid; place-items: center; }
.tb-facts li.no::before { content: '!'; background: #fff3d6; color: #8a5a00; font-weight: 700; }
.tb-go { display: grid; gap: 8px; } .tb-go small { text-align: center; }
.tb-make, .tb-key { display: grid; gap: 12px; } .tb-make h2, .tb-key h2 { margin: 0; font-size: 17px; }
.tb-two-col { display: grid; gap: 16px; }
@media (min-width: 560px) { .tb-two-col:has(.tb-code) { grid-template-columns: 210px minmax(0, 1fr); align-items: center; } }
.tb-code { display: grid; justify-items: center; gap: 6px; } .tb-code img { width: 202px; height: 202px; border-radius: 10px; border: 1px solid #eadcc8; background: #fff; }
.tb-make ol { margin: 0; padding-inline-start: 20px; display: grid; gap: 12px; } .tb-make li { line-height: 1.45; } .tb-make li b { font-weight: 600; } .tb-make li small { display: block; color: var(--muted); font-size: 12.5px; }
.tb-wait { margin: 0; display: flex; align-items: center; justify-content: center; gap: 8px; color: #6b5a4c; font-size: 13.5px; }
.tb-wait i { width: 14px; height: 14px; border-radius: 50%; border: 2px solid #e3d5c3; border-top-color: #2a9bd6; animation: tb-spin 1s linear infinite; }
@keyframes tb-spin { to { transform: rotate(360deg); } }
.tb-key input { border: 1px solid #e3d5c3; border-radius: 10px; padding: 11px 12px; font: inherit; background: #fff; }
.tb-found { margin: 0; font-weight: 600; overflow-wrap: anywhere; }
.tb-toast { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
