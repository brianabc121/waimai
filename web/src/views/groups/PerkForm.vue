<script setup lang="ts">
// The fields of a perk (docs/CUSTOMER_GROUP_DESIGN.md §10.2–10.4, mockup
// 08): a group coupon like the store page's coupons, a rush that opens some
// minutes after it is sent, a poll of 2 to 6 answers (words, or the brand's
// products), a pre-order relay of 1 to 6 goods (§10.5). The perks page sends
// it now; the calendar sends it later (a relay only now).
import { ref } from 'vue'
import { t } from '../../i18n'
import { GIFT_KINDS, type PerkKind } from '../../groups'
import type { CardRef, CardView } from '../../cards'
import CardPicker from '../chat/CardPicker.vue'
import type { PerkDraft } from './perkDraft'
import './perkWords'

// tz: the store's time zone; the times here are on its clock (review 5b80f72 F10b-13)
const props = defineProps<{ kind: PerkKind; bid: number; brand: number; maxPolls?: number; tz?: string }>()
const f = defineModel<PerkDraft>({ required: true })

const STARTS = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440]
const HOURS = [1, 3, 6, 12, 24, 48, 72, 168]
const span = (m: number) => m < 60 ? t('grpd.pk.mins', { n: m }) : t('grpd.pk.hours', { n: m / 60 })
function opensAt() {
  const at = new Date(Date.now() + f.value.starts_in * 60_000), o: Intl.DateTimeFormatOptions = { month: 'numeric', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' }
  try { return at.toLocaleString(undefined, { ...o, timeZone: props.tz || undefined }) } catch { return at.toLocaleString(undefined, o) }
}

// a product as an answer, or the relay's goods (picking is then -2)
const picking = ref(-1)
function picked(refs: CardRef[], _note: string, views: CardView[]) {
  const i = picking.value
  picking.value = -1
  if (i === -2) {
    for (const r of refs.filter(x => x.k === 'item')) {
      const v = views.find(x => x.k === 'item' && x.id === r.id)
      if (f.value.goods.length < 6 && !f.value.goods.some(g => g.item_id === r.id)) f.value.goods.push({ item_id: r.id, text: v?.name ?? '#' + r.id, pic: v?.pic, price: v?.price })
    }
    return
  }
  const r = refs.find(x => x.k === 'item'), v = views.find(x => x.k === 'item')
  if (i < 0 || !r || !f.value.options[i]) return
  f.value.options[i] = { text: v?.name ?? f.value.options[i].text, item_id: r.id }
}
function addOption() { if (f.value.options.length < 6) f.value.options.push({ text: '' }) }
function dropOption(i: number) { if (f.value.options.length > 2) f.value.options.splice(i, 1) }
</script>

<template>
  <div class="pkf" :data-kind="props.kind">
    <template v-if="kind === 'coupon' || kind === 'rush'">
      <span class="l">{{ t('grpd.pk.kind') }}</span>
      <div class="pkf-kinds">
        <button v-for="k in GIFT_KINDS" :key="k" type="button" :class="{ on: f.kind === k }" :data-testid="'pkf-kind-' + k" @click="f.kind = k">{{ t('cp.kind.' + k) }}</button>
      </div>
      <span class="l">{{ t('grpd.pk.value') }}</span>
      <div><input v-model.number="f.value" type="number" min="0" step="0.01" required data-testid="pkf-value" /></div>
      <template v-if="f.kind !== 'store_free'">
        <span class="l">{{ t('grpd.pk.threshold') }}</span>
        <div><input v-model.number="f.threshold" type="number" min="0" step="0.01" data-testid="pkf-threshold" /> <span class="h">{{ t('grpd.pk.threshold_h') }}</span></div>
      </template>
      <span class="l">{{ t('grpd.pk.total') }}</span>
      <div><input v-model="f.total" type="number" min="1" :required="kind === 'rush'" data-testid="pkf-total" />
        <span class="h">{{ kind === 'rush' ? t('grpd.pk.total_rush') : t('grpd.pk.total_h') }}</span></div>
      <template v-if="kind === 'coupon'">
        <span class="l">{{ t('grpd.pk.per') }}</span>
        <div><input v-model="f.per" type="number" min="1" max="10" placeholder="1" data-testid="pkf-per" /></div>
      </template>
      <span class="l">{{ t('grpd.pk.days') }}</span>
      <div><input v-model.number="f.days" type="number" min="1" max="90" required data-testid="pkf-days" /></div>
      <template v-if="kind === 'rush'">
        <span class="l">{{ t('grpd.pk.starts_in') }}</span>
        <div><select v-model.number="f.starts_in" data-testid="pkf-starts"><option v-for="m in STARTS" :key="m" :value="m">{{ span(m) }}</option></select>
          <span class="h">{{ t('grpd.pk.opens_at', { t: opensAt() }) }}</span>
          <div class="h">{{ t('grpd.pk.starts_h') }}</div></div>
      </template>
      <span class="l">{{ t('grpd.pk.name') }}</span>
      <div><input v-model="f.name" maxlength="30" data-testid="pkf-name" /></div>
    </template>

    <template v-else-if="kind === 'relay'">
      <span class="l">{{ t('grpd.rl.title') }}</span>
      <div><input v-model="f.title" maxlength="40" required :placeholder="t('grpd.rl.title_ph')" data-testid="pkf-title" /></div>
      <span class="l">{{ t('grpd.rl.goods') }}</span>
      <div class="pkf-opts">
        <div v-for="(g, i) in f.goods" :key="g.item_id" class="pkf-opt pkf-good" data-testid="pkf-good">
          <img v-if="g.pic" :src="g.pic" alt="" /><span>{{ g.text }}</span>
          <button type="button" class="btn link small" :aria-label="t('close')" @click="f.goods.splice(i, 1)">×</button>
        </div>
        <div><button v-if="f.goods.length < 6" type="button" class="btn small" data-testid="pkf-add-good" @click="picking = -2">＋ {{ t('grpd.rl.add_goods') }}</button>
          <span class="h">{{ t('grpd.rl.goods_h') }}</span></div>
      </div>
      <span class="l">{{ t('grpd.rl.service') }}</span>
      <div class="pkf-kinds">
        <button v-for="sv in (['delivery', 'pickup'] as const)" :key="sv" type="button" :class="{ on: f.service === sv }" :data-testid="'pkf-service-' + sv" @click="f.service = sv">{{ t('grp.rl.' + sv) }}</button>
      </div>
      <span class="l">{{ t(f.service === 'pickup' ? 'grpd.rl.serve_pickup' : 'grpd.rl.serve_delivery') }}</span>
      <div><input v-model="f.serve" type="datetime-local" required data-testid="pkf-serve" /> <span class="h">{{ t('grpd.rl.serve_h') }}</span></div>
      <span class="l">{{ t('grpd.rl.ends') }}</span>
      <div><input v-model="f.ends" type="datetime-local" required data-testid="pkf-ends" /> <span class="h">{{ t('grpd.rl.ends_h') }}</span></div>
      <span class="l">{{ t('grpd.rl.cap') }}</span>
      <div><input v-model="f.cap" type="number" min="1" max="999" :placeholder="t('grpd.rl.cap_ph')" data-testid="pkf-cap" /> <span class="h">{{ t('grpd.rl.cap_h') }}</span></div>
    </template>

    <template v-else>
      <span class="l">{{ t('grpd.pk.question') }}</span>
      <div><input v-model="f.question" maxlength="100" required data-testid="pkf-question" /></div>
      <span class="l">{{ t('grpd.pk.options') }}</span>
      <div class="pkf-opts">
        <div v-for="(o, i) in f.options" :key="i" class="pkf-opt">
          <input v-model="o.text" maxlength="40" required :placeholder="t('grpd.pk.option_ph', { n: i + 1 })" data-testid="pkf-option" @input="o.item_id = undefined" />
          <button type="button" class="btn link small" :class="{ on: !!o.item_id }" @click="picking = i">{{ o.item_id ? '✓ ' : '' }}{{ t('grpd.pk.pick_item') }}</button>
          <button v-if="f.options.length > 2" type="button" class="btn link small" :aria-label="t('close')" @click="dropOption(i)">×</button>
        </div>
        <button v-if="f.options.length < 6" type="button" class="btn link small" data-testid="pkf-add-option" @click="addOption">{{ t('grpd.pk.add_option') }}</button>
      </div>
      <span class="l"></span>
      <label class="chk"><input v-model="f.multi" type="checkbox" data-testid="pkf-multi" /> {{ t('grpd.pk.multi_ok') }}</label>
      <span class="l">{{ t('grpd.pk.poll_hours') }}</span>
      <div><select v-model.number="f.hours" data-testid="pkf-hours"><option v-for="h in HOURS" :key="h" :value="h">{{ span(h * 60) }}</option></select></div>
      <span class="l"></span>
      <div class="h">{{ t('grpd.pk.poll_rules', { n: maxPolls ?? 3 }) }}</div>
    </template>

    <span class="l">{{ t('grpd.pk.note') }}</span>
    <div><textarea v-model="f.note" rows="2" maxlength="500" data-testid="pkf-note"></textarea></div>
    <CardPicker v-if="picking !== -1" mode="desk" :bid="bid" :brand="brand" post tab="item" @send="picked" @close="picking = -1" />
  </div>
</template>

<style>
.pkf { display: grid; grid-template-columns: 150px 1fr; gap: 10px 14px; align-items: center; }
.pkf .l { color: var(--muted); font-size: 14px; }
.pkf .h { color: #9a6a3a; font-size: 12.5px; margin-inline-start: 6px; }
.pkf div > .h:first-child { margin-inline-start: 0; }
.pkf input:not([type=checkbox]), .pkf select, .pkf textarea { max-width: 320px; width: 100%; }
.pkf input[type=number] { max-width: 160px; }
.pkf-kinds { display: flex; flex-wrap: wrap; gap: 6px; }
.pkf-kinds button { border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 6px 12px; font: inherit; cursor: pointer; }
.pkf-kinds button.on { border-color: var(--brand); color: var(--brand); background: var(--pink, #fde8e4); }
.pkf-opts { display: grid; gap: 6px; }
.pkf-opt { display: flex; gap: 6px; align-items: center; }
.pkf-opt .on { color: var(--brand); }
.pkf-good img { width: 32px; height: 32px; border-radius: 6px; object-fit: cover; }
.pkf-good span { flex: 1; min-width: 0; }
@media (max-width: 640px) { .pkf { grid-template-columns: 1fr; gap: 4px; } .pkf .l { margin-top: 6px; } }
</style>
