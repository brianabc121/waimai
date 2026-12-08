<script setup lang="ts">
// The right way and a common mistake side by side (docs/TRAINING_DESIGN.md §5.2).
import { t } from '../../i18n'
import { fileUrl } from '../../training'
import './itemStrings'

defineProps<{ right: number; wrong: number }>()
</script>

<template>
  <div class="tsp" data-testid="step-pair">
    <figure class="ok"><img :src="fileUrl(right)" alt="" draggable="false" /><figcaption>✓ {{ t('trn.pair.right') }}</figcaption></figure>
    <figure class="bad"><img :src="fileUrl(wrong)" alt="" draggable="false" /><figcaption>✗ {{ t('trn.pair.wrong') }}</figcaption></figure>
  </div>
</template>

<style>
.tsp { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; padding: 8px; background: #f4f1ec; width: 100%; }
.tsp figure { margin: 0; border-radius: 10px; overflow: hidden; border: 3px solid; background: #fff; display: grid; }
.tsp figure.ok { border-color: #3c9a3a; } .tsp figure.bad { border-color: #d0453a; }
.tsp figure img { width: 100%; max-height: none; aspect-ratio: 1; object-fit: cover; display: block; }
.tsp figcaption { text-align: center; font-weight: 700; padding: 4px; color: #fff; }
.tsp .ok figcaption { background: #3c9a3a; } .tsp .bad figcaption { background: #d0453a; }
</style>
