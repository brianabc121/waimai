<script setup lang="ts">
// A person's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md §7): by note, how often
// and when each phrase was last written, ✕ to take one out. Only they see it.
import { intlTag, t } from '../i18n'
import type { MemField, MemSection } from '../noteMemory'
import '../noteMemoryStrings'

const props = defineProps<{ title: string; sub: string; foot: string; sections: MemSection[]; itemName?: string; bottom?: boolean; empty?: string }>()
const emit = defineEmits<{ close: []; forget: [field: MemField, text: string] }>()
const head = (s: MemSection) => s.key === 'item_this' ? t('nm.f.item_this', { name: props.itemName ?? '' }) : t('nm.f.' + s.key)
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag() === 'en' ? 'en-GB' : intlTag(), { month: 'short', day: 'numeric' })
</script>

<template>
  <div class="nmm-mask" :class="{ bottom }" @click.self="emit('close')">
    <div class="nmm" role="dialog" :aria-label="title" data-testid="nm-sheet">
      <div class="hd"><div><b>{{ title }}</b><small>{{ sub }}</small></div>
        <button type="button" class="x" :aria-label="t('nm.close')" data-testid="nm-close" @click="emit('close')">✕</button></div>
      <div class="bd">
        <slot />
        <p v-if="!sections.length" class="empty" data-testid="nm-empty">{{ empty || t('nm.empty') }}</p>
        <section v-for="s in sections" :key="s.key">
          <h4>{{ head(s) }}</h4>
          <div v-for="l in s.lines" :key="l.text" class="r" data-testid="nm-row">
            <span class="t">{{ l.text }}</span><span class="m">{{ t('nm.meta', { n: l.uses, d: day(l.last_at) }) }}</span>
            <button type="button" class="del" :aria-label="t('nm.del', { s: l.text })" data-testid="nm-del" @click="emit('forget', l.field, l.text)">✕</button>
          </div>
        </section>
        <p class="ft">{{ foot }}</p>
        <slot name="foot" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.nmm-mask { position: fixed; inset: 0; background: rgba(40, 20, 10, .42); display: grid; place-items: center; z-index: 120; }
.nmm-mask.bottom { place-items: end stretch; }
.nmm { background: #fffaf2; border-radius: 16px; width: min(520px, 94vw); max-height: 86vh; display: flex; flex-direction: column;
  box-shadow: 0 12px 40px rgba(40, 20, 10, .3); color: #3b1f14; }
.bottom .nmm { width: 100%; border-radius: 16px 16px 0 0; }
@media (min-width: 720px) {
  .nmm-mask.bottom { place-items: center; }
  .bottom .nmm { width: min(520px, 94vw); border-radius: 16px; }
}
.hd { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; padding: 16px 18px 10px; border-bottom: 1px solid #eadcc8; }
.hd b { font-size: 18px; display: block; }
.hd small { color: #8a7362; font-size: 13px; }
.x { border: 0; background: #f1e6d6; width: 34px; height: 34px; border-radius: 50%; font-size: 15px; color: #6b5444; cursor: pointer; flex: none; }
.bd { overflow: auto; padding: 6px 18px 18px; }
h4 { margin: 14px 0 6px; font-size: 13px; color: #8a7362; font-weight: 700; }
.r { display: flex; align-items: center; gap: 10px; background: #fff; border: 1px solid #eadcc8; border-radius: 10px; padding: 8px 8px 8px 12px; margin-bottom: 6px; }
.r .t { font-size: 15px; font-weight: 600; flex: 1; min-width: 0; overflow-wrap: anywhere; }
.r .m { font-size: 12.5px; color: #8a7362; white-space: nowrap; }
.del { border: 0; background: #f6ece0; color: #8f251b; width: 30px; height: 30px; border-radius: 50%; font-size: 13px; flex: none; cursor: pointer; }
.empty { color: #8a7362; font-size: 14px; margin: 16px 0 4px; line-height: 1.6; }
.ft { font-size: 12.5px; color: #8a7362; margin: 12px 0 0; line-height: 1.6; }
</style>
