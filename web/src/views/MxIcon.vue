<script setup lang="ts">
// Line icons of the menu page (MenuView, OptionTemplates) and the order details (OrdersView).
defineProps<{ name: 'folder' | 'search' | 'dots' | 'grip' | 'list' | 'grid' | 'eye' | 'trash' | 'plus' | 'info' | 'sliders' | 'book'
  | 'print' | 'copy' | 'pin' | 'user' | 'check' | 'chat' | 'bike' | 'helmet' | 'edit' | 'history' | 'note' | 'lock' | 'up' | 'down' | 'cash' | 'card' | 'wallet'; size?: number }>()
</script>

<template>
  <svg class="mxi" :width="size ?? 18" :height="size ?? 18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
    stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path v-if="name === 'folder'" d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
    <template v-else-if="name === 'search'"><circle cx="11" cy="11" r="6.5" /><path d="m20 20-4.2-4.2" /></template>
    <template v-else-if="name === 'dots'"><circle cx="5" cy="12" r="1.3" fill="currentColor" /><circle cx="12" cy="12" r="1.3" fill="currentColor" /><circle cx="19" cy="12" r="1.3" fill="currentColor" /></template>
    <template v-else-if="name === 'grip'"><circle cx="9" cy="6" r="1.2" fill="currentColor" /><circle cx="15" cy="6" r="1.2" fill="currentColor" /><circle cx="9" cy="12" r="1.2" fill="currentColor" />
      <circle cx="15" cy="12" r="1.2" fill="currentColor" /><circle cx="9" cy="18" r="1.2" fill="currentColor" /><circle cx="15" cy="18" r="1.2" fill="currentColor" /></template>
    <path v-else-if="name === 'list'" d="M5 7h14M5 12h14M5 17h14" />
    <template v-else-if="name === 'grid'"><rect x="4" y="4" width="6.5" height="6.5" rx="1.5" /><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5" />
      <rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5" /><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5" /></template>
    <template v-else-if="name === 'eye'"><path d="M2 12s3.6-6.5 10-6.5S22 12 22 12s-3.6 6.5-10 6.5S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></template>
    <path v-else-if="name === 'trash'" d="M4 7h16M9 7V4.5h6V7M6.5 7l1 13h9l1-13M10 11v5M14 11v5" />
    <path v-else-if="name === 'plus'" d="M12 5v14M5 12h14" />
    <template v-else-if="name === 'info'"><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></template>
    <path v-else-if="name === 'sliders'" d="M4 7h10M18 7h2M4 17h4M12 17h8M16 5v4M10 15v4" />
    <path v-else-if="name === 'book'" d="M12 6.5C10.3 5.2 7.8 4.8 4 5v13c3.8-.2 6.3.2 8 1.5 1.7-1.3 4.2-1.7 8-1.5V5c-3.8-.2-6.3.2-8 1.5zM12 6.5v13" />
    <template v-else-if="name === 'print'"><path d="M7 9V3h10v6" /><rect x="3" y="9" width="18" height="8" rx="2" /><path d="M7 14h10v7H7z" /></template>
    <template v-else-if="name === 'copy'"><rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3" /></template>
    <template v-else-if="name === 'pin'"><path d="M12 21s-7-6.2-7-11.5A7 7 0 0 1 19 9.5C19 14.8 12 21 12 21z" /><circle cx="12" cy="9.5" r="2.5" /></template>
    <template v-else-if="name === 'user'"><circle cx="12" cy="8" r="4" /><path d="M4 21a8 8 0 0 1 16 0" /></template>
    <path v-else-if="name === 'check'" d="m5 12.5 4.5 4.5L19 7" />
    <path v-else-if="name === 'chat'" d="M4.5 6.5A2.5 2.5 0 0 1 7 4h10a2.5 2.5 0 0 1 2.5 2.5v7A2.5 2.5 0 0 1 17 16h-5l-4.5 4v-4H7a2.5 2.5 0 0 1-2.5-2.5z" />
    <template v-else-if="name === 'bike'"><circle cx="6" cy="17" r="3" /><circle cx="18" cy="17" r="3" /><path d="M6 17h5l3-7h3l1 7M14 10l-2-4H9" /></template>
    <template v-else-if="name === 'helmet'"><path d="M4 12a8.5 8.5 0 0 1 17 0v4.5l-7 3.5-3-3v-4L4 12Zm0 0-2 3h9m3 5-2 2" /><circle cx="13.5" cy="13.5" r="2" /></template>
    <template v-else-if="name === 'edit'"><path d="M4 20h4L19 9l-4-4L4 16z" /><path d="m13.5 6.5 4 4" /></template>
    <template v-else-if="name === 'history'"><path d="M3 12a9 9 0 1 0 3-6.7L3 8" /><path d="M3 3v5h5M12 7v5l3 2" /></template>
    <template v-else-if="name === 'note'"><path d="M5 4h14v12l-4 4H5z" /><path d="M15 20v-4h4M8 9h8M8 13h5" /></template>
    <template v-else-if="name === 'lock'"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></template>
    <path v-else-if="name === 'up'" d="m6 15 6-6 6 6" />
    <path v-else-if="name === 'down'" d="m6 9 6 6 6-6" />
    <template v-else-if="name === 'cash'"><rect x="2.5" y="6" width="19" height="12" rx="2" /><circle cx="12" cy="12" r="2.6" /><path d="M6 12h.01M18 12h.01" /></template>
    <template v-else-if="name === 'card'"><rect x="2.5" y="5" width="19" height="14" rx="2.5" /><path d="M2.5 10h19M6.5 15h4" /></template>
    <template v-else-if="name === 'wallet'"><path d="M17 7.5V5.5a1.5 1.5 0 0 0-1.9-1.4L4.6 6.6A2 2 0 0 0 3 8.5V18a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V9.5a2 2 0 0 0-2-2H5" /><path d="M16.5 13.8h.01" /></template>
  </svg>
</template>

<style scoped>
.mxi { display: inline-block; vertical-align: middle; flex: none; }
</style>
