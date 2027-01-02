<script setup lang="ts">
// 扫码转账 (docs/PAY_FOR_ME_DESIGN.md §6, mockup 03 ②): the store's code of each
// online way, its holder and account, the screenshot, the number of the
// transfer. The server holds the order for the friend for ten minutes and is
// sent the amount the page showed: one that changed meanwhile is refused.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { locale, money, t, toMajor } from '../../i18n'
import { shrinkTo, unreadable } from '../../photo'
import { claimPay, payCodePic, payForError, sendPayProof, type PayAskPage } from '../../payFor'

// late: what they may still say they transferred once it is over (§8)
const props = defineProps<{ p: PayAskPage; amount: number }>()
const emit = defineEmits<{ sent: [p: PayAskPage]; moved: [] }>()
const cur = computed(() => props.p.currency)
const way = ref(0)
watch(() => props.p.ways, ws => { if (!ws.some(w => w.channel_id === way.value)) way.value = ws[0]?.channel_id ?? 0 }, { immediate: true })
const chosen = computed(() => props.p.ways.find(w => w.channel_id === way.value) ?? null)
const nameOf = (w: { name: string; names?: Record<string, string> }) => w.names?.[locale.value] || w.name
const src = computed(() => chosen.value ? payCodePic(props.p.code, chosen.value) : '')
const said = ref('')
function say(s: string) { said.value = s; window.setTimeout(() => { if (said.value === s) said.value = '' }, 2000) }
// the amount as one types it in the bank's app: digits and a point
const digits = computed(() => String(toMajor(props.amount)))
async function copy(s: string) { try { await navigator.clipboard.writeText(s); say(t('dfc.t.copied')) } catch { /* no clipboard: it is on the page */ } }

const shot = ref<Blob | null>(null), url = ref(''), due = ref(0), no = ref('')
const busy = ref(false), error = ref('')
function drop() { if (url.value) URL.revokeObjectURL(url.value); shot.value = null; url.value = '' }
onBeforeUnmount(drop)
async function picked(ev: Event) {
  const f = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!f) return
  error.value = ''
  // what was to pay when the screenshot was chosen: the page reads itself again
  const was = props.amount
  try {
    const b = await shrinkTo(f, 1600, 590 << 10) // the server takes a JPEG of at most 600 KB
    if (b.size > 590 << 10) { error.value = t('dfc.t.big'); return }
    drop(); shot.value = b; url.value = URL.createObjectURL(b); due.value = was
  } catch (e) { error.value = t(unreadable(e) ? 'dfc.t.unread' : 'dfc.t.big') }
}
async function send() {
  const to = chosen.value
  if (!to || !shot.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    const f = await sendPayProof(props.p.code, shot.value)
    const next = await claimPay(props.p.code, { channel_id: to.channel_id, proof_id: f.id, ref: no.value.trim(), amount: due.value })
    drop(); emit('sent', next)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'PAY_CHANGED') drop()
    error.value = payForError(e, cur.value); emit('moved')
  } finally { busy.value = false }
}
</script>

<template>
  <div class="ptr" data-testid="pay-transfer">
    <div class="card">
      <div class="top"><span><small>{{ t('dfc.t.send') }}</small><b data-testid="pay-transfer-amount">{{ money(amount, cur) }}</b></span>
        <span class="ways" role="radiogroup"><button v-for="w in p.ways" :key="w.channel_id" type="button" role="radio" :aria-checked="w.channel_id === way" :class="{ on: w.channel_id === way }"
          data-testid="pay-way" @click="way = w.channel_id"><img v-if="w.icon_url" :src="w.icon_url" alt="" />{{ nameOf(w) }}</button></span></div>
      <div v-if="chosen" class="code">
        <img :src="src" :alt="nameOf(chosen)" data-testid="pay-code" />
        <div><b>{{ p.store }}</b>
          <span v-if="chosen.holder" data-testid="pay-holder">{{ t('dfc.t.holder', { s: chosen.holder }) }}</span>
          <span v-if="chosen.account" data-testid="pay-account">{{ chosen.account }}</span>
          <a :href="src" :download="`${p.store}-${nameOf(chosen)}.png`" data-testid="pay-code-save">{{ t('dfc.t.save') }}</a>
          <button type="button" data-testid="pay-copy-amount" @click="copy(digits)">{{ t('dfc.t.copy') }}</button>
          <button v-if="chosen.account" type="button" @click="copy(chosen.account)">{{ t('dfc.t.copy_acct') }}</button>
          <small v-if="said" role="status">{{ said }}</small></div>
      </div>
    </div>
    <div class="card">
      <div class="row"><b>{{ t('dfc.t.proof') }}</b><small>{{ t('dfc.t.must') }}</small></div>
      <label class="shot"><img v-if="url" :src="url" alt="" data-testid="pay-shot" /><span v-else class="ph" aria-hidden="true">＋</span>
        <span><b>{{ t(url ? 'dfc.t.repick' : 'dfc.t.pick') }}</b><small>{{ t('dfc.t.private') }}</small></span>
        <input type="file" accept="image/*" hidden data-testid="pay-file" @change="picked" /></label>
      <input v-model="no" class="ref" maxlength="40" autocomplete="off" :placeholder="t('dfc.t.ref')" data-testid="pay-ref" />
    </div>
    <div v-if="error" class="banner bad" data-testid="pay-transfer-error">{{ error }}</div>
    <div class="pp-foot"><small>{{ t('dfc.t.note') }}</small>
      <button type="button" class="btn primary" :disabled="!shot || !chosen || busy" data-testid="pay-claim" @click="send">{{ t('dfc.t.done') }}</button></div>
  </div>
</template>

<style scoped>
.ptr { display: grid; gap: 10px; }
.top { display: flex; align-items: flex-end; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.top > span:first-child { display: grid; } .top small { color: var(--muted); font-size: 12px; }
.top b { font-size: 26px; color: var(--red); font-variant-numeric: tabular-nums; line-height: 1.2; }
.ways { display: flex; flex-wrap: wrap; gap: 8px; }
.ways button { display: inline-flex; align-items: center; gap: 6px; border: 1.5px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; }
.ways button.on { border-color: var(--red); color: var(--red); background: #fdf1ee; font-weight: 600; } .ways img { width: 18px; height: 18px; object-fit: contain; }
.code { display: flex; gap: 14px; margin-top: 12px; }
.code > img { width: 168px; height: 168px; object-fit: contain; border: 1px solid var(--line); border-radius: 10px; background: #fff; flex: none; }
.code > div { display: grid; gap: 5px; align-content: center; justify-items: start; min-width: 0; font-size: 14px; overflow-wrap: anywhere; }
.code a, .code button { border: 0; background: none; padding: 0; font: inherit; color: var(--red); cursor: pointer; text-align: start; }
.row { display: flex; justify-content: space-between; margin-bottom: 8px; } .row b { font-size: 15px; font-weight: 600; } .row small { color: var(--muted); }
.shot { display: flex; align-items: center; gap: 12px; border: 1px solid var(--line); border-radius: 12px; background: #fff; padding: 10px; cursor: pointer; }
.shot img, .shot .ph { width: 56px; height: 72px; border-radius: 6px; object-fit: cover; flex: none; border: 1px solid var(--line); }
.shot .ph { display: grid; place-items: center; font-size: 24px; color: #b9a793; }
.shot span:last-of-type { display: grid; gap: 2px; } .shot b { color: var(--red); font-weight: 600; } .shot small { color: var(--muted); font-size: 12px; }
.ref { width: 100%; box-sizing: border-box; margin-top: 10px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; font: inherit; font-size: 15px; background: #fff; }
@media (max-width: 380px) { .code > img { width: 140px; height: 140px; } }
</style>
