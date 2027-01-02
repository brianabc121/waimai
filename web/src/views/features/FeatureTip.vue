<script setup lang="ts">
// 系统建议 on its page (docs/MERCHANT_FEATURES_DESIGN.md §8.1, GJ9, 图 05):
// told once there; 看看 goes to its card on 进阶功能, 不用了 is 30 days
// without it. Only the owner has one (the sign-in gives no other).
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { post } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { dropFeatureTip } from '../../features'
import type { FeatureTip } from '../../types'
import './featureStrings'
import { tipLine } from './tipStrings'

const props = defineProps<{ tip: FeatureTip }>()
const router = useRouter()
const tip = ref(props.tip), gone = ref(false)
const url = (act: string) => `/merchant/branches/${session.branchId}/features/tip/${act}`
// told once: the next time this page opens it is not here
onMounted(() => { void post(url('seen')).catch(() => {}) })
onBeforeUnmount(dropFeatureTip)
async function look() {
  await post(url('look')).catch(() => {})
  await router.push({ path: '/merchant/features', query: { f: tip.value.feature, open: '1' } })
}
async function no() {
  gone.value = true
  await post(url('no')).catch(() => {})
}
</script>

<template>
  <div class="gjt-bar no-print" :class="{ gone }" data-testid="feature-tip" :data-feature="tip.feature">
    <span class="gjt-ico" aria-hidden="true">💡</span>
    <div class="grow">
      <template v-if="!gone">
        <b>{{ tipLine(tip) }}</b>
        <p>{{ t('gj.d.' + tip.feature) }}</p>
      </template>
      <p v-else data-testid="feature-tip-gone">{{ t('gjt.gone') }}</p>
    </div>
    <template v-if="!gone">
      <button type="button" class="btn primary small" data-testid="feature-tip-look" @click="look">{{ t('gjt.look') }}</button>
      <button type="button" class="btn small" data-testid="feature-tip-no" @click="no">{{ t('gjt.no') }}</button>
    </template>
  </div>
</template>

<style scoped>
.gjt-bar { display: flex; gap: 12px; align-items: center; margin: 12px 16px 0; padding: 12px 14px; border-radius: 12px;
  background: #fff8ea; border: 1px solid #f0d9a8; font-size: 13.5px; line-height: 1.5; }
.gjt-bar b { color: #2f1810; font-size: 14.5px; }
.gjt-bar p { margin: 2px 0 0; color: #6b5a4e; }
.gjt-bar.gone { background: #f5f1ea; border-color: var(--line); }
.gjt-ico { font-size: 22px; flex: none; }
@media (max-width: 600px) { .gjt-bar { flex-wrap: wrap; } .gjt-bar .grow { flex-basis: calc(100% - 40px); } }
</style>
