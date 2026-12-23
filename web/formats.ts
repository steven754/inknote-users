export const modes = {
  text: '纯文本',
  markdown: 'Markdown',
  json: 'JSON',
  yaml: 'YAML',
  javascript: 'JavaScript',
  typescript: 'TypeScript',
  python: 'Python',
  sql: 'SQL',
  html: 'HTML',
  css: 'CSS',
}

// Use strong signals first. Never reformat the contents during detection.
export function detect(source: string) {
  const s = source.trim()
  if (/^[\[{]/.test(s)) {
    try {
      JSON.parse(s)
      return 'json'
    } catch {
      if (/^\{\s*"[^"]+"\s*:|^\[\s*\{\s*"/.test(s)) return 'json'
    }
  }
  if (
    /^(?:<!doctype html|<(?:html|body|div|section|article|head|p|main|style|script|span|table|form|ul|header)\b)/i.test(
      s,
    )
  )
    return 'html'
  if (/^(?:~~~|\x60\x60\x60)/m.test(s)) return 'markdown'
  if (
    /^---[ \t]*\n/.test(s) ||
    (s.match(/^[ \t]*(?:- )?[\w.-]+:(?:[ \t]|$)/gm) || []).length >= 2 ||
    /^[\w.-]+:[ \t]*\n[ \t]+(?:- |\w+[:])/.test(s)
  )
    return 'yaml'
  if (
    /^(?:select\s+(?:[0-9*]|[\s\S]*?\bfrom\b)|insert\s+into\b|update\s+\S+\s+set\b|delete\s+from\b|create\s+(?:table|index|view)\b|alter\s+table\b|with\s+\w+\s+as\s*\()/i.test(
      s,
    )
  )
    return 'sql'
  if (
    /^(?:export\s+)?(?:interface\s+\w+|type\s+\w+\s*=|(?:const|let|var)\s+\w+\s*:)/m.test(
      s,
    )
  )
    return 'typescript'
  if (
    /^(?:import\s+.+\s+from\s+['"]|(?:export\s+)?(?:async\s+)?(?:const|let|var|function)\s+\w+|console\.\w+\()/m.test(
      s,
    )
  )
    return 'javascript'
  if (
    /^(?:(?:async\s+)?def\s+\w+\(|from [\w.]+ import |import [\w.]+$|class \w+.*:\s*$|print\()/m.test(
      s,
    )
  )
    return 'python'
  if (/^[.#\w:\-][^{}\n]*\{\s*[\w-]+\s*:/m.test(s)) return 'css'
  if (
    /^(?:#{1,6} |\|.*\|[ \t]*\n[ \t]*\|?[ \t]*:?-{3}|> |[-*+] .+\n[-*+] |\d+\. .+\n\d+\. )/m.test(
      s,
    ) ||
    /\*\*[^*\n]+\*\*|\[[^\]\n]+\]\(https?:\/\//.test(s)
  )
    return 'markdown'
  return 'text'
}

// Insert whitespace around JSON tokens without rewriting numbers, string escapes,
// duplicate keys or property order through a parse/stringify round trip.
export function prettyJSON(source: string) {
  JSON.parse(source)
  const tokens = source.match(/"(?:\\.|[^"\\])*"|[^\s{}\[\],:"]+|[{}\[\],:]/g)!
  let indent = 0
  const line = () => '\n' + '  '.repeat(indent)
  return tokens
    .map((t, i) => {
      if (t === '{' || t === '[') {
        if (tokens[i + 1] === (t === '{' ? '}' : ']')) return t
        if (++indent > 128) throw Error()
        return t + line()
      }
      if (t === '}' || t === ']') {
        if (tokens[i - 1] === (t === '}' ? '{' : '[')) return t
        indent--
        return line() + t
      }
      return t === ',' ? ',' + line() : t === ':' ? ': ' : t
    })
    .join('')
}
