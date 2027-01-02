<script setup lang="ts">
// A contact's card as a page (docs/CONTACTS_DESIGN.md LX7, mockup 03): on a
// computer it stands on the right, beside the list of contacts.
import { ref } from 'vue'
import { t } from '../../i18n'
import { inPane } from '../../im/pane'
import MePage from '../me/MePage.vue'
import PersonCard from '../profile/PersonCard.vue'
import '../../inbox' // its words: 联系人

const props = defineProps<{ handle: string }>()
const pane = inPane()
const note = ref('')
let timer = 0
function say(s: string) { note.value = s; window.clearTimeout(timer); timer = window.setTimeout(() => { note.value = '' }, 2600) }
</script>

<template>
  <div v-if="pane" class="warm" data-testid="contact-page">
    <PersonCard :handle="props.handle" inline @note="say" />
  </div>
  <MePage v-else :title="t('ix.t_contacts')" back="/messages?tab=contacts" active="messages">
    <div data-testid="contact-page"><PersonCard :handle="props.handle" inline @note="say" /></div>
  </MePage>
  <div v-if="note" class="me-toast" role="status" data-testid="contact-note">{{ note }}</div>
</template>
