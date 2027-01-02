<script setup lang="ts">
// A group order's page (docs/USER_GROUP_DESIGN.md §11.2, §12, mockup 05):
// who added what, the way to add one's own, and for its starter the way to
// order or cancel it. Once ordered: the order, and what each one owes the
// starter now ("原来" when a refund or a change moved it), every amount as
// the server gives it. The starter notes whose part they received.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { money, mn, t } from '../../i18n'
import { whenShort } from '../../groups'
import {
  cancelGroupOrder, closeGroupOrder, gorderError, gorderLine, groupOrder, markGroupPaid, putGuestOut, putOutOfGroupOrder, removeGroupLine, setGroupNick,
  type GOrderGuest, type GOrderLine, type GOrderPerson, type GOrderView,
} from '../../groupOrders'
import { gorderShows } from '../../gorderState'
import { savedRows } from '../../itemRows'
import { tick } from '../../tick'
import { checkoutPath, storePath } from '../../site'
import { customerWords } from '../../itemWords'
import ItemRows from '../ItemRows.vue'
import MePage from '../me/MePage.vue'
import './own.css'
import LevelBadge from '../../level/LevelBadge.vue'

const props = defineProps<{ id: string }>()
const router = useRouter()
const gid = computed(() => Number(props.id) || 0)
// error: why what was pressed failed; stale: why the page could not be read
const v = ref<GOrderView | null>(null), error = ref(''), stale = ref(''), busy = ref(false)
const cur = computed(() => v.value?.currency)
const live = computed(() => v.value?.state === 'open' || v.value?.state === 'closed')
const ordered = computed(() => gorderShows(v.value).ordered)
// the order was refused or cancelled: nobody owes anything
const dead = computed(() => gorderShows(v.value).dead)
// on a treat the amounts are its starter's alone (FX10; the server sends 0)
const hidden = computed(() => !!v.value?.treat && !v.value.starter)
const rows = (l: GOrderLine) => savedRows({ options: l.options ?? [], note: l.note, note_tags: l.note_tags }, customerWords(cur.value))

async function load() {
  // the reason a press failed stays until the next one (review d70f746 F19-15)
  try { v.value = await groupOrder(gid.value); stale.value = '' } catch (e) { stale.value = gorderError(e) }
}
// while it moves (people add, the order goes on), read again every 15 seconds the page is seen
let timer = 0
onMounted(async () => {
  await load()
  timer = window.setInterval(() => { if (document.visibilityState === 'visible' && !busy.value && v.value && (live.value || ordered.value)) void load() }, 15000)
})
onBeforeUnmount(() => clearInterval(timer))

async function act(fn: () => Promise<GOrderView>): Promise<boolean> {
  if (busy.value) return false
  busy.value = true; error.value = ''
  try { v.value = await fn(); return true } catch (e) { error.value = gorderError(e); await load(); return false } finally { busy.value = false }
}
// the store's page and its checkout, told which group order they are for
const slug = computed(() => v.value?.slug ?? '')
function addMine() { if (slug.value) void router.push({ path: storePath(slug.value), query: { gorder: gid.value } }) }
async function toCheckout() {
  if (!v.value || !slug.value) return
  if (v.value.state === 'open') {
    if (!window.confirm(t('ug.go.close_ask'))) return
    if (!(await act(() => closeGroupOrder(gid.value)))) return
  }
  void router.push({ path: checkoutPath(slug.value), query: { gorder: gid.value } })
}
async function cancel() {
  if (window.confirm(t('ug.go.cancel_ask'))) await act(() => cancelGroupOrder(gid.value))
}
async function remove(l: GOrderLine) {
  if (l.id && window.confirm(t('ug.go.remove_ask', { name: mn(l) }))) await act(() => removeGroupLine(gid.value, l.id!))
}
async function paid(p: GOrderPerson, on: boolean) {
  if (!p.starter) await act(() => markGroupPaid(gid.value, p.pos, on))
}
// out of a group (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX5–FX7)
const title = computed(() => !v.value ? '' : v.value.group_name ? t('ug.go.page_from', { group: v.value.group_name }) : t('ug.go.page_alone', { name: v.value.starter_name }))
const back = computed(() => v.value?.group_id ? `/groups/${v.value.group_id}` : v.value?.slug ? storePath(v.value.slug) : '/me/messages')
async function putOut(p: GOrderPerson) {
  if (window.confirm(t('ug.go.out_ask', { name: p.name }))) await act(() => putOutOfGroupOrder(gid.value, p.pos))
}
async function guestOut(g: GOrderGuest) {
  if (window.confirm(t('ug.go.out_ask', { name: g.name }))) await act(() => putGuestOut(gid.value, g.id))
}
async function rename() {
  const n = window.prompt(t('ug.go.nick_ask'), v.value?.my_nick ?? '')
  if (n != null && n.trim() && n.trim() !== v.value?.my_nick) await act(() => setGroupNick(gid.value, n.trim()))
}
</script>

<template>
  <MePage class="ug-page" :title="t('ug.go.title')" :back="back" active="messages" layout="narrow">
    <div v-if="error || stale" class="banner bad" data-testid="gop-error">{{ error || stale }}</div>
    <template v-if="v">
      <div class="card gop-head" data-testid="gop" :data-state="v.state">
        <div class="gop-store">
          <img v-if="v.logo" :src="v.logo" alt="" /><span v-else class="goc-ph">{{ [...v.store][0] }}</span>
          <span class="ugs-two"><b>{{ v.store }}</b><small data-testid="gop-from">{{ title }} · {{ t('ug.go.way_' + v.service_type) }}<template v-if="v.place"> · {{ t('ug.go.place', { place: v.place }) }}</template></small></span>
        </div>
        <div v-if="v.treat && !dead" class="gop-treat" data-testid="gop-treat">🎁 {{ v.starter ? t('ug.go.treat_you') : t('ug.go.treat_line', { name: v.starter_name }) }}<template v-if="v.cap"> · {{ t('ug.go.cap_line', { amt: money(v.cap, cur) }) }}</template></div>
        <p v-if="v.note" class="gop-note">{{ v.note }}</p>
        <div class="gop-state" data-testid="gop-state">{{ gorderLine(v, whenShort) }}</div>
        <small v-if="v.void_at && v.starter" class="muted" data-testid="gop-void">{{ t('ug.go.void_at', { time: whenShort(v.void_at) }) }}</small>
        <small v-if="v.state === 'open' && !v.can_add" class="muted" data-testid="gop-left">{{ t('ug.go.no_add') }}</small>
        <div v-if="live && v.my_nick && (v.can_add || v.mine)" class="gop-nick small" data-testid="gop-nick">{{ t('ug.go.my_nick', { name: v.my_nick }) }}
          <button type="button" class="btn link small" :disabled="busy" data-testid="gop-rename" @click="rename">{{ t('ug.go.nick_change') }}</button></div>
      </div>

      <!-- the order, once placed -->
      <div v-if="v.order" class="card gop-order" data-testid="gop-order">
        <div class="row between"><b>{{ t('ug.go.order_no', { no: v.order.public_no }) }}</b><span class="ug-tag" data-testid="gop-order-status">{{ t(v.order.awaiting_payer && v.order.status === 'pending_acceptance' ? 'ug.go.waits_payer' : 's.' + v.order.status) }}</span></div>
        <div v-if="!hidden" class="gop-sum"><span>{{ t('ug.go.order_total', { amt: money(v.order.total, cur) }) }}</span>
          <span v-if="v.order.refunded" data-testid="gop-refunded">{{ t('ug.go.refunded', { amt: money(v.order.refunded, cur) }) }}</span></div>
        <p v-if="dead" class="small muted" data-testid="gop-dead">{{ t('ug.go.dead') }}</p>
        <div v-else-if="v.treat" class="gop-mine" data-testid="gop-due">{{ v.starter ? t('ug.go.treat_you') : t('ug.go.treat_line', { name: v.starter_name }) }}</div>
        <div v-else-if="v.due != null" class="gop-mine" data-testid="gop-due">{{ t(v.starter ? 'ug.go.owed_you' : 'ug.go.you_owe', { amt: money(v.due, cur) }) }}</div>
        <router-link v-if="v.order.token" class="btn small" :to="`/o/${v.order.token}`" data-testid="gop-see-order">{{ t('ug.go.see_order') }}</router-link>
      </div>

      <!-- the people and what each added -->
      <div v-for="p in v.people_list" :key="p.pos" class="card gop-person" data-testid="gop-person" :data-me="p.me || null">
        <div class="gop-who">
          <span class="ug-face">{{ [...p.name][0] }}</span>
          <span class="gop-name"><b>{{ p.name }}</b><LevelBadge :lv="p.lv" /><i v-if="p.starter" class="ug-role owner">{{ t('ug.go.starter') }}</i><i v-if="p.me" class="ug-tag">{{ t('ix.me') }}</i></span>
          <span v-if="ordered && !dead && v.treat" class="gop-amt" data-testid="gop-person-due">
            <b v-if="p.spent != null">{{ t('ug.go.spent', { amt: money(p.spent, cur) }) }}</b>
          </span>
          <span v-else-if="ordered && !dead" class="gop-amt" data-testid="gop-person-due">
            <b>{{ t(p.starter ? 'ug.go.own_part' : 'ug.go.due', { amt: money(p.due, cur) }) }}</b>
            <small v-if="p.was != null" data-testid="gop-person-was">{{ t('ug.go.was', { amt: money(p.was, cur) }) }}</small>
          </span>
          <span v-else-if="!ordered && p.lines.length && (!hidden || p.me)" class="gop-amt"><b>{{ t('ug.go.sub', { amt: money(p.subtotal, cur) }) }}</b></span>
        </div>
        <button v-if="live && v.starter && !p.starter" type="button" class="btn link small gop-out" :disabled="busy" data-testid="gop-out" @click="putOut(p)">{{ t('ug.go.out') }}</button>
        <p v-if="!p.lines.length" class="small muted">{{ t('ug.go.none_yet') }}</p>
        <div v-for="(l, k) in p.lines" :key="l.id || k" class="gop-line" :class="{ off: l.gone }" data-testid="gop-line">
          <div class="gop-l1">
            <span class="nm"><span class="t">{{ mn(l) }}</span><i v-if="l.gift" class="ug-tag new">{{ t('ug.go.gift') }}</i><i v-if="l.gone" class="ug-tag bad">{{ t('ug.go.gone') }}</i>
              <i v-else-if="l.back" class="ug-tag bad">{{ t('ug.go.back_n', { n: l.back }) }}</i></span>
            <span class="qty">×{{ l.qty }}</span>
            <span v-if="!hidden || p.me && !ordered" class="amt" data-testid="gop-line-amt">{{ money(l.line_total, cur) }}</span>
            <button v-if="live && v.starter && l.id" type="button" class="btn link small" :disabled="busy" data-testid="gop-remove" @click="remove(l)">{{ t('ug.go.remove') }}</button>
          </div>
          <ItemRows :rows="rows(l)" tid="gop" />
        </div>
        <div v-if="ordered && !dead && !v.treat" class="gop-split">
          <small class="muted" data-testid="gop-split">{{ t('ug.go.split', { goods: money(p.goods, cur), share: money(p.share, cur) }) }}</small>
          <label v-if="v.starter && !p.starter" class="gop-paid"><input type="checkbox" :checked="!!p.paid" :disabled="busy" data-testid="gop-paid"
            @change="tick($event, on => paid(p, on), () => !!v?.people_list.find(x => x.pos === p.pos)?.paid)" />{{ t('ug.go.paid') }}</label>
          <small v-else-if="p.me && p.paid" class="gop-got" data-testid="gop-paid-me">✓ {{ t('ug.go.paid_you') }}</small>
        </div>
      </div>

      <div v-if="v.came?.length" class="card gop-came" data-testid="gop-came">
        <small class="muted">{{ t('ug.go.came') }}</small>
        <div v-for="g in v.came" :key="g.id" class="row between"><span>{{ g.name }}</span>
          <button type="button" class="btn link small" :disabled="busy" data-testid="gop-guest-out" @click="guestOut(g)">{{ t('ug.go.out') }}</button></div>
      </div>

      <div v-if="!ordered && !hidden" class="card gop-total">
        <b data-testid="gop-subtotal">{{ t('ug.go.total_now', { amt: money(v.subtotal, cur) }) }}</b>
        <small class="muted">{{ t('ug.go.total_hint') }}</small>
      </div>
      <p v-else-if="!dead && !v.treat" class="note">{{ t('ug.go.split_hint') }}{{ t('ug.go.pay_self') }}</p>

      <div v-if="live" class="gop-acts">
        <button v-if="v.can_add" type="button" class="btn" :class="{ primary: !v.starter }" :disabled="busy" data-testid="gop-add" @click="addMine">{{ t(v.mine || v.my_items.length ? 'ug.go.change_mine' : 'ug.go.add_mine') }}</button>
        <button v-if="v.starter" type="button" class="btn primary" :disabled="busy || !v.subtotal" data-testid="gop-checkout" @click="toCheckout">{{ t('ug.go.to_checkout') }}</button>
        <router-link v-if="v.starter && v.state === 'open'" class="btn" :to="`/group-orders/${gid}/invite`" data-testid="gop-invite">{{ t('ug.go.invite') }}</router-link>
        <button v-if="v.starter" type="button" class="btn link" :disabled="busy" data-testid="gop-cancel" @click="cancel">{{ t('ug.go.cancel') }}</button>
      </div>
    </template>
  </MePage>
</template>

<style>
.gop-head, .gop-order, .gop-person, .gop-total { display: grid; gap: 8px; }
.gop-store { display: flex; align-items: center; gap: 10px; min-width: 0; }
.gop-store img, .gop-store .goc-ph { width: 44px; height: 44px; border-radius: 10px; object-fit: cover; flex: none; }
.goc-ph { display: grid; place-items: center; background: #ead9cc; color: #6b5a4c; font-weight: 700; }
.gop-note { margin: 0; overflow-wrap: anywhere; }
.gop-state { font-weight: 600; }
.gop-came { display: grid; gap: 6px; }
.gop-treat { font-weight: 600; color: var(--red); }
.gop-nick { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; color: var(--muted); }
.gop-out { justify-self: end; margin-top: -6px; }
.gop-sum { display: flex; flex-wrap: wrap; gap: 4px 14px; font-size: 14px; font-variant-numeric: tabular-nums; }
.gop-mine { font-size: 17px; font-weight: 700; color: var(--red); font-variant-numeric: tabular-nums; }
.gop-order .btn { justify-self: start; }
.gop-who { display: flex; align-items: center; gap: 10px; min-width: 0; }
.gop-name { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; } .gop-name b { font-weight: 600; overflow-wrap: anywhere; }
.gop-amt { flex: none; display: grid; justify-items: end; font-variant-numeric: tabular-nums; } .gop-amt small { color: var(--muted); font-size: 12px; text-decoration: line-through; }
.gop-line { border-top: 1px solid var(--line); padding-top: 8px; display: grid; gap: 2px; }
.gop-line.off .nm .t, .gop-line.off .amt { text-decoration: line-through; color: var(--muted); }
.gop-l1 { display: flex; align-items: baseline; gap: 8px; }
.gop-l1 .nm { flex: 1; min-width: 0; overflow-wrap: anywhere; display: flex; flex-wrap: wrap; gap: 2px 6px; align-items: center; }
.gop-l1 .qty { flex: none; color: var(--muted); } .gop-l1 .amt { flex: none; font-variant-numeric: tabular-nums; }
.gop-split { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 12px; border-top: 1px dashed var(--line); padding-top: 8px; }
.gop-paid { display: inline-flex; align-items: center; gap: 6px; font-size: 14px; cursor: pointer; }
.gop-got { color: #2e7d32; font-size: 13px; }
.gop-acts { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; padding: 10px 0 calc(10px + env(safe-area-inset-bottom)); }
</style>
