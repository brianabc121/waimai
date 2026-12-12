<script setup lang="ts">
// The hand-downs (docs/CHAIN_DESIGN.md §7.5, mockup 06 right): who handed
// down what, when, to how many stores; "明细" lists each store's line with
// the price before and after.
import { computed, onMounted, ref } from 'vue'
import { get } from '../../api'
import { money, t, whenText } from '../../i18n'
import { currentHQ } from '../../session'
import { hqErr } from '../../hqMenu'
import { type HQPublishRecord } from '../../hqItems'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const list = ref<HQPublishRecord[] | null>(null)
const cur = ref('PHP')
const error = ref('')
const open = ref<HQPublishRecord | null>(null)
async function load() {
  error.value = ''
  try {
    list.value = (await get<{ publishes: HQPublishRecord[] }>(`${base.value}/publishes`)).publishes
    cur.value = (await get<{ currency: string }>(`${base.value}/items`).catch(() => ({ currency: 'PHP' }))).currency
  } catch (e) { error.value = hqErr(e) }
}
onMounted(load)
async function detail(r: HQPublishRecord) {
  if (open.value?.id === r.id) { open.value = null; return }
  try { open.value = await get<HQPublishRecord>(`${base.value}/publishes/${r.id}`) } catch (e) { error.value = hqErr(e) }
}
const price = (x: Record<string, unknown> | null) => x && typeof x.price === 'number' ? money(x.price, cur.value) : '—'
const actionText = (a: string) => a === 'link' ? t('ls.pr.link') : t('ls.pb.a.' + a)
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-publishes">
    <div class="ox-head"><div><h1>{{ t('ls.nav.publishes') }}</h1><p class="ox-sub">{{ t('ls.pr.sub') }}</p></div></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <section class="ox-panel">
      <p v-if="list && !list.length" class="muted">{{ t('ls.pr.empty') }}</p>
      <div v-for="r in list ?? []" :key="r.id" class="hq-rec" :data-publish="r.id">
        <div class="row wrap" style="gap:6px 12px">
          <b class="grow">{{ whenText(r.created_at) }} <small class="muted">{{ r.by }} · {{ t('ls.pr.now') }}</small></b>
          <span class="ox-pill ok">{{ t('ls.i.st.done') }}</span>
        </div>
        <div class="small muted">{{ t('ls.pr.row', { items: r.items, stores: r.stores, lines: r.lines }) }}</div>
        <button class="btn small" data-testid="hq-publish-detail" @click="detail(r)">{{ t('ls.pr.detail') }}</button>
        <div v-if="open?.id === r.id" class="ox-scroll">
          <table class="data" data-testid="hq-publish-lines">
            <thead><tr><th>{{ t('ls.pr.c.store') }}</th><th>{{ t('ls.pr.c.item') }}</th><th>{{ t('ls.pr.c.action') }}</th><th class="right">{{ t('ls.pr.c.price') }}</th></tr></thead>
            <tbody><tr v-for="(l, i) in open.detail ?? []" :key="i" :data-action="l.action">
              <td>{{ l.store }}</td><td>{{ l.item }}</td><td>{{ actionText(l.action) }}</td>
              <td class="right nowrap"><template v-if="l.before">{{ price(l.before) }} → </template><b>{{ l.action === 'off' ? '—' : price(l.after) }}</b></td>
            </tr></tbody>
          </table>
        </div>
      </div>
    </section>
  </div>
  </div>
</template>

<style>
.hq-rec { display: grid; gap: 6px; padding: 12px 0; border-top: 1px solid #f0e6d8; }
.hq-rec:first-of-type { border-top: 0; padding-top: 0; }
.hq-rec > .btn { justify-self: start; }
</style>
