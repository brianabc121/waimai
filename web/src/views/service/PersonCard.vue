<script setup lang="ts">
// A person on a service store's page (docs/SERVICE_STORE_STYLE_DESIGN.md FD7):
// who they are, how guests liked them, what they are good at and when they
// are free; at a hairdresser's what they ask too (FD20). A tap opens their page (PersonSheet); nothing is booked by it.
import type { PublicStaff } from '../../service'
import { t } from '../../i18n'
import './lookStrings'

defineProps<{ p: PublicStaff; next?: string; price?: string }>()
defineEmits<{ open: [] }>()
</script>

<template>
  <button type="button" class="pc" :data-testid="'svc-person-' + p.name" @click="$emit('open')">
    <img v-if="p.photo" v-small="60" :src="p.photo" alt="" loading="lazy" /><span v-else class="ph" aria-hidden="true">{{ p.name.slice(0, 1) }}</span>
    <b class="nm">{{ p.name }}</b>
    <span v-if="p.level_name || p.certified" class="lv"><i v-if="p.level_name">{{ p.level_name }}</i><i v-if="p.certified" class="cert">{{ t('bk.lc.certified') }}</i></span>
    <span v-if="p.stars" class="st"><span data-testid="svc-person-stars">★ {{ p.stars.toFixed(1) }}</span> <small>{{ t('bk.s.n_reviews', { n: p.reviews }) }}</small></span>
    <span v-if="p.tags.length" class="tg">{{ p.tags.slice(0, 2).join(' · ') }}</span>
    <span v-if="next" class="nx">{{ t('bk.s.from', { time: next }) }}</span>
    <span v-if="price" class="pr" data-testid="svc-person-price">{{ price }}</span>
    <span class="go">{{ t('bk.s.book_them') }}</span>
  </button>
</template>

<style scoped>
.pc { display: flex; flex-direction: column; align-items: center; gap: 3px; min-width: 0; padding: 11px 8px 10px; border: 1px solid #efe3d1; border-radius: 14px; background: #fffdf9; font: inherit; color: var(--ink); cursor: pointer; text-align: center; }
.pc:hover { border-color: #dcc39c; }
.pc img, .ph { width: 58px; height: 58px; border-radius: 50%; object-fit: cover; flex: none; }
.ph { background: #f4e7d3; display: grid; place-items: center; font-weight: 700; font-size: 20px; color: var(--brand); }
.nm { font-size: 14.5px; max-width: 100%; overflow-wrap: anywhere; }
.lv { display: flex; flex-wrap: wrap; justify-content: center; gap: 3px; }
.lv i { font-style: normal; font-size: 11px; line-height: 16px; padding: 0 5px; border-radius: 5px; background: #fdeec6; color: #8a5a10; }
.lv .cert { background: #e6f4ea; color: #1f7a3f; }
.st { font-size: 12.5px; color: #b8741a; font-weight: 700; } .st small { color: var(--muted); font-weight: 400; font-size: 12px; }
.tg { font-size: 12px; color: var(--muted); max-width: 100%; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
.nx { font-size: 12px; font-weight: 600; color: #1f7a3f; }
.pr { font-size: 12.5px; font-weight: 700; color: var(--red, var(--brand)); max-width: 100%; overflow-wrap: anywhere; }
.go { margin-top: auto; border: 1.3px solid var(--brand); color: var(--brand); background: #fff; border-radius: 999px; padding: 2px 14px; font-size: 13px; line-height: 20px; font-weight: 600; }
</style>
