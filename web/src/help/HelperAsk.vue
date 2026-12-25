<script setup lang="ts">
// The "?" in the top bar of a desk where people tap fast (docs/HELPER_DESIGN.md
// ZS8: 堂食下单, 外卖下单, 平台下单, 排队叫号, 配送调度): the helper's panel,
// without a button floating over the desk. With the menu in a drawer (a
// phone, a folded menu) the "?" is in the back office's own top bar instead.
import './helpStrings'
import { t } from '../i18n'
import { helper, openPanel, platformOn } from './helper'
</script>

<template>
  <button v-if="platformOn() && helper.side" type="button" class="fh-deskq" :aria-label="t('fh.desk')" :title="t('fh.desk') + ' (Ctrl K)'"
    data-testid="helper-desk" @click="openPanel()">?</button>
</template>

<style>
.fh-deskq { flex: none; width: 30px; height: 30px; border-radius: 50%; border: 1.5px solid #f0c25e; background: #a02c20; color: #fff; font-weight: 700; font-size: 15px;
  line-height: 1; cursor: pointer; padding: 0; display: inline-grid; place-items: center; }
.fh-deskq:focus-visible { outline: 3px solid #f0c25e; outline-offset: 2px; }
.shell.drawer .shell-main .fh-deskq { display: none; }
</style>
