import type { APIRoute } from 'astro'
import { standIn } from '../siteAddress'
// Built without the website's own address (SITE_URL) every page says noindex,
// which a search engine kept out would never read (siteAddress.ts): it is let
// in all the same, and only told of no sitemap.
export const GET: APIRoute = ({ site }) => new Response('User-agent: *\nAllow: /\nDisallow: /api/\n'
  + (standIn(site) ? '' : `\nSitemap: ${new URL('/sitemap.xml', site).href}\n`))
