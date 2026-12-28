<script setup lang="ts">
// "社区设置" (docs/FEED_PLAZA_DESIGN.md §12, Q16–Q18): the model review,
// samples, when reports hide something, the daily numbers by level, the
// pace, a store's own numbers, those who report too much, and appeals.
import { onMounted, ref } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { rules, saveRules, type CommunityRules } from './community'

const r = ref<CommunityRules | null>(null), error = ref(''), saved = ref(false), busy = ref(false)
onMounted(async () => { try { r.value = await rules() } catch (e) { error.value = communityError(e) } })
async function save() {
  if (!r.value) return
  busy.value = true; error.value = ''; saved.value = false
  try { r.value = await saveRules(r.value); saved.value = true } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
const levels = ['new', 'normal', 'limited'] as const
</script>

<template>
  <form v-if="r" class="page cys" data-testid="community-settings" @submit.prevent="save">
    <div v-if="error" class="banner bad" data-testid="cys-error">{{ error }}</div>
    <div class="card grid">
      <h3>{{ t('cy.s.ai') }}</h3>
      <label class="chk"><input v-model="r.ai_on" type="checkbox" data-testid="cys-ai" /> {{ t('cy.s.ai_on') }}</label>
      <label class="fld"><span>{{ t('cy.s.ai_model') }}</span><input v-model="r.ai_model" maxlength="100" /></label>
      <label class="fld"><span>{{ t('cy.s.ai_pic_side') }}</span><input v-model.number="r.ai_pic_side" type="number" min="320" max="1600" step="10" data-testid="cys-ai-pic-side" /></label>
      <label class="chk"><input :checked="!r.ai_pics_apart" type="checkbox" data-testid="cys-ai-pics-sheet" @change="r.ai_pics_apart = !($event.target as HTMLInputElement).checked" /> {{ t('cy.s.ai_pics_sheet') }}</label>
      <label class="fld"><span>{{ t('cy.s.ai_pic_cell') }}</span><input v-model.number="r.ai_pic_cell" type="number" min="200" max="512" step="10" :disabled="r.ai_pics_apart" data-testid="cys-ai-pic-cell" /></label>
      <small class="muted hint">{{ t('cy.s.ai_pics_sheet_hint') }}</small>
      <label class="chk"><input v-model="r.ai_tags_off" type="checkbox" data-testid="cys-ai-tags-off" /> {{ t('cy.s.ai_tags_off') }}</label>
      <small class="muted hint">{{ t('cy.s.ai_tags_off_hint') }}</small>
      <label class="fld"><span>{{ t('cy.s.sample') }}</span><input v-model.number="r.sample_pct" type="number" min="0" max="100" /></label>
      <label class="fld"><span>{{ t('cy.s.fold') }}</span><input v-model.number="r.fold_score" type="number" min="0.5" max="100" step="0.5" /></label>
      <label class="fld"><span>{{ t('cy.s.new_held') }}</span><input v-model.number="r.new_held" type="number" min="0" max="50" /></label>
      <label class="fld"><span>{{ t('cy.s.age') }}</span><input v-model.number="r.age_min" type="number" min="13" max="21" /></label>
      <label class="fld"><span>{{ t('cy.s.appeal_days') }}</span><input v-model.number="r.appeal_days" type="number" min="1" max="90" /></label>
      <h3>{{ t('cy.s.ai_write') }}</h3>
      <label class="fld"><span>{{ t('cy.s.ai_write_model') }}</span><input v-model="r.ai_write_model" maxlength="100" data-testid="cys-ai-write-model" /></label>
      <label class="fld"><span>{{ t('cy.s.ai_write_day') }}</span><input v-model.number="r.ai_write_day" type="number" min="0" max="500" data-testid="cys-ai-write-day" /></label>
    </div>
    <div class="card grid">
      <h3>{{ t('cy.s.levels') }}</h3>
      <div v-for="l in levels" :key="l" class="fld trio"><span>{{ t('cy.s.l_' + l) }}</span>
        <input v-model.number="r[l].posts" type="number" min="0" max="1000" /><input v-model.number="r[l].comments" type="number" min="0" max="10000" /><input v-model.number="r[l].likes" type="number" min="0" max="10000" /></div>
      <label class="fld"><span>{{ t('cy.s.new_days') }}</span><input v-model.number="r.new_days" type="number" min="0" max="365" /></label>
      <label class="fld"><span>{{ t('cy.s.new_writes') }}</span><input v-model.number="r.new_writes" type="number" min="0" max="1000" /></label>
      <label class="fld"><span>{{ t('cy.s.limited_days') }}</span><input v-model.number="r.limited_days" type="number" min="0" max="365" /></label>
    </div>
    <div class="card grid">
      <h3>{{ t('cy.s.pace') }}</h3>
      <label class="fld"><span>{{ t('cy.s.post_gap') }}</span><input v-model.number="r.post_gap_minutes" type="number" min="0" max="1440" /></label>
      <label class="fld"><span>{{ t('cy.s.comment_gap') }}</span><input v-model.number="r.comment_gap_secs" type="number" min="0" max="3600" /></label>
      <label class="fld"><span>{{ t('cy.s.per_post') }}</span><input v-model.number="r.comments_per_post" type="number" min="1" max="1000" /></label>
      <label class="fld"><span>{{ t('cy.s.likes_min') }}</span><input v-model.number="r.likes_per_minute" type="number" min="1" max="1000" /></label>
      <h3>{{ t('cy.s.brand') }}</h3>
      <label class="fld"><span>{{ t('cy.s.brand_posts') }}</span><input v-model.number="r.brand_posts_day" type="number" min="1" max="100" /></label>
      <label class="fld"><span>{{ t('cy.s.brand_replies') }}</span><input v-model.number="r.brand_replies_minute" type="number" min="1" max="1000" /></label>
      <h3>{{ t('cy.s.abuse') }}</h3>
      <label class="fld"><span>{{ t('cy.s.abuse_count') }}</span><input v-model.number="r.report_abuse_count" type="number" min="1" max="1000" /></label>
      <label class="fld"><span>{{ t('cy.s.abuse_pct') }}</span><input v-model.number="r.report_abuse_pct" type="number" min="1" max="100" /></label>
      <label class="fld"><span>{{ t('cy.s.abuse_weight') }}</span><input v-model.number="r.report_low_weight" type="number" min="0" max="1" step="0.1" /></label>
    </div>
    <div class="card grid">
      <h3>{{ t('cy.s.plaza') }}</h3>
      <label class="fld"><span>{{ t('cy.s.open_stores') }}</span><input v-model.number="r.plaza_open_stores" type="number" min="1" max="1000" data-testid="cys-open-stores" /></label>
      <label class="fld"><span>{{ t('cy.s.same_count') }}</span><input v-model.number="r.same_count" type="number" min="2" max="100" /></label>
      <label class="fld"><span>{{ t('cy.s.day_hour') }}</span><input v-model.number="r.plaza_day_hour" type="number" min="0" max="23" /></label>
      <label class="fld"><span>{{ t('cy.s.held_days') }}</span><input v-model.number="r.store_held_days" type="number" min="0" max="365" /></label>
      <label class="fld"><span>{{ t('cy.s.slow_post') }}</span><input v-model.number="r.slow_post_minutes" type="number" min="1" max="1440" /></label>
      <label class="fld"><span>{{ t('cy.s.slow_comment') }}</span><input v-model.number="r.slow_comment_secs" type="number" min="1" max="3600" /></label>
    </div>
    <div class="foot">
      <button class="btn primary" :disabled="busy" data-testid="cys-save">{{ t('cy.s.save') }}</button>
      <span v-if="saved" class="small" style="color:var(--ok)" data-testid="cys-saved">✓ {{ t('cy.s.saved') }}</span>
    </div>
  </form>
  <div v-else-if="error" class="banner bad">{{ error }}</div>
</template>

<style scoped>
.cys { display: grid; gap: 12px; max-width: 860px; }
.grid { display: grid; gap: 10px; }
h3 { margin: 6px 0 0; font-size: 15px; }
.chk { display: flex; gap: 8px; align-items: center; }
.fld { display: grid; grid-template-columns: minmax(0, 1fr) 120px; gap: 10px; align-items: center; }
.fld.trio { grid-template-columns: minmax(0, 1fr) repeat(3, 80px); }
.fld input { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 100%; box-sizing: border-box; }
.foot { display: flex; gap: 12px; align-items: center; }
@media (max-width: 600px) { .fld, .fld.trio { grid-template-columns: 1fr; } }
</style>
