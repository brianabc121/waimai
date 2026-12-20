<script setup lang="ts">
// The way to report the store (必用): the platform's form.
import { t } from '../../../i18n'
import { useShell } from '../shell'
const sh = useShell()
</script>

<template>
  <button type="button" data-testid="report" @click="sh.report()">{{ t('sf.report') }}</button>
</template>
