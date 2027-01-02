<script setup lang="ts">
// The store's state (必用): ordering to try while it gets ready, getting
// ready, resting or paused, closed but taking orders for later; and that some
// of the goods are shown machine translated, with the way to the original.
// Nothing while the store is open. part="state" or "note" shows one of the
// two where a template wants something between them. At a table "state" is
// that the page lost touch with the store and the last send's error, "note"
// that the store is paused.
import { computed } from 'vue'
import { menuOriginal, t } from '../../../i18n'
import { useShell } from '../shell'

const props = defineProps<{ part?: 'state' | 'note' }>()
const sh = useShell()
const store = computed(() => sh.store.value)
const state = computed(() => props.part !== 'note')
const note = computed(() => props.part !== 'state')
// a forwarder's people resting do not stop joining or forecasting parcels
const parcelOnly = computed(() => sh.parcel.only)
const tb = sh.table
</script>

<template>
  <!-- at a table: lost touch with the store, the last send's error; the store paused -->
  <template v-if="tb">
    <template v-if="state">
      <div class="section" v-if="!tb.online.value"><div class="banner warn">{{ t('offline') }}</div></div>
      <div class="section" v-if="tb.error.value" style="padding-bottom:0"><div class="banner bad">{{ tb.error.value }}</div></div>
    </template>
    <div class="section" v-if="note && store.branch.paused" style="padding-bottom:0"><div class="banner warn">{{ t('paused') }}</div></div>
  </template>
  <template v-else-if="state">
    <div class="pre" v-if="store.try_mode"><div class="banner info" data-testid="try-mode">{{ t('sf.try_mode') }}</div></div>
    <div class="pre" v-if="sh.soon.value"><div class="banner warn" data-testid="store-soon"><b>{{ t('sf.soon') }}</b> · {{ t('sf.soon_hint') }}</div></div>
    <div class="pre" v-else-if="sh.lookOnly.value"><div class="banner info" data-testid="look-only"><b>{{ t('sf.look_only') }}</b> · {{ t('sf.look_only_hint') }}</div></div>
    <div class="pre" v-else-if="!sh.canOrder.value && !parcelOnly"><div class="banner warn" data-testid="store-state">{{ store.branch.paused ? t('paused') : t('closed') }}</div></div>
    <div class="pre" v-else-if="sh.ahead.value && !parcelOnly"><div class="banner info" data-testid="store-state">{{ t('closed_can_schedule') }}</div></div>
  </template>
  <div class="pre mt-note" v-if="!tb && note && store.machine_translated" data-testid="mt-note">
    <span>{{ t(menuOriginal ? 'sf.mt_original' : 'sf.mt_note') }}</span>
    <button type="button" class="linkish" data-testid="mt-toggle" @click="menuOriginal = !menuOriginal">{{ t(menuOriginal ? 'sf.mt_show_tr' : 'sf.mt_show_orig') }}</button>
  </div>
</template>

<style scoped>
.mt-note { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; font-size: 12px; color: #8a7f75; }
.mt-note .linkish { background: none; border: 0; padding: 0; color: var(--brand, #b8322a); font-size: 12px; cursor: pointer; text-decoration: underline; }
.pre { padding: 10px 14px 0; }
</style>
