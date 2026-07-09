import { createHighlighter, type Highlighter, type BundledLanguage } from 'shiki'

let highlighterPromise: Promise<Highlighter> | null = null

const supportedLanguages: BundledLanguage[] = [
  'javascript',
  'typescript',
  'python',
  'go',
  'rust',
  'java',
  'c',
  'cpp',
  'csharp',
  'php',
  'ruby',
  'swift',
  'kotlin',
  'sql',
  'html',
  'css',
  'json',
  'yaml',
  'markdown',
  'bash',
  'shell',
  'docker',
  'graphql',
  'vue',
  'jsx',
  'tsx',
  'xml',
  'diff',
]

async function getHighlighter(): Promise<Highlighter> {
  if (!highlighterPromise) {
    highlighterPromise = createHighlighter({
      themes: ['github-dark', 'github-light'],
      langs: supportedLanguages,
    })
  }
  return highlighterPromise
}

export interface HighlightResult {
  html: string
  lang: string
}

export async function highlightCode(code: string, language: string): Promise<HighlightResult> {
  const highlighter = await getHighlighter()

  // Fallback to 'text' if language is not supported
  const lang = supportedLanguages.includes(language as BundledLanguage) ? language : 'text'

  const html = highlighter.codeToHtml(code, {
    lang,
    themes: {
      light: 'github-light',
      dark: 'github-dark',
    },
  })

  return { html, lang }
}

export function highlightCodeSync(code: string, language: string): HighlightResult {
  // For synchronous use, return raw code - actual highlighting should be done async
  // This is a fallback for SSR or when async is not practical
  return {
    html: `<pre class="shiki"><code>${escapeHtml(code)}</code></pre>`,
    lang: language || 'text',
  }
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#039;')
}
