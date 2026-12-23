<script setup lang="ts">
// One endpoint on the developers' page: its line, and open, what it takes
// and the call in the chosen language.
import { computed } from 'vue'
import { shown, t } from '../../i18n'
import { exampleOf, opID, said, sample, zhOf, type Lang, type Op } from './devCode'

const props = defineProps<{ op: Op; base: string; envVar: string; lang: Lang; open: boolean; copied: string }>()
const emit = defineEmits<{ toggle: []; copy: [id: string, text: string] }>()

const id = computed(() => opID(props.op))
// a sentence of the description, in Chinese for a reader of Chinese when the description has it
const say = (en?: string, zh?: string) => said(shown.value === 'zh' || shown.value === 'zh-Hant', en, zh)
const code = computed(() => props.open ? sample(props.lang, props.op, props.base, props.envVar) : '')
const body = computed(() => props.open && props.op.body ? JSON.stringify(exampleOf(props.op.body), null, 2) : '')
const limit = (c: string) => t('dv.r.limit.' + (c || 'none'))
</script>

<template>
  <div :id="id" class="op" :class="{ open }" :data-op="op.method + ' ' + op.path">
    <button type="button" class="op-head" :aria-expanded="open" @click="emit('toggle')">
      <span class="m" :class="op.method.toLowerCase()">{{ op.method }}</span>
      <code class="p">{{ op.path }}</code>
      <span class="s" data-testid="dv-op-summary">{{ say(op.summary, op.summaryZh) }}</span>
      <span v-if="op.money" class="tag money-tag" :title="t('dv.r.money')">{{ t('dv.tag.money') }}</span>
      <span v-if="op.retiring" class="tag retiring-tag" data-testid="dv-retiring-tag">{{ t('dv.tag.retiring') }}</span>
    </button>
    <div v-if="open" class="op-body">
      <p v-if="op.retiring" class="retiring" data-testid="dv-retiring">{{ t('dv.r.retiring', { since: op.retiring.since, sunset: op.retiring.sunset, instead: op.retiring.instead }) }}</p>
      <dl class="facts">
        <template v-if="op.perms.length || op.tag !== 'platform'">
          <dt>{{ t('dv.r.perm') }}</dt>
          <dd><code v-for="p in op.perms" :key="p" class="perm">{{ p }}</code><span v-if="!op.perms.length">{{ t('dv.r.any') }}</span></dd>
        </template>
        <dt>{{ t('dv.r.limit') }}</dt><dd>{{ limit(op.limit) }}</dd>
        <template v-if="op.money"><dt>{{ t('dv.tag.money') }}</dt><dd>{{ t('dv.r.money') }}</dd></template>
      </dl>
      <template v-if="op.params.length">
        <h4>{{ t('dv.r.params') }}</h4>
        <table class="params">
          <tbody>
            <tr v-for="p in op.params" :key="p.in + p.name">
              <td><code>{{ p.name }}</code></td>
              <td class="muted">{{ t('dv.r.in.' + p.in) }}<template v-if="p.required"> · {{ t('dv.r.required') }}</template></td>
              <td>{{ say(p.description, p.descriptionZh) }}</td>
            </tr>
          </tbody>
        </table>
      </template>
      <template v-if="body">
        <h4>{{ t('dv.r.body') }}</h4>
        <p v-if="op.body?.description" class="muted">{{ say(op.body.description, zhOf(op.body)) }}</p>
        <div v-if="op.bodyFields.length" class="fields-box">
          <table class="params fields" data-testid="dv-body-fields">
            <tbody>
              <tr v-for="f in op.bodyFields" :key="f.name">
                <td><code>{{ f.name }}</code></td>
                <td class="muted">{{ f.type }}<template v-if="f.required"> · {{ t('dv.r.required') }}</template></td>
                <td>{{ say(f.note, f.noteZh) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <pre class="code"><code>{{ body }}</code></pre>
      </template>
      <h4 class="row-h">{{ t('dv.r.example') }}
        <button type="button" class="copy" :data-testid="'dv-copy-' + id" @click="emit('copy', id, code)">{{ copied === id ? t('dv.r.copied') : t('dv.r.copy') }}</button>
      </h4>
      <pre class="code" data-testid="dv-sample"><code>{{ code }}</code></pre>
      <template v-if="op.returns.length">
        <h4>{{ t('dv.r.returns', { status: op.status }) }}</h4>
        <p class="muted">{{ t('dv.r.returns_note') }}</p>
        <div class="fields-box">
          <table class="params fields" data-testid="dv-returns">
            <tbody>
              <tr v-for="f in op.returns" :key="f.name">
                <td><code>{{ f.name }}</code></td>
                <td class="muted">{{ f.type }}</td>
                <td>{{ say(f.note, f.noteZh) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </div>
  </div>
</template>
