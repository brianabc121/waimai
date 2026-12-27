<script setup lang="ts">
// 常去的地方 (docs/HOMES_DESIGN.md FY78): two places a customer often goes,
// 公司, 学校 or one they name, each picked on the map. Lists can be ordered
// by how near they are, and homes say how far, in a straight line. Only the
// customer sees them.
import { onMounted, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { mall } from '../../mall'
import type { Picked } from '../../picked'
import { HOUSE_PLACE_LABELS, dropHousePlace, housePlaces, mapError, placeName, saveHousePlace, type HousePlace, type HousePlaceLabel } from '../../homesMap'
import PlacePicker from '../PlacePicker.vue'

const emit = defineEmits<{ close: []; saved: [] }>()
const list = ref<HousePlace[] | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
// the one being written: its slot, what it is, its name, the point picked
const edit = reactive({ slot: 0, label: 'work' as HousePlaceLabel, name: '', at: null as { lat: number; lng: number } | null, where: '' })
const picking = ref(false)

async function load() {
  try { list.value = await housePlaces() } catch (e) { error.value = mapError(e) }
}
onMounted(load)
const of = (slot: number) => list.value?.find(p => p.slot === slot)
function start(slot: number) {
  const p = of(slot)
  Object.assign(edit, { slot, label: p?.label ?? (slot === 1 ? 'work' : 'school'), name: p?.name ?? '', at: p ? { lat: p.lat, lng: p.lng } : null, where: '' })
  error.value = ''; note.value = ''
}
function picked(p: Picked) {
  edit.at = { lat: p.lat, lng: p.lng }
  edit.where = p.name || p.address || ''
  picking.value = false
}
async function save() {
  if (!edit.at) { error.value = t('fy.pl.need_point'); return }
  if (edit.label === 'other' && !edit.name.trim()) { error.value = t('fy.pl.need_name'); return }
  busy.value = true; error.value = ''
  try {
    await saveHousePlace(edit.slot, { label: edit.label, name: edit.label === 'other' ? edit.name.trim() : '', lat: edit.at.lat, lng: edit.at.lng })
    edit.slot = 0
    note.value = t('fy.pl.saved')
    await load()
    emit('saved')
  } catch (e) { error.value = mapError(e) }
  busy.value = false
}
async function drop(slot: number) {
  busy.value = true; error.value = ''
  try { await dropHousePlace(slot); await load(); emit('saved') } catch (e) { error.value = mapError(e) }
  busy.value = false
}
const startAt = () => edit.at ?? (mall.loc?.lat != null && mall.loc?.lng != null ? { lat: mall.loc.lat, lng: mall.loc.lng } : null)
</script>

<template>
  <div class="sheet-mask hpl" @click.self="emit('close')">
    <div class="sheet" data-testid="homes-places-sheet">
      <div class="sheet-head"><b>📍 {{ t('fy.pl.title') }}</b><button type="button" class="btn link small" :aria-label="t('close')" @click="emit('close')">✕</button></div>
      <div class="sheet-body hp">
        <p class="hp-intro">{{ t('fy.pl.intro') }}</p>
        <div v-if="error" class="banner bad" data-testid="homes-places-error">{{ error }}</div>
        <div v-if="note" class="banner" data-testid="homes-places-note">{{ note }}</div>
        <div v-if="!list" class="muted">{{ t('loading') }}</div>
        <template v-else>
          <section v-for="slot in [1, 2]" :key="slot" class="hp-slot" data-testid="homes-place" :data-slot="slot">
            <template v-if="edit.slot === slot">
              <div class="hp-seg">
                <button v-for="l in HOUSE_PLACE_LABELS" :key="l" type="button" :class="{ on: edit.label === l }" :data-label="l" data-testid="homes-place-label" @click="edit.label = l">{{ t('fy.pl.' + l) }}</button>
              </div>
              <input v-if="edit.label === 'other'" v-model="edit.name" maxlength="20" :placeholder="t('fy.pl.name_ph')" data-testid="homes-place-name" />
              <button type="button" class="btn block" data-testid="homes-place-pick" @click="picking = true">🗺 {{ edit.at ? t('fy.pl.change') : t('fy.pl.pick') }}</button>
              <p v-if="edit.at" class="hp-at" data-testid="homes-place-at">📍 {{ edit.where || `${edit.at.lat.toFixed(4)}, ${edit.at.lng.toFixed(4)}` }}</p>
              <div class="hp-two">
                <button type="button" class="btn" @click="edit.slot = 0">{{ t('cancel') }}</button>
                <button type="button" class="btn primary" :disabled="busy" data-testid="homes-place-save" @click="save">{{ t('fy.pl.save') }}</button>
              </div>
            </template>
            <template v-else-if="of(slot)">
              <div class="hp-row">
                <b data-testid="homes-place-name-shown">{{ placeName(of(slot)!) }}</b>
                <span class="hp-acts">
                  <button type="button" class="lnk" data-testid="homes-place-edit" @click="start(slot)">{{ t('fy.pl.change') }}</button>
                  <button type="button" class="lnk" :disabled="busy" data-testid="homes-place-drop" @click="drop(slot)">{{ t('fy.pl.drop') }}</button>
                </span>
              </div>
            </template>
            <button v-else type="button" class="hp-add" data-testid="homes-place-add" @click="start(slot)">＋ {{ t('fy.pl.add') }}</button>
          </section>
        </template>
      </div>
    </div>
    <div v-if="picking" class="sheet-mask hpl2" @click.self="picking = false">
      <div class="sheet tall"><PlacePicker :start="startAt()" keepable @done="picked" @close="picking = false" /></div>
    </div>
  </div>
</template>

<style scoped>
.hpl { z-index: 80; }
.hpl2 { z-index: 81; }
.hp { display: grid; gap: 12px; }
.hp-intro { margin: 0; font-size: 13px; color: #6f5a4b; line-height: 1.7; }
.hp-slot { display: grid; gap: 8px; border: 1px solid #ecdcc4; border-radius: 12px; padding: 12px; background: #fff; }
.hp-seg { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; border: 1px solid #e3d2bb; border-radius: 10px; overflow: hidden; }
.hp-seg button { border: 0; border-inline-end: 1px solid #e3d2bb; background: #fff; min-height: 0; padding: 8px 4px; font: inherit; font-size: 14px; cursor: pointer; }
.hp-seg button:last-child { border-inline-end: 0; }
.hp-seg button.on { background: #fbeee9; color: var(--red); font-weight: 700; }
.hp-slot input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
.hp-at { margin: 0; font-size: 13px; color: #6f5a4b; }
.hp-two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.hp-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.hp-acts { display: flex; gap: 14px; }
.lnk { border: 0; background: none; padding: 0; color: var(--red); font: inherit; font-size: 14px; cursor: pointer; min-height: 0; }
.hp-add { border: 1px dashed #d9c3a5; background: none; border-radius: 10px; padding: 10px; font: inherit; font-size: 14px; color: var(--red); cursor: pointer; }
</style>
