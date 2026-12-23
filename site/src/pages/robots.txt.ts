import type { APIRoute } from 'astro'
import { standIn } from '../siteAddress'
// built without the website's own address (SITE_URL): nothing is let in
export const GET: APIRoute = ({ site }) => new Response(standIn(site) ? 'User-agent: *\nDisallow: /\n'
  : `User-agent: *\nAllow: /\nDisallow: /api/\n\nSitemap: ${new URL('/sitemap.xml', site).href}\n`)
