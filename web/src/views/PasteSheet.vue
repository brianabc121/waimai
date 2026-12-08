<script setup lang="ts">
// What the server read in a pasted message (docs/ADDRESS_PASTE_DESIGN.md
// sections 5 and 6): the message in colour, each part showing what it was
// taken for; a tap on a part says what it is instead (the message is read
// again). Under it, the places of the address book it may be, the most
// likely first, one the customer saved already marked "你存过" (used as it
// is, no second copy, Q5); else "去搜索" with the address found.
import { computed, ref } from 'vue'
import { extend, t } from '../i18n'
import { KINDS, partKind, parts, type Part, type PasteForce, type PasteKind, type PasteResult } from '../paste'
import type { Address } from '../addresses'
import { whoLine } from '../addresses'
import type { AddressHint } from '../types'

const props = defineProps<{
  text: string; result: PasteResult; kinds: PasteForce[]; busy?: boolean
  // there is a map to place an address on (else the address went into the address box)
  map?: boolean
  // the customer's saved addresses, for the ones the paste is the same as
  saved?: Address[]
  // the address being changed, which is not offered as one to use instead
  editing?: number | null
  // the second batch (docs/ADDRESS_PASTE_DESIGN.md sections 8 and 9): the
  // model is having a look; the customer said it was read wrong already
  looking?: boolean; reported?: boolean
}>()
const emit = defineEmits<{ kind: [at: [number, number], kind: PasteKind, asIs: boolean]; place: [h: AddressHint]; use: [a: Address]; search: []; wrong: []; close: [] }>()

const shown = computed(() => parts(props.text, props.result, props.kinds))
const doubt = computed(() => shown.value.some(p => p.unsure))
const open = ref<Part | null>(null)
function tap(p: Part) {
  if (props.busy || !p.s.trim()) return
  open.value = open.value && open.value.from === p.from ? null : p
}
function say(k: PasteKind) {
  const p = open.value
  if (!p) return
  open.value = null
  emit('kind', [p.from, p.to], k, partKind(p) === k)
}
const places = computed(() => props.result.places ?? [])
// a place the customer saved: their address itself, when the page has it
const savedOf = (h: AddressHint) => h.mine && h.address_id && h.address_id !== props.editing ? props.saved?.find(a => a.id === h.address_id) ?? null : null
const mine = computed(() => places.value.filter(h => savedOf(h)))
const others = computed(() => places.value.filter(h => !savedOf(h)))
function pickPlace(h: AddressHint) {
  const a = savedOf(h)
  if (a) emit('use', a)
  else emit('place', h)
}
const label = (k: PasteKind) => t('af.k.' + k)

extend({
  'af.r.title': ['识别结果', 'What we found'], 'af.r.sub': ['点任何一段可以改', 'Tap a part to change it'], 'af.r.doubt': ['黄色的请核对', 'Check the ones in yellow'],
  'af.r.is': ['“{s}”是：', '"{s}" is:'], 'af.r.unused': ['没用上', 'Not used'], 'af.r.check': ['请核对', 'Check'],
  'af.r.mine': ['你存过一样的地址', 'You saved this address'], 'af.r.mine_tag': ['你存过', 'Saved'],
  'af.r.mine_use': ['点了直接用这条，不再新建一条重复的', 'Tap to use it, no second copy is made'],
  'af.r.book': ['地址库找到这些地点，点一个', 'Places we know: tap one'], 'af.r.book_more': ['地址库里的其他地点', 'Other places we know'],
  'af.r.best': ['最可能', 'Most likely'], 'af.r.search': ['都不是？', 'None of these?'], 'af.r.search_go': ['去搜索', 'Search'],
  'af.r.search_with': ['（带着识别出的地址）', '(with the address found)'], 'af.r.close': ['关闭识别结果', 'Close'],
  'af.r.reading': ['正在重新识别…', 'Reading again…'], 'af.r.looking': ['AI 正在帮忙看…', 'AI is having a look…'],
  'af.r.wrong': ['识别得不对？告诉我们', 'Read it wrong? Tell us'], 'af.r.reported': ['已告诉平台，谢谢', 'Sent to us. Thank you'],
  'af.k.name': ['姓名', 'Name'], 'af.k.phone': ['手机号', 'Phone'], 'af.k.address': ['地址', 'Address'], 'af.k.unit': ['门牌', 'Unit'],
  'af.k.note': ['备注', 'Note'], 'af.k.none': ['不要', 'Not needed'],
})
</script>

<template>
  <div class="ps-mask" @click.self="emit('close')">
    <div class="ps" role="dialog" :aria-label="t('af.r.title')" data-testid="paste-sheet">
      <div class="ps-grab"></div>
      <div class="ps-hd">
        <b>{{ t('af.r.title') }}</b><small>{{ t(doubt ? 'af.r.doubt' : 'af.r.sub') }}</small>
        <button type="button" class="ps-x" :aria-label="t('af.r.close')" data-testid="paste-close" @click="emit('close')">×</button>
      </div>
      <div class="ps-body">
        <div class="ps-orig" :class="{ busy }" data-testid="paste-orig">
          <template v-for="p in shown" :key="p.from">
            <span v-if="!p.kind" class="ps-lab">{{ p.s }}</span>
            <span v-else class="sg" :class="['k-' + p.kind, { chk: p.unsure, sel: open?.from === p.from }]" role="button" tabindex="0"
              :data-testid="'paste-part'" :data-kind="p.kind" @click="tap(p)" @keydown.enter.prevent="tap(p)">{{ p.s }}</span><i v-if="p.unsure" class="chkt">{{ t('af.r.check') }}</i>
          </template>
          <div v-if="open" class="ps-menu" data-testid="paste-menu">
            <div class="mh">{{ t('af.r.is', { s: open.s.trim().slice(0, 24) }) }}</div>
            <button v-for="k in KINDS" :key="k" type="button" :class="{ on: partKind(open) === k }" :data-testid="'paste-kind-' + k" @click="say(k)">
              {{ label(k) }}<template v-if="partKind(open) === k"> ✓</template></button>
          </div>
        </div>
        <div class="ps-leg">
          <span class="sg k-name">{{ label('name') }}</span><span class="sg k-phone">{{ label('phone') }}</span><span class="sg k-address">{{ label('address') }}</span>
          <span class="sg k-unit">{{ label('unit') }}</span><span class="sg k-note">{{ label('note') }}</span><span class="sg k-unused">{{ t('af.r.unused') }}</span>
        </div>
        <div v-if="looking" class="ps-busy" data-testid="paste-looking">{{ t('af.r.looking') }}</div>
        <div v-else-if="busy" class="ps-busy">{{ t('af.r.reading') }}</div>
        <template v-if="map">
          <template v-if="mine.length">
            <div class="ps-sec">{{ t('af.r.mine') }}</div>
            <button v-for="(h, i) in mine" :key="'m' + i" type="button" class="ps-place" data-testid="paste-place" data-mine="1" @click="pickPlace(h)">
              <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M4 11l8-7 8 7v9H4z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
              <span class="grow">
                <span class="n"><b>{{ h.place_name || h.line }}</b><i class="tg mine">{{ t('af.r.mine_tag') }}<template v-if="savedOf(h)?.label"> · {{ t('ad.label_' + savedOf(h)!.label) }}</template></i></span>
                <span class="d">{{ [h.unit, whoLine(savedOf(h)!)].filter(Boolean).join(' · ') }}</span>
                <span class="u">{{ t('af.r.mine_use') }}</span>
              </span>
              <span class="chev">›</span>
            </button>
          </template>
          <template v-if="others.length">
            <div class="ps-sec">{{ t(mine.length ? 'af.r.book_more' : 'af.r.book') }}</div>
            <button v-for="(h, i) in others" :key="'b' + i" type="button" class="ps-place" data-testid="paste-place" :data-best="h.best ? '1' : undefined" @click="pickPlace(h)">
              <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M12 21s-6.5-6.1-6.5-11a6.5 6.5 0 0113 0c0 4.9-6.5 11-6.5 11z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /><circle cx="12" cy="10" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8" /></svg>
              <span class="grow">
                <span class="n"><b>{{ h.place_name || h.line }}</b><i v-if="h.best" class="tg best" data-testid="paste-best">{{ t('af.r.best') }}</i></span>
                <span class="d" v-if="h.line && h.line !== h.place_name">{{ h.line }}</span>
              </span>
              <span class="chev">›</span>
            </button>
          </template>
          <button type="button" class="ps-search" data-testid="paste-search" @click="emit('search')">
            <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2.2" /><path d="M16 16l4.5 4.5" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" /></svg>
            {{ t('af.r.search') }}<b>{{ t('af.r.search_go') }}</b>{{ result.fields.address?.v ? t('af.r.search_with') : '' }}
          </button>
        </template>
        <div v-if="result.parse_id" class="ps-wrong">
          <span v-if="reported" data-testid="paste-reported">{{ t('af.r.reported') }}</span>
          <button v-else type="button" :disabled="busy" data-testid="paste-wrong" @click="emit('wrong')">{{ t('af.r.wrong') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ps-wrong { text-align: center; padding: 10px 0 4px; font-size: 12px; color: #8a7b6d; }
.ps-wrong button { background: none; border: 0; color: #8a7b6d; text-decoration: underline; font-size: 12px; padding: 4px 8px; cursor: pointer; }
.ps-mask { position: absolute; inset: 0; z-index: 8; background: rgba(40, 20, 10, .38); display: flex; align-items: flex-end; }
.ps { width: 100%; max-height: 82%; background: var(--af-bg, #f7f4ef); border-radius: 16px 16px 0 0; display: flex; flex-direction: column; box-shadow: 0 -6px 20px rgba(40, 20, 10, .2); }
.ps-grab { width: 36px; height: 4px; border-radius: 2px; background: #e0d3c0; margin: 7px auto 0; flex: none; }
.ps-hd { display: flex; align-items: baseline; gap: 10px; padding: 8px 16px 6px; flex: none; }
.ps-hd b { font-size: 17px; }
.ps-hd small { font-size: 12.5px; color: var(--af-soft, #8a7b6d); }
.ps-x { margin-inline-start: auto; align-self: center; border: 0; background: none; font-size: 24px; line-height: 1; color: var(--af-soft, #8a7b6d); cursor: pointer; padding: 0 4px; }
.ps-body { overflow-y: auto; padding: 0 0 16px; }
.ps-orig { position: relative; margin: 4px 14px 0; background: #fff; border: 1px solid var(--af-line, #e8e1d6); border-radius: 12px; padding: 10px 12px; font-size: 14.5px; line-height: 2;
  white-space: pre-wrap; overflow-wrap: anywhere; }
.ps-orig.busy { opacity: .6; }
.ps-lab { color: #a99d91; }
.sg { border-radius: 4px; padding: 1px 2px; cursor: pointer; }
.sg.k-name { background: #e3ecff; color: #1d4ed8; }
.sg.k-phone, .sg.k-alt { background: #e6f2ea; color: #2f7d4f; }
.sg.k-address, .sg.k-point { background: #fde4df; color: #8f2318; }
.sg.k-unit { background: #fbecc6; color: #8a5a00; font-weight: 600; }
.sg.k-note { background: #efe7dc; color: #6b5b4f; }
.sg.k-unused { color: #8a7b6d; background: none; border-bottom: 1.5px dashed #b9a99a; border-radius: 0; padding: 0 1px; }
.sg.k-none { color: #b5aba0; text-decoration: line-through; background: none; }
.sg.chk { box-shadow: inset 0 0 0 1.5px #e0a52b; }
.sg.sel { outline: 2px solid var(--brand); outline-offset: 1px; }
.sg:focus-visible { outline: 2px solid var(--brand); outline-offset: 1px; }
.chkt { font-style: normal; font-size: 11px; line-height: 16px; background: #fff1cc; color: #8a5a00; border-radius: 5px; padding: 0 5px; margin-inline: 4px; white-space: nowrap; }
.ps-menu { position: absolute; inset-inline: 6px; top: calc(100% - 4px); z-index: 2; background: #fff; border-radius: 12px; box-shadow: 0 10px 26px rgba(40, 20, 10, .25);
  border: 1px solid var(--af-line, #e8e1d6); padding: 8px; display: flex; flex-wrap: wrap; gap: 6px; line-height: 1.4; white-space: normal; max-width: 280px; }
.ps-menu .mh { width: 100%; font-size: 12px; color: var(--af-soft, #8a7b6d); padding: 0 2px 2px; overflow-wrap: anywhere; }
.ps-menu button { font: inherit; font-size: 13px; padding: 5px 10px; border-radius: 8px; background: #f6ecdc; color: #5d4a3d; border: 0; cursor: pointer; }
.ps-menu button.on { background: #fff1dc; color: var(--brand); box-shadow: inset 0 0 0 1px var(--brand); font-weight: 600; }
.ps-leg { display: flex; gap: 8px; flex-wrap: wrap; font-size: 11.5px; padding: 8px 16px 2px; }
.ps-leg .sg { padding: 0 5px; line-height: 18px; cursor: default; }
.ps-busy { font-size: 12.5px; color: var(--af-soft, #8a7b6d); padding: 6px 16px 0; }
.ps-sec { padding: 12px 16px 4px; font-size: 12.5px; color: var(--af-soft, #8a7b6d); }
.ps-place { display: flex; align-items: center; gap: 10px; width: 100%; border: 0; border-bottom: 1px solid var(--af-line, #e8e1d6); background: none; padding: 10px 16px;
  font: inherit; color: inherit; text-align: start; cursor: pointer; }
.ps-place:hover { background: #fff7ee; }
.ps-place > svg { color: var(--af-soft, #8a7b6d); flex: none; }
.ps-place .grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.ps-place .n { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.ps-place .n b { font-size: 15px; overflow-wrap: anywhere; }
.ps-place .d { font-size: 12.5px; color: var(--af-soft, #8a7b6d); overflow-wrap: anywhere; }
.ps-place .u { font-size: 12px; color: #b0451f; }
.ps-place .chev { color: var(--af-soft, #8a7b6d); font-size: 20px; flex: none; }
.tg { font-style: normal; font-size: 11px; line-height: 17px; padding: 0 6px; border-radius: 5px; white-space: nowrap; }
.tg.best { background: var(--brand); color: #fff; }
.tg.mine { background: #fdf0d2; color: #9a6a12; }
.ps-search { display: flex; align-items: center; justify-content: center; gap: 5px; margin: 12px 14px 0; width: calc(100% - 28px); min-height: 42px; border-radius: 21px;
  border: 1px dashed #d8b8a8; background: none; color: var(--af-soft, #8a7b6d); font: inherit; font-size: 13.5px; cursor: pointer; flex-wrap: wrap; padding: 4px 12px; }
.ps-search b { color: var(--brand); }
</style>
