<script setup lang="ts">
// 请谁帮忙付 (docs/PAY_FOR_ME_DESIGN.md §4.1, §6, mockups 01 ② and 05): the
// friends and groups a request can go to, with a few words; or its link, to
// WeChat, WhatsApp, LINE, the clipboard or as a QR code. An order the store
// has is asked for with the first one sent. The server checks who may be asked.
import { computed, onMounted, ref } from 'vue'
import { money, t } from '../../i18n'
import { avatarOf } from '../../face'
import { inviteQR } from '../../ownGroups'
import { whenShort } from '../../groups'
import {
  PAY_NOTE_MAX, askPay, newPayLink, payAskPeople, payForError, payLink, sendPayAsk, type FriendPay, type PayAsk, type PayAskPeople,
} from '../../payFor'
import type { Order } from '../../types'
import GroupAva from '../groups/GroupAva.vue'

const props = defineProps<{ token: string; store: string; amount: number; currency: string; pay: FriendPay; outside?: boolean }>()
// changed: the order as it is now; moved: it is to be read again
const emit = defineEmits<{ close: []; changed: [o: Order]; moved: [] }>()

const ask = ref<PayAsk | undefined>(props.pay.ask)
const people = ref<PayAskPeople | null>(null)
const q = ref(''), note = ref(ask.value?.note ?? ''), busy = ref(false), error = ref(''), say = ref('')
type Pick = { handle?: string; group?: number; name: string }
const to = ref<Pick | null>(null)
const sent = ref<(Pick & { path: string }) | null>(null)
const view = ref<'people' | 'link'>('people')
const qr = ref('')
const url = computed(() => ask.value?.code ? payLink(ask.value.code) : '')
const words = computed(() => t('dfc.ln.words', { store: props.store, s: money(props.amount, props.currency) }))

onMounted(async () => {
  if (props.outside) void showLink()
  try { people.value = await payAskPeople() } catch (e) { people.value = { friends: [], groups: [] }; error.value = payForError(e) }
})
const has = (name: string) => name.toLowerCase().includes(q.value.trim().toLowerCase())
const friends = computed(() => (people.value?.friends ?? []).filter(f => has(f.name)))
const groups = computed(() => (people.value?.groups ?? []).filter(g => has(g.name)))
const nobody = computed(() => !!people.value && !people.value.friends.length && !people.value.groups.length)
const sentTo = (handle?: string, group?: number) => props.pay.sends.some(s => group ? s.group_id === group : !!handle && !!s.chat && s.friend?.handle === handle)
const pic = (f: { handle?: string; avatar?: boolean; name: string }) => avatarOf({ kind: 'customer', ...f })
const tone = (s: string) => 't' + [...s].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
function tell(s: string) { say.value = s; window.setTimeout(() => { if (say.value === s) say.value = '' }, 3000) }

// an order the store has gets its request with the first one it goes to
async function asked(): Promise<PayAsk> {
  if (ask.value && ask.value.status !== 'ended' && ask.value.status !== 'expired') return ask.value
  const o = await askPay(props.token, note.value.trim())
  ask.value = o.friend_pay?.ask
  emit('changed', o)
  return ask.value!
}
async function act(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await fn() } catch (e) { error.value = payForError(e, props.currency) } finally { busy.value = false }
}
const send = () => act(async () => {
  const who = to.value
  if (!who) return
  await asked()
  const r = await sendPayAsk(props.token, { handle: who.handle, group: who.group }, note.value.trim())
  sent.value = { ...who, path: r.group ? `/groups/${r.group}` : `/me/chats/${r.thread}` }
  emit('moved')
})

// ---- elsewhere ----
const draw = async () => { qr.value = url.value ? await inviteQR(url.value, 440) : '' }
const showLink = () => act(async () => { await asked(); await draw(); view.value = 'link' })
async function copyText() {
  try { await navigator.clipboard.writeText(`${words.value} ${url.value}`); tell(t('dfc.ln.copied')) } catch { view.value = 'link'; await draw() }
}
const copy = () => act(async () => { await asked(); await copyText() })
// the address is known only once the order was asked for: a window opened
// after waiting is stopped by the browser, so that one opens first
function out(make: (text: string) => string) {
  const w = url.value ? null : window.open('', '_blank')
  void act(async () => {
    try {
      await asked()
      const to = make(encodeURIComponent(`${words.value} ${url.value}`))
      if (w) { w.opener = null; w.location.href = to } else window.open(to, '_blank', 'noopener')
    } catch (e) { w?.close(); throw e }
  })
}
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  try { await navigator.share({ text: words.value, url: url.value }) } catch (e) { if ((e as DOMException)?.name !== 'AbortError') await copyText() }
}
const reset = () => act(async () => {
  if (!window.confirm(t('dfc.ln.reset_ask'))) return
  const r = await newPayLink(props.token)
  ask.value = { ...ask.value!, code: r.code }
  await draw(); emit('moved'); tell(t('dfc.ln.reset_done'))
})
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet pfp" role="dialog" :aria-label="t('dfc.title')" data-testid="pay-people" :data-view="sent ? 'sent' : view">
      <div class="sheet-head row between">
        <b>{{ view === 'link' ? t('dfc.ln.title') : t('dfc.to.title', { s: money(amount, currency) }) }}</b>
        <button type="button" class="btn link" data-testid="pay-people-close" @click="emit('close')">{{ t('close') }}</button></div>

      <div v-if="sent" class="sheet-body pfp-done" data-testid="pay-people-sent">
        <span class="ok" aria-hidden="true">✓</span>
        <b>{{ t('dfc.to.done', { n: sent.name }) }}</b>
        <router-link class="btn primary block" :to="sent.path" data-testid="pay-people-chat">{{ t('dfc.to.see_chat') }}</router-link>
        <button type="button" class="btn block" data-testid="pay-people-more" @click="sent = null; to = null">{{ t('dfc.w.more') }}</button>
      </div>

      <div v-else-if="view === 'link'" class="sheet-body pfp-link">
        <img v-if="qr" class="qr" :src="qr" :alt="t('dfc.ln.qr')" data-testid="pay-link-qr" />
        <b>{{ t('dfc.ln.scan', { s: money(amount, currency) }) }}</b>
        <code data-testid="pay-link-url">{{ url }}</code>
        <div class="two">
          <button v-if="canShare" type="button" class="btn primary" data-testid="pay-link-share" @click="share">{{ t('dfc.ln.share') }}</button>
          <button type="button" class="btn" :class="{ primary: !canShare }" data-testid="pay-link-copy" @click="copyText">{{ t('dfc.ln.copy') }}</button>
        </div>
        <p class="small muted">{{ t('dfc.ln.safe') }}</p>
        <div v-if="error" class="banner bad small" data-testid="pay-people-error">{{ error }}</div>
        <button type="button" class="btn link" :disabled="busy" data-testid="pay-link-reset" @click="reset">{{ t('dfc.ln.reset') }}</button>
        <button v-if="!outside" type="button" class="btn link" data-testid="pay-link-back" @click="view = 'people'">{{ t('back') }}</button>
      </div>

      <template v-else>
        <div class="sheet-body pfp-body">
          <input v-if="people && !nobody" v-model="q" type="search" class="find" maxlength="30" :placeholder="t('dfc.to.search')" data-testid="pay-people-search" />
          <p v-if="!people" class="muted small">{{ t('loading') }}</p>
          <p v-else-if="nobody" class="muted small none" data-testid="pay-people-none">{{ t('dfc.to.none') }}</p>
          <p v-else-if="!friends.length && !groups.length" class="muted small">{{ t('dfc.to.not_found') }}</p>
          <div v-if="friends.length" class="lbl">{{ t('dfc.to.friends') }}</div>
          <button v-for="f in friends" :key="'f' + f.handle" type="button" class="who" role="radio" :aria-checked="to?.handle === f.handle" :class="{ on: to?.handle === f.handle }"
            data-testid="pay-friend" :data-name="f.name" @click="to = { handle: f.handle, name: f.name }">
            <img v-if="pic(f)" class="ava" :src="pic(f)" alt="" loading="lazy" /><span v-else class="ava ph" :class="tone(f.name)">{{ [...f.name][0] }}</span>
            <span class="grow"><b>{{ f.name }}</b><small>{{ [t(f.mutual ? 'dfc.to.mutual' : 'dfc.to.talked'), f.last_at ? whenShort(f.last_at) : '', sentTo(f.handle) ? t('dfc.to.sent') : ''].filter(Boolean).join(' · ') }}</small></span>
            <i class="dot" aria-hidden="true"></i></button>
          <div v-if="groups.length" class="lbl">{{ t('dfc.to.groups') }}</div>
          <button v-for="g in groups" :key="'g' + g.id" type="button" class="who" role="radio" :aria-checked="to?.group === g.id" :class="{ on: to?.group === g.id }"
            :disabled="sentTo('', g.id)" data-testid="pay-group" :data-name="g.name" @click="to = { group: g.id, name: g.name }">
            <GroupAva :name="g.name" :avatar="g.avatar" :faces="g.faces" :size="40" />
            <span class="grow"><b>{{ g.name }}</b><small>{{ t('dfc.to.group_n', { n: g.members }) }}<template v-if="sentTo('', g.id)"> · {{ t('dfc.to.sent') }}</template></small></span>
            <i class="dot" aria-hidden="true"></i></button>
        </div>
        <div class="sheet-foot pfp-foot">
          <label v-if="!nobody" class="note"><input v-model="note" :maxlength="PAY_NOTE_MAX" :placeholder="t('dfc.to.note_ph')" data-testid="pay-note" /><small>{{ [...note].length }}/{{ PAY_NOTE_MAX }}</small></label>
          <div v-if="error" class="banner bad small" data-testid="pay-people-error">{{ error }}</div>
          <button v-if="!nobody" type="button" class="btn primary block" :disabled="!to || busy" data-testid="pay-send" @click="send">{{ to ? t('dfc.to.send', { n: to.name }) : t('dfc.to.pick') }}</button>
          <div class="else">{{ t('dfc.to.else') }}</div>
          <div class="outs">
            <button type="button" :disabled="busy" data-testid="pay-out-wechat" @click="copy"><i style="background:#3fae49">微</i>{{ t('dfc.ln.wechat') }}</button>
            <button type="button" :disabled="busy" data-testid="pay-out-whatsapp" @click="out(x => 'https://wa.me/?text=' + x)"><i style="background:#2f9c6a">W</i>WhatsApp</button>
            <button type="button" :disabled="busy" data-testid="pay-out-line" @click="out(x => 'https://line.me/R/msg/text/?' + x)"><i style="background:#3fae49">L</i>LINE</button>
            <button type="button" :disabled="busy" data-testid="pay-out-copy" @click="copy"><i>🔗</i>{{ t('dfc.ln.copy') }}</button>
            <button type="button" :disabled="busy" data-testid="pay-out-qr" @click="showLink"><i>▦</i>{{ t('dfc.ln.qr') }}</button>
          </div>
        </div>
      </template>
      <div v-if="say" class="pfp-say" role="status" data-testid="pay-people-say">{{ say }}</div>
    </div>
  </div>
</template>

<style scoped>
.pfp { background: var(--paper, #fffdf8); position: relative; }
.pfp .btn { border-radius: 999px; }
.pfp-body { display: grid; gap: 4px; align-content: start; min-height: 120px; }
.find { width: 100%; box-sizing: border-box; border: 0; border-radius: 999px; background: #f3e9dc; padding: 9px 14px; font: inherit; font-size: 14px; margin-bottom: 4px; }
.lbl { color: var(--muted); font-size: 12px; margin-top: 8px; }
.none { line-height: 1.7; }
.who { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 56px; padding: 6px 2px; border: 0; border-bottom: 1px solid #f0e6d8; background: none; font: inherit; color: var(--ink); text-align: start; cursor: pointer; }
.who:disabled { opacity: .55; cursor: default; }
.who .grow { flex: 1; min-width: 0; display: grid; gap: 1px; }
.who b { font-weight: 600; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.who small { color: var(--muted); font-size: 12px; }
.ava { width: 40px; height: 40px; border-radius: 50%; object-fit: cover; flex: none; }
.ava.ph { display: grid; place-items: center; color: #fff; font-weight: 600; background: #6f8f3a; }
.ava.t1 { background: #2f6ea3; } .ava.t2 { background: #b4584a; } .ava.t3 { background: #8a6a2b; } .ava.t4 { background: #5d6fa8; } .ava.t5 { background: #3f8a7a; }
.dot { flex: none; width: 20px; height: 20px; border-radius: 50%; border: 1.5px solid #cdbda8; background: #fff; }
.on .dot { border: 6px solid var(--red, #9f2a1f); }
.pfp-foot { display: grid; gap: 10px; }
.note { display: flex; align-items: center; gap: 8px; border: 1px solid var(--line); border-radius: 10px; background: #fff; padding: 0 12px; }
.note input { flex: 1; min-width: 0; border: 0; outline: 0; background: none; padding: 10px 0; font: inherit; font-size: 15px; }
.note small { color: var(--muted); font-size: 12px; }
.else { text-align: center; color: var(--muted); font-size: 12px; }
.outs { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 4px; }
.outs button { display: grid; justify-items: center; gap: 4px; border: 0; background: none; font: inherit; font-size: 11px; color: var(--ink); cursor: pointer; padding: 0; overflow-wrap: anywhere; }
.outs i { width: 42px; height: 42px; border-radius: 50%; display: grid; place-items: center; background: #8a7c6c; color: #fff; font-style: normal; font-weight: 700; font-size: 17px; }
.pfp-done, .pfp-link { display: grid; gap: 10px; justify-items: center; text-align: center; }
.pfp-done .ok { width: 54px; height: 54px; border-radius: 50%; display: grid; place-items: center; background: #23784b; color: #fff; font-size: 28px; }
.pfp-link .qr { width: 220px; height: 220px; border-radius: 12px; border: 1px solid var(--line); }
.pfp-link code { font-size: 12px; color: #6b5a48; overflow-wrap: anywhere; user-select: all; }
.pfp-link .two { display: flex; gap: 10px; }
.pfp-link p { margin: 0; line-height: 1.6; }
.pfp-say { position: absolute; left: 50%; bottom: 110px; transform: translateX(-50%); background: rgba(30, 20, 14, .88); color: #fff; padding: 8px 16px; border-radius: 999px; font-size: 13px; max-width: calc(100% - 40px); }
</style>
