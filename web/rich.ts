import TurndownService from 'turndown'
import { tables, strikethrough } from 'turndown-plugin-gfm'
import DOMPurify from 'dompurify'

const tags =
  'p div br strong b em i s del strike blockquote pre code hr ul ol li h1 h2 h3 h4 h5 h6 table thead tbody tfoot tr th td a'.split(
    ' ',
  )
const converter = new TurndownService({
  headingStyle: 'atx',
  bulletListMarker: '-',
  codeBlockStyle: 'fenced',
})
converter.use([tables, strikethrough])

export function fromClipboard(html: string) {
  if (!html || html.length > 2_000_000) return ''
  // Parse into an inert fragment. Never attach clipboard HTML to the page.
  const root = DOMPurify.sanitize(html, {
    RETURN_DOM_FRAGMENT: true,
    ALLOWED_TAGS: [...tags, 'span'],
    ALLOWED_ATTR: ['href', 'style'],
    ALLOW_DATA_ATTR: false,
  })
  for (const node of root.querySelectorAll<HTMLElement>('[style]')) {
    const bold = /^(bold|[6-9]00)$/.test(node.style.fontWeight)
    const italic = node.style.fontStyle === 'italic'
    node.removeAttribute('style')
    if (node.tagName !== 'SPAN') continue
    for (const tag of [
      ...(bold ? ['strong'] : []),
      ...(italic ? ['em'] : []),
    ]) {
      const wrapped = document.createElement(tag)
      wrapped.append(...node.childNodes)
      node.append(wrapped)
    }
  }
  if (
    !root.querySelector(
      'h1,h2,h3,h4,h5,h6,strong,b,em,i,li,table,blockquote,pre,code,del,s',
    )
  )
    return ''
  for (const table of root.querySelectorAll('table')) {
    if (!table.rows.length) {
      table.remove()
      continue
    }
    // Spreadsheet copies often use td for every row. GFM requires a header.
    for (const cell of Array.from(table.rows[0].cells)) {
      const th = document.createElement('th')
      th.append(...cell.childNodes)
      cell.replaceWith(th)
    }
    for (const part of table.querySelectorAll('thead,tbody,tr')) {
      for (const n of Array.from(part.childNodes))
        if (n.nodeType === 3 && !n.textContent?.trim()) n.remove()
    }
  }
  return converter.turndown(root)
}

export async function markdownHTML(source: string) {
  const { marked } = await import('marked')
  return DOMPurify.sanitize(marked.parse(source, { async: false }) as string, {
    ALLOWED_TAGS: tags,
    ALLOWED_ATTR: [],
    ALLOW_DATA_ATTR: false,
    ALLOW_ARIA_ATTR: false,
  })
}
