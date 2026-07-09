export interface SkillToken {
  name: string
  token: string
  start: number
  end: number
}

export interface ActiveSkillToken extends SkillToken {
  partial: string
}

function isSkillNameChar(ch: string) {
  return /^[a-zA-Z0-9_:-]$/.test(ch)
}

function hasValidPrefix(content: string, slashIndex: number) {
  return slashIndex === 0 || /\s/.test(content[slashIndex - 1] ?? '')
}

export function parseSkillTokens(content: string): SkillToken[] {
  const tokens: SkillToken[] = []
  for (let i = 0; i < content.length; i += 1) {
    if (content[i] !== '/') continue
    if (!hasValidPrefix(content, i)) continue

    let end = i + 1
    while (end < content.length && isSkillNameChar(content[end])) {
      end += 1
    }
    if (end === i + 1) continue
    if (content[end] === '/') continue

    const name = content.slice(i + 1, end)
    tokens.push({
      name,
      token: content.slice(i, end),
      start: i,
      end,
    })
  }
  return tokens
}

export function findActiveSkillToken(content: string, cursorOffset: number): ActiveSkillToken | null {
  const beforeCursor = content.slice(0, cursorOffset)
  const match = beforeCursor.match(/(^|\s)\/([a-zA-Z0-9_:-]*)$/)
  if (!match || match.index === undefined) return null

  const slashIndex = match.index + match[1].length
  let end = slashIndex + 1
  while (end < content.length && isSkillNameChar(content[end])) {
    end += 1
  }
  if (content[end] === '/') return null
  if (cursorOffset > end) return null

  const name = content.slice(slashIndex + 1, end)
  return {
    name,
    partial: content.slice(slashIndex + 1, cursorOffset),
    token: content.slice(slashIndex, end),
    start: slashIndex,
    end,
  }
}

export function replaceSkillToken(content: string, token: SkillToken, skillName: string) {
  const hasFollowingWhitespace = /\s/.test(content[token.end] ?? '')
  const replacement = `/${skillName}${hasFollowingWhitespace ? '' : ' '}`
  return {
    value: `${content.slice(0, token.start)}${replacement}${content.slice(token.end)}`,
    cursorOffset: token.start + replacement.length,
  }
}

export function formatSkillDisplayName(name: string) {
  if (/\s/.test(name)) return name
  const acronyms: Record<string, string> = {
    ai: 'AI',
    api: 'API',
    cli: 'CLI',
    docs: 'Docs',
    mcp: 'MCP',
    pdf: 'PDF',
    qa: 'QA',
    ui: 'UI',
  }
  return name
    .split(/[-_:]+/)
    .filter(Boolean)
    .map((part) => acronyms[part.toLowerCase()] || `${part.charAt(0).toUpperCase()}${part.slice(1)}`)
    .join(' ')
}
