<script setup lang="ts">
// The line icons of the store's message pages (deskpage.css .dk-*),
// drawn as in docs/mockups/customer-messages-screens.
withDefaults(defineProps<{ name: 'dots' | 'bolt' | 'bell' | 'gear' | 'chat' | 'back' | 'user' | 'ban' | 'flag' | 'qr' | 'down' | 'plane'; size?: number }>(), { size: 16 })
const WIDTH: Record<string, number> = { dots: 2.6, chat: 1.7, back: 2.4 }
</script>

<template>
  <svg viewBox="0 0 24 24" :width="size" :height="size" fill="none" stroke="currentColor" :stroke-width="WIDTH[name] ?? 2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <template v-if="name === 'dots'"><circle cx="5" cy="12" r="1.3" /><circle cx="12" cy="12" r="1.3" /><circle cx="19" cy="12" r="1.3" /></template>
    <path v-else-if="name === 'bolt'" d="M13 3 5 13.5h6L10 21l8-10.5h-6z" />
    <template v-else-if="name === 'bell'"><path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z" /><path d="M10 20a2 2 0 0 0 4 0" /></template>
    <template v-else-if="name === 'gear'"><circle cx="12" cy="12" r="3" /><path d="M12 3v2.5M12 18.5V21M3 12h2.5M18.5 12H21M5.6 5.6l1.8 1.8M16.6 16.6l1.8 1.8M5.6 18.4l1.8-1.8M16.6 7.4l1.8-1.8" /></template>
    <template v-else-if="name === 'chat'"><path d="M4 5h12v8H8l-4 3z" /><path d="M9 16v1h7l4 3v-9h-3" /></template>
    <path v-else-if="name === 'back'" d="m15 5-7 7 7 7" />
    <path v-else-if="name === 'down'" d="m6 9 6 6 6-6" />
    <path v-else-if="name === 'plane'" d="M20.5 4 3.5 10.7l5 1.9M20.5 4l-2.8 15-9.2-6.4M20.5 4 8.5 12.6v6l3-3.7" />
    <template v-else-if="name === 'user'"><circle cx="12" cy="8.5" r="3.5" /><path d="M5 20a7 7 0 0 1 14 0" /></template>
    <template v-else-if="name === 'ban'"><circle cx="12" cy="12" r="8.5" /><path d="m6 6 12 12" /></template>
    <path v-else-if="name === 'flag'" d="M5 21V4h11l-2 4 2 4H5" />
    <template v-else-if="name === 'qr'"><rect x="4" y="4" width="6" height="6" rx="1" /><rect x="14" y="4" width="6" height="6" rx="1" /><rect x="4" y="14" width="6" height="6" rx="1" /><path d="M14 14h2v2M20 14v.01M18 18h2v2M14 20h2M17 17v.01" /></template>
  </svg>
</template>
