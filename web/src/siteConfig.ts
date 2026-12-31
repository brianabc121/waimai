// What the site tells every page (the map's key, the feature helper, the
// sandbox), asked once a visit however many parts of the page want it.
import { get } from './api'

export interface SiteConfig { maps_key?: string; push_key?: string; sandbox?: boolean; helper?: Record<string, boolean>; helper_look?: string }
let asked: Promise<SiteConfig> | null = null
export function siteConfig(): Promise<SiteConfig> {
  // one that failed is asked again by the next
  return asked ??= get<SiteConfig>('/config').catch(e => { asked = null; throw e })
}
