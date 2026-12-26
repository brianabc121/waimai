<script setup lang="ts">
// The label of an account of the platform (docs/OPS_API_DESIGN.md YY12):
// purple, beside its name. Where its words show goes by the account's
// setting: "everywhere" beside the name wherever it is, "profile" on its
// page and card only (page). Like 商家 and 官方 it goes by who the account
// is, never by a name. With link (where it is not inside a link already) a
// tap opens "关于运营号"; elsewhere it says why on a long press or hover.
import { computed } from 'vue'
import { t } from '../../i18n'
import { opsAboutPath, opsShown, opsText, type OpsTag } from '../../ops'

const props = defineProps<{ tag?: OpsTag; page?: boolean; link?: boolean }>()
const shown = computed(() => opsShown(props.tag, props.page))
</script>

<template>
  <template v-if="shown && tag">
    <router-link v-if="link" :to="opsAboutPath" class="opsb" :title="t('ops.hint')" data-testid="ops-badge" :data-label="tag.label" @click.stop>{{ opsText(tag.text) }}</router-link>
    <span v-else class="opsb" :title="t('ops.hint')" data-testid="ops-badge" :data-label="tag.label">{{ opsText(tag.text) }}</span>
  </template>
</template>

<style scoped>
.opsb { display: inline-flex; align-items: center; flex: none; height: 17px; padding: 0 5px; border-radius: 5px; margin-inline-start: 4px;
  background: #efe8fb; color: #5b2fa6; border: 1px solid #c9b5ee; box-sizing: border-box; font-size: 11px; font-weight: 700; line-height: 1;
  white-space: nowrap; vertical-align: 2px; text-decoration: none; font-style: normal; cursor: help; }
</style>
