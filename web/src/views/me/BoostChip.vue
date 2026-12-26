<script setup lang="ts">
// 推一推 on a row of 我的闲置 / 我的房源 / 我的黄页 (docs/LISTING_ADS_DESIGN.md
// §9.2, 效果图 04 ①): a 推一推 on now says so (days left, today's spend of
// the day's most) and opens it; a listing that is up has the button. Why
// one cannot be promoted is said on its page, where it can be fixed.
import { t } from '../../i18n'
import { boostLine, boostTo, type BoostKind, type TgBoost } from '../../tgBoost'

defineProps<{ kind: BoostKind; code: string | number; boost?: TgBoost; can?: boolean }>()
</script>

<template>
  <router-link v-if="boost" :to="boostTo(kind, code)" class="bon" data-testid="boost-on" :data-id="boost.id">✓ {{ boostLine(boost) }}</router-link>
  <router-link v-else-if="can" :to="boostTo(kind, code)" class="btn small primary" data-help="boost-go" data-testid="boost-go">{{ t('tb.b.go') }}</router-link>
</template>

<style scoped>
.bon { display: inline-flex; align-items: center; font-size: 12px; color: #23784b; background: #eaf6ee; border-radius: 6px; padding: 2px 8px; text-decoration: none; }
</style>
