<script setup lang="ts">
// On the open API's sandbox site every page says so (docs/OPEN_API_DESIGN.md
// §10): the stores there are made up and wiped every Sunday. A small tab
// hanging from the top edge, which taps go through: the bottom of the
// phone pages is their navigation.
import { extend, t } from '../../i18n'

extend({
  'sb.bar': ['沙箱站：测试数据，每周日清空重建', 'Sandbox: test data, wiped every Sunday'],
})
</script>

<template>
  <div class="sandbox-bar" role="note" data-testid="sandbox-bar">{{ t('sb.bar') }}</div>
</template>

<style scoped>
.sandbox-bar { position: fixed; left: 50%; top: 0; transform: translateX(-50%); z-index: 9000; pointer-events: none;
  max-width: calc(100vw - 140px); padding: 0 10px; border-radius: 0 0 8px 8px; background: rgba(122, 75, 0, .9); color: #fff;
  font-size: 11px; line-height: 16px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
