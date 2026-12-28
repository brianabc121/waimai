<script setup lang="ts">
// The helper in the back office's side menu (docs/HELPER_DESIGN.md ZS4, Q7):
// "search": the 搜功能 box at the top on a computer, which opens the panel
// as Ctrl/⌘ K does; "row": at the bottom, by the name and the language, the
// line that turns the helper on again once it was closed; "switch": the
// same as a row with a switch, for a page of settings (the workbench's 我的,
// the customer's 我的 → 账号疑问), with 提示：偶尔 / 安静 under it (ZS50).
import './helpStrings'
import { computed } from 'vue'
import { t } from '../i18n'
import { helper, hidden, openPanel, platformOn } from './helper'
import { reopen, setTips } from './acts'

const props = defineProps<{ part: 'search' | 'row' | 'switch' }>()
const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent)
const on = computed(() => platformOn() && !!helper.side)
const show = computed(() => on.value && (props.part === 'search' || props.part === 'switch' || hidden()))
const tipsOn = computed(() => !!helper.cat?.tip_limits?.on && !!helper.cat?.tips?.length)
const quiet = computed(() => helper.prefs.tips === 'quiet')
function toggle(e: Event) {
  if (hidden()) reopen()
  else helper.asking = true
  // the browser turned the switch already; it is off once 要不要关 says so (review bea0966 F31-12)
  ;(e.target as HTMLInputElement).checked = !hidden()
}
</script>

<template>
  <button v-if="show && part === 'search'" type="button" class="fh-sbox" data-testid="helper-search-box" @click="openPanel()">
    <svg viewBox="0 0 20 20" aria-hidden="true"><circle cx="8.5" cy="8.5" r="5.5" fill="none" stroke="currentColor" stroke-width="1.8" /><path d="M13 13l4 4" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" /></svg>
    <span class="grow">{{ t('fh.search') }}</span><kbd>{{ mac ? '⌘' : 'Ctrl' }} K</kbd>
  </button>
  <div v-else-if="show && part === 'row'" class="fh-row small" data-testid="helper-off-row">
    <span class="grow">{{ t('fh.row.off') }}</span>
    <button type="button" class="btn link small" data-testid="helper-reopen" @click="reopen()">{{ t('fh.row.open') }}</button>
  </div>
  <div v-else-if="show && part === 'switch'">
    <label class="row between fh-sw" data-testid="helper-switch">
      <span>{{ t('fh.name') }}</span>
      <input type="checkbox" role="switch" :checked="!hidden()" @change="toggle">
    </label>
    <div v-if="tipsOn && !hidden()" class="row between fh-sw" role="radiogroup" :aria-label="t('fh.m.tips')">
      <span>{{ t('fh.m.tips') }}</span>
      <span class="fh-seg">
        <button type="button" role="radio" :aria-checked="!quiet" :class="{ on: !quiet }" data-testid="helper-row-tips-some" @click="setTips('')">{{ t('fh.m.tips_some') }}</button>
        <button type="button" role="radio" :aria-checked="quiet" :class="{ on: quiet }" data-testid="helper-row-tips-quiet" @click="setTips('quiet')">{{ t('fh.m.tips_quiet') }}</button>
      </span>
    </div>
  </div>
</template>

<style scoped>
.fh-sbox { display: flex; align-items: center; gap: 8px; width: calc(100% - 20px); margin: 4px 10px 8px; padding: 7px 10px; border: 1px solid rgba(0, 0, 0, .12); border-radius: 9px;
  background: rgba(255, 255, 255, .7); color: #6b4a3a; font-size: 13.5px; cursor: pointer; text-align: start; }
.fh-sbox:hover { background: #fff; }
.fh-sbox svg { width: 16px; height: 16px; flex: none; }
.fh-sbox kbd { font: inherit; font-size: 11.5px; border: 1px solid rgba(0, 0, 0, .15); border-radius: 5px; padding: 0 5px; color: #8b6f5f; }
.fh-row { display: flex; align-items: center; gap: 6px; padding: 2px 0; color: #8b6f5f; }
.fh-sw input { width: 40px; height: 22px; }
.fh-sw + .fh-sw { margin-top: 10px; }
.fh-seg { display: inline-flex; border: 1px solid #e3cfc2; border-radius: 999px; overflow: hidden; }
.fh-seg button { border: 0; background: #fff; color: #6b4a3a; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.fh-seg button.on { background: #9f1f17; color: #fff; }
</style>
