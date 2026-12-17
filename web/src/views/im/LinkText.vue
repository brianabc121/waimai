<script setup lang="ts">
// The words of a message with its links (docs/IM_UX_DESIGN.md §6.15, Q14):
// a link of ours opens here; another site's asks first, with a warning that
// it is not ours. On the platform's pages (orders) an order number in the
// words opens 订单查询 (docs/ORDER_NO_DESIGN.md §6.3).
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { pieces, type Piece } from '../../im/msgs'
import { splitOrderNos } from '../../orderNo'

const props = defineProps<{ text: string; mark?: string; orders?: boolean }>()
const router = useRouter()
const parts = computed<(Piece & { no?: string })[]>(() => pieces(props.text)
  .flatMap(p => p.href || !props.orders ? [p] : splitOrderNos(p.text)))
const asking = ref<Piece | null>(null)
const host = computed(() => { try { return asking.value?.href ? new URL(asking.value.href).host : '' } catch { return '' } })

function go(p: Piece, e: MouseEvent) {
  if (!p.href) return
  e.preventDefault(); e.stopPropagation()
  if (p.ours) {
    const u = new URL(p.href)
    if (u.host === location.host) { void router.push(u.pathname + u.search + u.hash); return }
    window.open(p.href, '_blank', 'noopener')
    return
  }
  asking.value = p
}
function open() {
  const p = asking.value
  asking.value = null
  if (p?.href) window.open(p.href, '_blank', 'noopener,noreferrer')
}
// what was searched for, lit in the words
function lit(s: string): { s: string; on: boolean }[] {
  const q = props.mark?.trim()
  if (!q) return [{ s, on: false }]
  const out: { s: string; on: boolean }[] = []
  const low = s.toLowerCase(), ql = q.toLowerCase()
  let at = 0
  for (let i = low.indexOf(ql); i >= 0; i = low.indexOf(ql, at)) {
    if (i > at) out.push({ s: s.slice(at, i), on: false })
    out.push({ s: s.slice(i, i + q.length), on: true })
    at = i + q.length
  }
  if (at < s.length) out.push({ s: s.slice(at), on: false })
  return out
}
</script>

<template>
  <span class="ix-text"><template v-for="(p, i) in parts" :key="i"><a v-if="p.href" :href="p.href" class="ix-link" :class="{ away: !p.ours }" rel="noopener noreferrer" target="_blank"
    data-testid="msg-link" :data-ours="p.ours || null" @click="go(p, $event)">{{ p.text }}</a><router-link v-else-if="p.no" :to="{ path: '/admin/orders', query: { no: p.no } }"
    class="ix-link" style="white-space:nowrap" data-testid="msg-order-no" @click.stop>{{ p.text }}</router-link><template v-else><template v-for="(x, j) in lit(p.text)" :key="j"><mark v-if="x.on">{{ x.s }}</mark><template v-else>{{ x.s }}</template></template></template></template></span>
  <Teleport v-if="asking" to="body">
    <div class="ix-mask" @click.self="asking = null">
      <div class="ix-dialog" role="alertdialog" :aria-label="t('ix.link_q', { host })" data-testid="link-confirm">
        <b>{{ t('ix.link_q', { host }) }}</b>
        <p class="ix-dlink">{{ asking.href }}</p>
        <p>{{ t('ix.link_warn') }}</p>
        <div class="ix-dacts">
          <button type="button" class="btn" data-testid="link-cancel" @click="asking = null">{{ t('cancel') }}</button>
          <button type="button" class="btn primary" data-testid="link-open" @click="open">{{ t('ix.link_open') }}</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
