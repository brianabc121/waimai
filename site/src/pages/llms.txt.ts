// llms.txt (docs/GEO_DESIGN.md Q11): a short list of the pages that say what
// the platform is, for the tools that read one. Google says it neither helps
// nor hurts, so it stays this small: Simplified Chinese first, then English,
// built from the same copy as the pages.
import type { APIRoute } from 'astro'
import { BRAND } from '../brand'
import { copy, fill, href, orderAway, orderHref, type Lang } from '../i18n'
import { standIn } from '../siteAddress'

export const GET: APIRoute = ({ site }) => {
  const u = (l: Lang, p = '') => standIn(site) ? href(l, p) : new URL(href(l, p), site).href
  const part = (l: Lang) => {
    const c = copy(l), t = c.llms, f = (s: string) => fill(l, s)
    return [
      `## ${t.about}`,
      `- [${c.nav.facts}](${u(l, 'facts')}): ${f(c.facts.definition)}`,
      `- [${c.nav.pricing}](${u(l, 'pricing')}): ${f(c.pricing.description)}`,
      `- [${c.nav.allFeatures}](${u(l, 'features')}): ${f(c.features.description)}`,
      '',
      `## ${t.guides}`,
      ...c.guides.items.map(x => `- [${f(x.title)}](${u(l, 'guides/' + x.slug)}): ${f(x.description)}`),
      '',
      `## ${t.more}`,
      `- [${c.nav.changelog}](${u(l, 'changelog')}): ${f(c.changelog.description)}`,
      ...(orderAway ? [] : [`- [${t.mall}](${orderHref(l)})`]),
    ].join('\n')
  }
  const body = `# ${BRAND.zh} (${BRAND.en})

> ${fill('zh', copy('zh').llms.summary)}

${part('zh')}

# ${BRAND.en}

> ${fill('en', copy('en').llms.summary)}

${part('en')}
`
  return new Response(body, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } })
}
