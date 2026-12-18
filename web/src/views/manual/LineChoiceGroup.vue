<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { t } from '../../i18n'

const props = defineProps<{
  name: string
  title: string
  rule: string
  incomplete?: boolean
  addonSearch?: boolean
  singleChoice?: boolean
  choices: {
    id: number
    label: string
    searchText: string
    selected: boolean
    code?: string
    price?: string
    status?: string
    disabled?: boolean
  }[]
}>()
const emit = defineEmits<{ choose: [id: number]; addFromSearch: [id: number] }>()
const query = ref('')
const addonListOpen = ref(false)
const addonToggle = ref<HTMLButtonElement>()
const disclosure = ref<HTMLDetailsElement>()
const heading = ref<HTMLElement>()
const bodyId = useId()
const listId = useId()
const searchLabel = computed(() => t(props.addonSearch ? 'vo.addon_ph' : 'vo.option_search'))
const selected = computed(() => props.choices.filter(choice => choice.selected).map(choice => choice.label))
const summary = computed(() => selected.value.length > 2
  ? `${selected.value.slice(0, 2).join(' · ')} +${selected.value.length - 2}` : selected.value.join(' · '))
const visible = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.choices
  return props.choices.map(choice => {
    const code = choice.code?.toLowerCase()
    const rank = code === q ? 0 : code?.startsWith(q) ? 1 : choice.searchText.toLowerCase().includes(q) ? 2 : 3
    return { choice, rank }
  }).filter(match => match.rank < 3).sort((a, b) => a.rank - b.rank).map(match => match.choice)
})
watch(query, text => {
  if (text.trim()) openAddonList()
})
function openAddonList() {
  if (props.addonSearch) addonListOpen.value = true
}
function toggleAddonList() {
  addonListOpen.value = !addonListOpen.value
  addonToggle.value?.focus()
}
function onBodyFocusOut(event: FocusEvent) {
  if (!props.addonSearch) return
  const body = event.currentTarget as HTMLElement
  const next = event.relatedTarget
  if (!(next instanceof Node) || !body.contains(next)) addonListOpen.value = false
}
function preserveAddonFocus(event: MouseEvent) {
  if (props.addonSearch) event.preventDefault()
}
function closeAddonList() {
  addonListOpen.value = false
  query.value = ''
}
function onDisclosureToggle(event: Event) {
  if (props.addonSearch && !(event.currentTarget as HTMLDetailsElement).open) closeAddonList()
}
function dismissAddonList(event: KeyboardEvent) {
  if (!props.addonSearch || !addonListOpen.value || event.isComposing) return
  event.preventDefault()
  addonListOpen.value = false
  addonToggle.value?.focus()
}
async function collapseSelected(id: number) {
  await nextTick()
  if (!disclosure.value?.open || !props.choices.some(choice => choice.id === id && choice.selected)) return false
  disclosure.value.open = false
  closeAddonList()
  heading.value?.focus()
  return true
}
async function addMatch(event: KeyboardEvent) {
  if (!props.addonSearch || event.isComposing) return
  event.preventDefault()
  const match = visible.value[0]
  if (!addonListOpen.value || !query.value.trim() || !match || match.disabled) return
  emit('addFromSearch', match.id)
  if (props.singleChoice && await collapseSelected(match.id)) return
  closeAddonList()
}
async function choose(id: number) {
  emit('choose', id)
  if (props.singleChoice && await collapseSelected(id)) return
  if (props.addonSearch) {
    closeAddonList()
    addonToggle.value?.focus()
  }
}
</script>

<template>
  <div class="choice-group" :class="{ incomplete }">
    <details ref="disclosure" :name="name" class="choice-disclosure" @toggle="onDisclosureToggle">
      <summary ref="heading" class="choice-heading" data-testid="mo-expand-options" :aria-controls="bodyId">
        <span class="choice-title"><b>{{ title }}</b><span class="choice-rule">{{ rule }}</span></span>
        <span class="choice-summary" :class="{ 'is-selected': selected.length > 0 }" :title="selected.join(' · ')">{{ summary || '—' }}</span>
        <svg class="choice-arrow" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="m4 6 4 4 4-4" /></svg>
      </summary>
    </details>
    <div v-if="$slots.selected" class="choice-selection">
      <slot name="selected" />
    </div>
    <div :id="bodyId" class="choice-body" :class="{ 'addon-choices': addonSearch }" @keydown.esc="dismissAddonList" @focusout="onBodyFocusOut">
      <div v-if="addonSearch || choices.length > 8" class="choice-search-field" :class="{ 'has-toggle': addonSearch }">
        <input v-model="query" type="search" class="choice-search" :aria-label="searchLabel"
          :placeholder="searchLabel" :data-testid="addonSearch ? 'mo-addon-q' : 'mo-option-search'"
          @focus="openAddonList" @click="openAddonList" @keydown.enter="addMatch" />
        <button v-if="addonSearch" ref="addonToggle" type="button" class="choice-list-toggle" data-testid="mo-addon-dropdown"
          :aria-label="`${t(addonListOpen ? 'nav.collapse' : 'nav.expand')} ${title}`" :aria-expanded="addonListOpen"
          :aria-controls="listId" @mousedown.prevent @click="toggleAddonList">
          <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="m4 6 4 4 4-4" /></svg>
        </button>
      </div>
      <div v-show="!addonSearch || addonListOpen" :id="listId" class="choice-list"
        data-testid="mo-option-list" role="group" :aria-label="title">
        <button v-for="choice in visible" :key="choice.id" type="button" class="choice-entry" :aria-pressed="choice.selected"
          :disabled="choice.disabled" data-testid="mo-option" @mousedown="preserveAddonFocus" @click="choose(choice.id)">
          <span class="choice-name"><small v-if="choice.code">{{ choice.code }}</small>{{ choice.label }}</span>
          <span v-if="choice.status" class="choice-status">{{ choice.status }}</span>
          <span v-if="choice.price" class="choice-price">{{ choice.price }}</span>
          <span class="choice-check" aria-hidden="true">{{ choice.selected ? '✓' : '' }}</span>
        </button>
        <p v-if="!visible.length" class="choice-empty">{{ t('vo.no_match') }}</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.choice-group { --choice-blue-bg: #eef6ff; --choice-blue-border: #bdd6ec; --choice-blue-line: #d3e4f4;
  --choice-blue-hover: #e0effd; --choice-blue-selected: #cfe5fb; --choice-blue-ink: #244c73;
  min-width: 0; border: 1px solid var(--line); border-radius: 7px; background: #fffaf0; overflow: hidden; }
.choice-group:has(> .choice-selection:not(:empty)) { border-color: #dec797; }
.choice-group:has(> .choice-selection:not(:empty)) .choice-heading { background: #f8edd7; }
.choice-heading { display: flex; align-items: center; gap: 8px; padding: 6px 9px; min-height: 34px; cursor: pointer; list-style: none; }
.choice-heading::-webkit-details-marker { display: none; }
.choice-heading:focus-visible { outline: 2px solid var(--brand); outline-offset: -2px; }
.choice-entry:focus-visible { outline: 2px solid #3975b3; outline-offset: -2px; }
.choice-title { display: flex; align-items: baseline; flex-wrap: wrap; gap: 3px 7px; min-width: 0; overflow-wrap: anywhere; font-size: 13px; }
.choice-rule, .choice-summary, .choice-arrow { color: var(--muted); font-size: 12px; }
.incomplete .choice-rule { color: var(--brand-dark); font-weight: 600; }
.choice-summary { max-inline-size: 46%; min-width: 0; margin-inline-start: auto; padding: 2px 6px; border: 1px solid transparent;
  border-radius: 5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.choice-summary.is-selected { background: var(--choice-blue-selected); border-color: #a6c7e5; color: var(--choice-blue-ink); font-weight: 600; }
.choice-arrow { flex: none; }
.choice-disclosure[open] .choice-arrow { transform: rotate(180deg); }
.choice-body { display: grid; gap: 6px; padding: 6px; border-top: 1px solid var(--line); }
.choice-disclosure:not([open]) ~ .choice-body { display: none; }
.addon-choices { --choice-active-bg: #ffe2cd; }
.choice-selection { display: grid; padding-inline: 9px; border-block-start: 1px solid var(--line); }
.choice-selection:empty { display: none; }
.choice-search-field { display: flex; min-width: 0; }
.choice-search { flex: 1; min-width: 0; padding: 5px 8px; min-height: 31px; border: 1px solid var(--line); border-radius: 5px; background: #fff; color: var(--ink); font: inherit; }
.choice-search-field.has-toggle { border: 1px solid var(--choice-blue-border); border-radius: 5px; overflow: hidden; }
.choice-search-field.has-toggle:focus-within { outline: 2px solid #3975b3; outline-offset: -1px; }
.has-toggle .choice-search { border: 0; border-radius: 0; outline: none; background: var(--choice-active-bg); color: var(--choice-blue-ink); }
.has-toggle .choice-search::placeholder { color: #4d6783; opacity: 1; }
.choice-list-toggle { display: grid; place-items: center; inline-size: 36px; padding: 0; border: 0; border-inline-start: 1px solid var(--choice-blue-border);
  background: var(--choice-blue-bg); color: var(--choice-blue-ink); cursor: pointer; }
.choice-list-toggle:hover, .choice-list-toggle[aria-expanded="true"] { background: var(--choice-blue-selected); }
.choice-list-toggle[aria-expanded="true"] svg { transform: rotate(180deg); }
.choice-list { max-block-size: 184px; overflow-y: auto; border: 1px solid var(--choice-blue-border); border-radius: 5px; background: var(--choice-blue-bg); }
.choice-entry { display: flex; align-items: center; gap: 7px; width: 100%; min-height: 33px; padding: 5px 8px; border: 0;
  background: transparent; color: #273f57; text-align: start; font: inherit; font-size: 13px; cursor: pointer; }
.choice-entry + .choice-entry { border-top: 1px solid var(--choice-blue-line); }
.choice-entry:hover:not([aria-pressed="true"]):not(:disabled) { background: var(--choice-blue-hover); }
.choice-entry[aria-pressed="true"] { background: var(--choice-active-bg, var(--choice-blue-selected)); color: var(--choice-blue-ink); }
.choice-entry:disabled { color: var(--muted); opacity: .65; cursor: default; }
.choice-name { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.choice-name small { margin-inline-end: 6px; color: var(--muted); font-size: 11px; }
.choice-status, .choice-price { font-size: 12px; }
.choice-price { font-variant-numeric: tabular-nums; }
.choice-check { flex: 0 0 13px; text-align: center; font-weight: 700; }
.choice-empty { margin: 0; padding: 8px; color: var(--muted); font-size: 12px; }
@media (max-width: 1000px) { .choice-search { scroll-margin-bottom: 150px; } }
</style>
