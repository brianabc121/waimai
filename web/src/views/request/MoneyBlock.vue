<script setup lang="ts">
// A borrowing's or a claim's money (docs/STAFF_REQUEST_DESIGN.md §7, effect
// pictures 05, 06, 07): what was asked and how it comes back, the receipts
// with their photos (and a hint when one looks like another claim's), the
// word on each receipt while deciding, and once approved what was paid,
// what is still to be, and each payment with whether the person got it.
// The page does the moves: paying, cancelling, "收到了".
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob } from '../../api'
import { money, t, whenText } from '../../i18n'
import { dayText, type ReceiptCall, type StaffMove, type StaffRequest } from '../../requests'
import './moneyStrings'

// calls: the approver's word on each receipt, keyed by the receipt; the
// page sends them with "批准"
const props = defineProps<{ r: StaffRequest; side: 'office' | 'work'; calls?: Record<number, ReceiptCall>; busy?: boolean }>()
const emit = defineEmits<{ pay: []; cancel: [move: StaffMove]; answer: [move: StaffMove, got: boolean]; shoot: [receipt: number, file: File] }>()
const office = computed(() => props.side === 'office')
const cur = computed(() => props.r.money?.currency || props.r.currency)
const m = (v: number) => money(v, cur.value)
const a = computed(() => props.r.advance)
const mo = computed(() => props.r.money)
const receipts = computed(() => props.r.receipts ?? [])
const deciding = computed(() => office.value && !!props.calls && props.r.status === 'pending' && props.r.can_decide)
const sum = computed(() => receipts.value.reduce((s, x) => s + x.amount, 0))
const okSum = computed(() => receipts.value.reduce((s, x) => s + (callOf(x.id)?.ok ?? x.ok ?? true ? x.amount : 0), 0))
function callOf(id: number): ReceiptCall | undefined {
  if (!deciding.value) return undefined
  const c = props.calls!
  if (!c[id]) c[id] = { id, ok: true, note: '' }
  return c[id]
}
const dueText = (v: number) => v < 0 ? t('jc.b.owes', { n: m(-v) }) : v > 0 ? t('jc.b.owed', { n: m(v) }) : t('jc.b.even')

// the receipts' photos: fetched with the session, shown as object URLs
const urls = ref<Record<number, string>>({})
async function loadPhotos() {
  for (const x of receipts.value) {
    if (!x.photo || urls.value[x.id]) continue
    const path = office.value ? `/merchant/branches/${props.r.branch_id}/receipts/${x.id}/photo` : `/work/receipts/${x.id}/photo`
    try { urls.value[x.id] = await blob(path) } catch { /* gone */ }
  }
}
watch(receipts, loadPhotos, { immediate: true })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) URL.revokeObjectURL(u) })
const big = ref<string | null>(null)
// the person adds a photo to a receipt of a claim not decided yet
const mayShoot = computed(() => !office.value && props.r.mine && (props.r.status === 'pending' || props.r.status === 'returned'))
function shoot(id: number, e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (f) emit('shoot', id, f)
}
const moveState = (x: StaffMove) => x.cancelled_at ? 'cancelled' : x.kind === 'receive' ? '' : x.received_at ? 'got' : x.disputed_at ? 'disputed' : 'waiting'
const mayAnswer = (x: StaffMove) => !office.value && props.r.mine && x.kind !== 'receive' && !x.received_at && !x.disputed_at && !x.cancelled_at
const mayCancel = (x: StaffMove) => office.value && !!props.r.can_pay && x.kind !== 'receive' && !x.cancelled_at && !x.received_at
// what of an approved claim went against what the person owed (§7.2 "冲借款")
const against = computed(() => mo.value && props.r.kind === 'expense' && props.r.status === 'approved' ? mo.value.approved - mo.value.paid - mo.value.to_pay : 0)
</script>

<template>
  <div class="mb" data-testid="rq-money">
    <!-- borrowing: how much, how it comes back -->
    <div v-if="a" class="rq-tiles" data-testid="rq-advance">
      <div class="rq-tile">
        <span class="k">{{ t('jc.b.asked') }}</span>
        <b class="mb-big">{{ m(a.amount) }}</b>
      </div>
      <div class="rq-tile">
        <span class="k">{{ t('jc.b.repay') }}</span>
        <b>{{ t('jc.repay.' + a.repay) }}</b>
        <span class="s">{{ a.repay === 'payroll' && a.per_month ? t('jc.b.per_month', { n: m(a.per_month) }) + ' · ' : '' }}{{ a.by_day ? t('jc.b.by', { day: dayText(a.by_day) }) : '' }}</span>
      </div>
      <div v-if="mo && office" class="rq-tile">
        <span class="k">{{ t('jc.b.account') }}</span>
        <b :class="{ bad: mo.due < 0 }" data-testid="rq-due">{{ dueText(mo.due) }}</b>
        <span class="s">{{ t('jc.b.borrowed') }} {{ t('rq.b.times', { n: mo.borrowed }) }}<template v-if="mo.cap !== null"> · {{ t('jc.b.cap', { n: m(mo.cap) }) }}</template></span>
      </div>
    </div>

    <!-- a claim's receipts -->
    <div v-if="r.kind === 'expense'" class="mb-rc" data-testid="rq-receipts">
      <div class="row between"><b>{{ t('jc.b.receipts') }}</b>
        <span class="small" data-testid="rq-receipts-sum">{{ t('jc.b.sum', { sum: m(sum), ok: m(okSum) }) }}</span></div>
      <div v-for="x in receipts" :key="x.id" class="mb-r" :data-receipt="x.id" :class="{ off: (callOf(x.id)?.ok ?? x.ok) === false }">
        <button v-if="urls[x.id]" class="mb-thumb" @click="big = urls[x.id]"><img :src="urls[x.id]" alt="" /></button>
        <span v-else class="mb-thumb none small muted">{{ t('jc.b.no_photo') }}</span>
        <div class="grow mb-r-t">
          <div class="row between"><b>{{ m(x.amount) }}</b><span class="small muted">{{ dayText(x.day) }}</span></div>
          <div class="small">{{ t('jc.cat.' + x.category) }}<template v-if="x.vendor"> · {{ x.vendor }}</template></div>
          <div v-if="office && x.same.length" class="small bad" data-testid="rq-same">⚠ {{ t('jc.b.same', { list: x.same.join('、') }) }}</div>
          <div v-if="!deciding && x.ok === false" class="small bad">{{ t('jc.b.refused') }}<template v-if="x.note"> · {{ x.note }}</template></div>
          <div v-else-if="!deciding && x.ok === true && r.status === 'approved'" class="small ok">✓ {{ t('jc.b.ok') }}</div>
          <div v-if="deciding" class="mb-call">
            <label class="chk"><input type="radio" :name="'rc' + x.id" :checked="callOf(x.id)!.ok" data-call="ok" @change="callOf(x.id)!.ok = true" /> {{ t('jc.b.ok') }}</label>
            <label class="chk"><input type="radio" :name="'rc' + x.id" :checked="!callOf(x.id)!.ok" data-call="refuse" @change="callOf(x.id)!.ok = false" /> {{ t('jc.b.refuse') }}</label>
            <input v-if="!callOf(x.id)!.ok" v-model="callOf(x.id)!.note" maxlength="200" :placeholder="t('jc.b.refuse_ph')" data-testid="rq-refuse-why" />
          </div>
          <label v-if="mayShoot" class="btn small mb-shoot" data-testid="rq-receipt-photo">📷 {{ t(x.photo ? 'jc.f.photo_again' : 'jc.b.add_photo') }}
            <input type="file" accept="image/*" capture="environment" hidden @change="shoot(x.id, $event)" /></label>
        </div>
      </div>
    </div>

    <!-- once approved: paid, still to pay, each payment -->
    <div v-if="mo && r.status === 'approved'" class="mb-pay" data-testid="rq-paid">
      <div class="rq-tiles">
        <div class="rq-tile"><span class="k">{{ t('jc.b.approved') }}</span><b>{{ m(mo.approved) }}</b></div>
        <div class="rq-tile"><span class="k">{{ t('jc.b.paid') }}</span><b data-testid="rq-paid-n">{{ m(mo.paid) }}</b></div>
        <div class="rq-tile"><span class="k">{{ t('jc.b.to_pay') }}</span><b :class="{ bad: mo.to_pay > 0 }" data-testid="rq-to-pay">{{ m(mo.to_pay) }}</b>
          <span v-if="against > 0" class="s">{{ t('jc.b.against', { n: m(against) }) }}</span></div>
      </div>
      <button v-if="office && r.can_pay && mo.may_pay > 0" class="btn primary" :disabled="busy" data-testid="rq-pay" @click="emit('pay')">💵 {{ t('jc.b.pay') }}</button>
    </div>
    <div v-if="mo && mo.moves.length" class="mb-moves" data-testid="rq-moves">
      <b>{{ t('jc.b.moves') }}</b>
      <div v-for="x in mo.moves" :key="x.id" class="mb-move" :data-move="x.id" :data-state="moveState(x)">
        <div class="row between">
          <span><b :class="{ strike: x.cancelled_at }">{{ t('jc.move.' + x.kind) }} {{ m(x.amount) }}</b> · {{ t('jc.way.' + x.way) }}<template v-if="x.ref"> · {{ x.ref }}</template></span>
          <span v-if="moveState(x)" class="ox-pill" :class="{ ok: moveState(x) === 'got', bad: moveState(x) === 'disputed', warn: moveState(x) === 'waiting', plain: moveState(x) === 'cancelled' }">{{ t('jc.b.' + moveState(x)) }}</span>
        </div>
        <div class="small muted">{{ x.by }} · {{ whenText(x.at) }}<template v-if="x.note"> · {{ x.note }}</template></div>
        <div v-if="mayAnswer(x)" class="row mb-acts">
          <button class="btn primary small" :disabled="busy" data-testid="rq-got" @click="emit('answer', x, true)">{{ t('jc.b.got_it') }}</button>
          <button class="btn small" :disabled="busy" data-testid="rq-not-got" @click="emit('answer', x, false)">{{ t('jc.b.not_got') }}</button>
        </div>
        <button v-if="mayCancel(x)" class="btn link small" :disabled="busy" data-testid="rq-cancel-move" @click="emit('cancel', x)">{{ t('jc.b.cancel') }}</button>
      </div>
    </div>

    <div v-if="big" class="sheet-mask" @click="big = null"><img class="mb-bigimg" :src="big" alt="" /></div>
  </div>
</template>

<style scoped>
.mb { display: grid; gap: 10px; }
.rq-tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px; }
.rq-tile { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; min-width: 0; }
.rq-tile .k { font-size: 12.5px; color: var(--muted); }
.rq-tile b { font-size: 15px; overflow-wrap: anywhere; }
.rq-tile .s { font-size: 12.5px; color: var(--muted); }
.mb-big { font-size: 20px !important; }
.bad { color: var(--bad); } .ok { color: var(--ok); }
.mb-rc, .mb-moves { display: grid; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; }
.mb-r { display: flex; gap: 10px; padding: 8px 0; border-top: 1px solid #f0e6d8; align-items: flex-start; }
.mb-r.off { opacity: .6; }
.mb-r-t { display: grid; gap: 3px; min-width: 0; }
.mb-thumb { width: 64px; height: 64px; flex: none; border-radius: 8px; overflow: hidden; border: 1px solid var(--line); padding: 0; cursor: zoom-in; background: #f4ede3; }
.mb-thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
.mb-thumb.none { display: grid; place-items: center; text-align: center; padding: 4px; cursor: default; border-style: dashed; }
.mb-call { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; font-size: 13.5px; }
.mb-call input[type=text], .mb-call input:not([type]) { flex: 1 1 160px; min-width: 0; }
.mb-shoot { justify-self: start; }
.mb-pay { display: grid; gap: 8px; }
.mb-pay > .btn { justify-self: start; }
.mb-move { display: grid; gap: 4px; padding: 6px 0; border-top: 1px solid #f0e6d8; }
.mb-acts { gap: 8px; }
.mb-move > .btn.link { justify-self: start; padding: 0; }
.strike { text-decoration: line-through; color: var(--muted); }
.mb-bigimg { max-width: 94vw; max-height: 88vh; margin: auto; border-radius: 8px; }
</style>
