<script setup lang="ts">
// The small "Lv5" beside a name (docs/USER_LEVEL_DESIGN.md §9.4, DJ37): the
// level and nothing else. lv 0 (or none) shows nothing: levels are not
// shown, or the customer keeps theirs to themselves (DJ38). The colour is
// the platform's for the level unless the page was told one.
import { watchEffect } from 'vue'
import { lvColor, needLook } from './look'

const props = defineProps<{ lv?: number; color?: string; big?: boolean }>()
watchEffect(() => { if (props.lv && !props.color) needLook() })
</script>

<template>
  <span v-if="lv && lv > 0" class="lvb" :class="{ big }" :style="{ background: color || lvColor(lv) }" data-testid="lv-badge" :data-lv="lv"><i></i>Lv{{ lv }}</span>
</template>

<style>
.lvb { display: inline-flex; align-items: center; gap: 3px; flex: none; height: 16px; padding: 0 5px 0 4px; border-radius: 4px; color: #fff; font-size: 11px; font-weight: 700; line-height: 16px; letter-spacing: 0; white-space: nowrap; vertical-align: middle; font-style: normal; }
.lvb i { width: 5px; height: 5px; background: rgba(255, 255, 255, .92); transform: rotate(45deg); border-radius: 1px; flex: none; }
.lvb.big { height: 30px; padding: 0 10px 0 8px; border-radius: 8px; font-size: 24px; line-height: 30px; gap: 6px; }
.lvb.big i { width: 9px; height: 9px; border-radius: 2px; }
</style>
