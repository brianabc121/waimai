<script setup lang="ts">
// The reactions under a bubble (docs/IM_UX_DESIGN.md §6.8): one pill for each
// emoji with how many; mine is marked, and tapping it takes it back, tapping
// another's reacts the same.
import type { MsgReact } from '../../chat'

defineProps<{ reacts: MsgReact[]; mine?: boolean; counts?: boolean }>()
const emit = defineEmits<{ toggle: [emoji: string] }>()
</script>

<template>
  <div class="ix-reacts" :class="{ me: mine }" data-testid="msg-reacts">
    <button v-for="r in reacts" :key="r.e" type="button" :class="{ on: r.mine }" :aria-pressed="r.mine" data-testid="msg-react-pill" :data-e="r.e" :data-n="r.n"
      @click.stop="emit('toggle', r.mine ? '' : r.e)"><span>{{ r.e }}</span><b v-if="r.n > 1 || counts">{{ r.n }}</b></button>
  </div>
</template>
