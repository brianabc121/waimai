<script setup lang="ts">
// The badge of the platform's own support (docs/IM_UX_DESIGN.md §5.2). It
// goes by the kind of conversation, never by a name or a picture, so a store
// or a person who calls themselves "support" does not get it.
import { extend, t } from '../../i18n'

extend({
  'ix.official': ['官方', 'Official'],
  'ix.official_hint': ['河马点餐官方客服。别人的名字或头像再像，也不会有这个标识。', 'Hippo Order\'s own support. Nobody else can have this badge, whatever their name or picture.'],
})
</script>

<template>
  <span class="offb" :title="t('ix.official_hint')" data-testid="official-badge">
    <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3l7.5 2.8v5.7c0 4.6-3.2 7.8-7.5 9-4.3-1.2-7.5-4.4-7.5-9V5.8z" /><path d="m8.6 12.2 2.4 2.4 4.4-4.8" /></svg>{{ t('ix.official') }}
  </span>
</template>

<style scoped>
.offb { display: inline-flex; align-items: center; gap: 2px; flex: none; height: 17px; padding: 0 5px 0 3px; border-radius: 5px;
  background: #a02c20; color: #fff6e3; font-size: 11px; font-weight: 700; line-height: 1; letter-spacing: .5px; white-space: nowrap; vertical-align: 2px; cursor: help; }
.offb svg { color: #f4cf73; flex: none; }
</style>
