<script setup lang="ts">
// One news in a list (docs/NEWS_DESIGN.md §5.2): the title (two lines at
// most), the section, the place or the source, the time, the comments and
// a small picture on the right. A link (外链) says so with an arrow and
// opens its original in a new window; a licensed copy names its source.
import { intlTag, t } from '../../i18n'
import { markSeen, newsAgo, newsPath, viewedNews, type NewsCard } from '../../news'

const props = defineProps<{ c: NewsCard; seen?: boolean; sectionless?: boolean }>()
const emit = defineEmits<{ opened: [id: number] }>()

const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (cc?: string) => { if (!cc) return ''; try { return regions?.of(cc) ?? cc } catch { return cc } }
const title = () => props.c.title + (props.c.unconfirmed ? t('nw.unconfirmed') : '')
const line = () => {
  const c = props.c
  const place = c.city || (c.scope === 'country' ? countryName(c.country) : '')
  return [props.sectionless ? '' : c.section, c.source || place, newsAgo(c.at), c.comments ? t('nw.comments_n', { n: c.comments }) : ''].filter(Boolean).join(' · ')
}
// a link leaves for its original: counted as read here, then gone
function out() {
  markSeen(props.c.id)
  void viewedNews(props.c.id).catch(() => null)
  emit('opened', props.c.id)
}
</script>

<template>
  <li :class="{ seen }" data-testid="news-item" :data-id="c.id" :data-kind="c.kind">
    <a v-if="c.kind === 'link' && c.link" :href="c.link" target="_blank" rel="noopener nofollow" data-testid="news-link" @click="out">
      <span class="tx">
        <b><i class="ln">{{ t('nw.link') }}</i>{{ title() }}</b>
        <small v-if="c.dek" class="dek">{{ c.dek }}</small>
        <small>{{ line() }}</small>
      </span>
      <svg class="arrow" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 5h5v5M19 5l-8 8M10 6H5v13h13v-5" /></svg>
    </a>
    <router-link v-else :to="newsPath(c.id)">
      <span class="tx">
        <b><i v-if="c.pinned" class="pin">{{ t('nw.pinned') }}</i><i v-if="c.alert" class="al">{{ t('nw.alert') }}</i>{{ title() }}</b>
        <small>{{ line() }}</small>
      </span>
      <img v-small="112" v-if="c.pic" :src="c.pic" alt="" loading="lazy" width="112" height="63" />
    </router-link>
  </li>
</template>

<style scoped>
a { display: flex; gap: 12px; align-items: center; padding: 12px 0; color: var(--ink); text-decoration: none; }
.tx { flex: 1; display: grid; gap: 6px; min-width: 0; }
b { font-size: 16px; font-weight: 600; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
small { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
small.dek { color: #6f5a4b; font-size: 13px; white-space: normal; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
img { flex: none; width: 112px; height: 63px; object-fit: cover; border-radius: 6px; background: #efe3d0; }
.arrow { flex: none; color: var(--muted); }
.seen b { color: #9b8b7d; }
.al, .pin, .ln { font-style: normal; font-size: 11px; font-weight: 700; border-radius: 4px; padding: 0 5px; margin-inline-end: 5px; vertical-align: 2px; }
.al { background: #fbe7a6; color: #7a5200; }
.pin { background: var(--gold-soft, #fbe7b3); color: var(--red-deep, #7d1d14); }
.ln { background: #efe6da; color: #6f5a4b; }
@media (min-width: 768px) {
  b { font-size: 17px; }
  img { width: 160px; height: 90px; }
}
</style>
