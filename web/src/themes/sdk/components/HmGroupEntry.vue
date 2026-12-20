<script setup lang="ts">
// The way into the brand's customer group (a ready-made block); nothing when it has none.
import GroupEntry from '../../../views/groups/GroupEntry.vue'
import { useShell } from '../shell'

const sh = useShell()
</script>

<template>
  <GroupEntry :slug="sh.slug" />
</template>
