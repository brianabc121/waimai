<script setup lang="ts">
// "在线" or how long ago the other side was (docs/IM_UX_DESIGN.md §6.18),
// in a conversation's title: a green dot while online. A store and the
// platform are someone of theirs: "店员在线", "客服 5 分钟前在线".
import { computed } from 'vue'
import { now, presenceText, type Presence } from '../../presence'
import './presence.css'

const props = defineProps<{ p?: Presence | null; who?: '' | 'store' | 'support' }>()
// the answer says itself when it is a store's or the platform's
const text = computed(() => props.p ? presenceText(props.p, props.who || props.p.who || '', now.value) : '')
</script>

<template>
  <span v-if="p" class="ix-pres" :class="{ on: p.online }" data-testid="presence" :data-online="p.online ? '1' : '0'">{{ text }}</span>
</template>
