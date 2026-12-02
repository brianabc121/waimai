// The city pages (docs/SEO_DESIGN.md §8): a country's cities, a city's
// stores and its stores of one kind, a city's jobs and its jobs of one kind,
// a city's second-hand things and those of one kind.
// The server names everything in the page's language, the words included,
// as it does for the first screen search engines read.
import { get } from './api'
import { locale } from './i18n'
import type { JobCard } from './jobs'
import type { MallStore } from './mall'
import type { ListingCard } from './market'

export interface CityLink { slug: string; name: string; stores: number; jobs: number; market: number; path: string; listed: boolean }
export interface CityCat { code: string; name: string; icon?: string; n: number; listed: boolean; path: string }
// A city page's lists (docs/GEO_DESIGN.md §6.7): worked out each night, in the page's language.
export interface CityRankItem { slug: string; name: string; logo?: string; place: string; metric: string; rating: number | null }
export interface CityRank { key: 'top' | 'rated' | 'new' | 'late' | 'pickup'; title: string; note: string; items: CityRankItem[] }
// The city's monthly data the news published (§7).
export interface CityReport { id: number; title: string; dek: string; path: string }
export interface CityPage {
  kind: 'mall' | 'jobs' | 'market'
  country: string
  country_name: string
  city: CityLink | null
  cat: CityCat | null
  listed: boolean
  moved?: string
  path: string
  h1: string
  intro: string
  cities: CityLink[]
  cats: CityCat[]
  stores: MallStore[]
  jobs: JobCard[]
  listings: ListingCard[]
  lists?: CityRank[]
  report?: CityReport | null
  total: number
  page: number
  pages: number
  texts: Record<string, string>
}
export interface CityCountry { code: string; name: string; cities: CityLink[] }

const q = (a: Record<string, string | number | undefined>) => {
  const all: Record<string, string | number | undefined> = { ...a, lang: locale.value }
  return '?' + Object.entries(all).filter(([, v]) => v !== undefined && v !== '').map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`).join('&')
}

export const cityPage = (kind: 'mall' | 'jobs' | 'market', country: string, city = '', cat = '', page = 1) =>
  get<CityPage>(`/${kind}/city` + q({ country, city, cat, page: page > 1 ? page : undefined }))

export const listedCities = (kind: 'mall' | 'jobs' | 'market' | 'plaza') =>
  get<{ label: string; countries: CityCountry[] }>('/mall/cities' + q({ kind }))
