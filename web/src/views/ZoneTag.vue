<script setup lang="ts">
// A delivery area's name as a tag in the area's colour, the one set on the
// delivery map page (docs/MAP_ZONES_DESIGN.md §11). Every back-office screen
// that names an area uses it, so an area looks the same everywhere.
import { computed } from 'vue'
import { zoneColor } from '../zoneColor'

const props = defineProps<{ name: string; color?: string | null }>()
const c = computed(() => zoneColor(props.color))
</script>

<template>
  <span class="zone-tag" :style="{ '--zc': c }" :data-zone-color="c" data-testid="zone-tag">{{ name }}</span>
</template>

<style>
.zone-tag { display: inline-block; max-width: 100%; padding: 0 6px; border-radius: 5px; font-size: 11.5px; font-weight: 650;
  line-height: 18px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; vertical-align: middle;
  border: 1px solid #d8d0c8; background: #f3efea; color: #4a4038;
  border-color: color-mix(in srgb, var(--zc) 45%, #fff); background: color-mix(in srgb, var(--zc) 13%, #fff);
  color: color-mix(in srgb, var(--zc) 62%, #000); }
@media print { .zone-tag { border-color: #999; background: none; color: #000; } }
</style>
