<script setup lang="ts">
// What a write refused with 402 FEE_LOCKED opens, on whichever page it was
// made (docs/PLATFORM_FEE_DESIGN.md §4.9): why it could not be done, what
// still can, and the way to the page where the fees are paid.
import { computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import '../feeLock'
import { feeRefused } from '../feeRefused'
import { money, t } from '../i18n'
import { can, currentHQ, currentRole, hqCan, reloadUser, session } from '../session'

const router = useRouter()
const l = computed(() => feeRefused.lock)
const why = computed(() => {
  const x = l.value
  if (!x || !x.currency || x.due == null) return t('fw.dlg.plain')
  const p = { due: money(x.due, x.currency), limit: money(x.limit ?? 0, x.currency) }
  return t(x.why === 'overdue' ? 'fw.dlg.overdue' : 'fw.dlg.limit', p)
})
// The page where this merchant's fees are paid, for someone who sees the
// bills: the head office's while in the head office, the store's in a store.
// Never another merchant's: the person may work for several, and paying from
// the store opened last left the stopped one stopped (review d70f746 F18-9).
const payAt = computed(() => {
  const at = router.currentRoute.value.path, of = l.value?.merchant_id
  const hq = at === '/hq' || at.startsWith('/hq/')
  const here = hq ? currentHQ()?.merchant_id : session.user?.entry === 'office' && session.branchId ? currentRole()?.merchant_id : undefined
  if (here === undefined || (of !== undefined && of !== here)) return ''
  const path = hq ? '/hq/fees' : '/merchant/fees'
  return at !== path && (hq ? hqCan('hq.finance') : can('bills')) ? path : ''
})
const close = () => { feeRefused.lock = null }
function go() { const to = payAt.value; close(); if (to) void router.push(to) }
// the page may have been open since before the merchant was stopped: its
// bar shows once who is signed in is read again
onMounted(() => { void reloadUser() })
</script>

<template>
  <div class="sheet-mask" style="z-index:1200" data-testid="fee-locked-dialog" @click.self="close">
    <div class="sheet" role="alertdialog" aria-modal="true">
      <div class="sheet-head"><h2>{{ t('fw.dlg.title') }}</h2></div>
      <div class="sheet-body stack">
        <p style="margin:0" data-testid="fee-locked-why">{{ why }}</p>
        <p class="muted small" style="margin:0">{{ t('fw.dlg.still') }}</p>
      </div>
      <div class="sheet-foot row" style="justify-content:flex-end;gap:8px">
        <button type="button" class="btn" data-testid="fee-locked-ok" @click="close">{{ t('fw.dlg.ok') }}</button>
        <button v-if="payAt" type="button" class="btn primary" data-testid="fee-locked-go" @click="go">{{ t('fw.bar.go') }}</button>
      </div>
    </div>
  </div>
</template>
