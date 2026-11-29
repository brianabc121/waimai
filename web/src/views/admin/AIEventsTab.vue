<script setup lang="ts">
// The line record (docs/AI_RELAY_POOL_DESIGN.md §7.3): every rest, try,
// key turned off or back on, model left out, limit learned, and every
// change an administrator made, newest first.
import './aiRelays'
import { onMounted, reactive, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import Pager from './Pager.vue'
import { fmtDateTime, qs } from './util'
import { EVENT_KINDS, eventDetail } from './aiRelays'
import type { Relay, RelayEvent } from './aiRelays'

defineProps<{ relays: Relay[] }>()
const emit = defineEmits<{ 'open-key': [id: number] }>()
const SIZE = 50
const f = reactive({ kind: '', relay: 0 })
const page = ref(1), list = reactive<{ items: RelayEvent[]; total: number }>({ items: [], total: 0 }), error = ref('')
async function load(p = 1) {
  page.value = p
  try { Object.assign(list, await get<{ items: RelayEvent[]; total: number }>('/admin/ai/relay-events' + qs({ kind: f.kind, relay_id: f.relay, page: p }))); error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(() => load())
const tone = (k: string) => (k === 'disabled' || k === 'probe_fail' || k === 'no_line' ? 'bad' : k === 'cool' || k === 'model_off' ? 'info' : k === 'recovered' || k === 'probe_ok' ? 'ok' : '')
</script>

<template>
  <div class="events" data-testid="rp-events">
    <div class="row wrap" style="gap:8px">
      <select v-model="f.kind" style="width:170px" data-testid="rp-ev-kind" @change="load()">
        <option value="">{{ t('rpl.ev.all_kinds') }}</option>
        <option v-for="k in EVENT_KINDS" :key="k" :value="k">{{ t('rpl.ev.' + k) }}</option>
      </select>
      <select v-model.number="f.relay" style="width:170px" @change="load()">
        <option :value="0">{{ t('rpl.ev.all_relays') }}</option>
        <option v-for="r in relays" :key="r.id" :value="r.id">{{ r.name }}</option>
      </select>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('rpl.ev.c.at') }}</th><th>{{ t('rpl.ev.c.line') }}</th><th>{{ t('rpl.ev.c.kind') }}</th><th>{{ t('rpl.ev.c.detail') }}</th>
          <th>{{ t('rpl.ev.c.call') }}</th><th>{{ t('rpl.ev.c.who') }}</th></tr></thead>
        <tbody>
          <tr v-for="e in list.items" :key="e.id" :data-kind="e.kind">
            <td class="num nowrap">{{ fmtDateTime(e.at) }}</td>
            <td :data-label="t('rpl.ev.c.line')">{{ e.relay_name || '—' }}<a v-if="e.key_id" href="#" class="mono" @click.prevent="emit('open-key', e.key_id!)"> · …{{ e.key_hint }}</a></td>
            <td :data-label="t('rpl.ev.c.kind')"><span class="tag" :class="tone(e.kind)">{{ t('rpl.ev.' + e.kind) }}</span></td>
            <td :data-label="t('rpl.ev.c.detail')">{{ eventDetail(e) }}<span v-if="e.model" class="mono muted"> · {{ e.model }}</span></td>
            <td :data-label="t('rpl.ev.c.call')"><router-link v-if="e.call_id" :to="`/admin/ai-usage?call=${e.call_id}`">#{{ e.call_id }}</router-link></td>
            <td :data-label="t('rpl.ev.c.who')">{{ e.actor_name || (e.kind === 'admin' ? '' : t('rpl.ev.system')) }}</td>
          </tr>
          <tr v-if="!list.items.length"><td colspan="6" class="muted">{{ t('rpl.ev.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <Pager :total="list.total" :page="page" :size="SIZE" @go="load" />
  </div>
</template>

<style scoped>
.events { display: grid; gap: 12px; }
.nowrap { white-space: nowrap; }
</style>
