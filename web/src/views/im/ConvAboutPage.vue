<script setup lang="ts">
// A conversation's information as a page of its own (docs/IM_UX_DESIGN.md
// §6.16): a phone, and the right half on an iPad.
import { t } from '../../i18n'
import MePage from '../me/MePage.vue'
import ConvAbout from './ConvAbout.vue'

defineProps<{ kind: string; id: string }>()
</script>

<template>
  <MePage :title="t('ix.ab_title')" back="/messages" active="messages">
    <ConvAbout :kind="kind" :id="Number(id)" />
  </MePage>
</template>
