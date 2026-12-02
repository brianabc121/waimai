// The AI assistants a visit or an order came from, by the names the server
// keeps (internal/app/aisearch.go AISources), and the crawlers that read
// pages for someone asking them (docs/GEO_DESIGN.md §5). Product names are
// the same in every language; only these three are translated.
import { extend, t } from './i18n'

extend({
  'ai.n.doubao': ['豆包', 'Doubao'],
  'ai.n.yuanbao': ['元宝', 'Yuanbao'],
  'ai.n.other_ai': ['其他 AI', 'Other AI'],
})

export const AI_SOURCES = ['chatgpt', 'perplexity', 'gemini', 'copilot', 'claude', 'deepseek', 'doubao', 'yuanbao', 'kimi', 'other_ai'] as const

const NAMES: Record<string, string> = { chatgpt: 'ChatGPT', perplexity: 'Perplexity', gemini: 'Gemini', copilot: 'Copilot', claude: 'Claude',
  deepseek: 'DeepSeek', kimi: 'Kimi' }

export function aiName(ai: string): string {
  return NAMES[ai] ?? (ai === 'doubao' || ai === 'yuanbao' || ai === 'other_ai' ? t('ai.n.' + ai) : ai)
}

// the AI behind a crawler reading for someone
const READERS: Record<string, string> = { 'ChatGPT-User': 'ChatGPT', 'Claude-User': 'Claude', 'Perplexity-User': 'Perplexity',
  DuckAssistBot: 'DuckDuckGo', 'MistralAI-User': 'Mistral' }

export const readerName = (bot: string) => READERS[bot] ?? bot
