import * as Y from 'yjs'
import { api, link, slugFromURL } from './io'
import { modes, detect, prettyJSON } from './formats'
import { fromClipboard, markdownHTML } from './rich'
import './pad.css'

const text = document.querySelector('textarea')!
const status = document.querySelector('output')!
const path = document.querySelector<HTMLButtonElement>('#path')!
const target = document.querySelector<HTMLInputElement>('#target')!
const share = document.querySelector<HTMLButtonElement>('#copy')!
const expiry = document.querySelector('#expiry')!
const format = document.querySelector<HTMLSelectElement>('#format')!
const label = document.querySelector('#language')!
const action = document.querySelector<HTMLButtonElement>('#action')!
const host = document.querySelector<HTMLElement>('#code')!
const preview = document.querySelector<HTMLElement>('#preview')!
const dark = matchMedia('(prefers-color-scheme: dark)')
format.add(new Option('自动识别', 'auto'))
for (const [key, title] of Object.entries(modes))
  format.add(new Option(title, key))
const slug = slugFromURL()
const doc = new Y.Doc()
const body = doc.getText('body')
let permissionVersion = 0,
  currentUser = ''
let id = '',
  rev = 0,
  dirty = false,
  loading = true,
  busy = false,
  pending = false
let composing = false,
  stopped = false,
  version = 0,
  timer = 0
let code: ReturnType<typeof import('./editor').editor> | undefined
let lang = 'text',
  langDirty = false,
  viewVersion = 0,
  previewVersion = 0
let choice = 'auto',
  detectTimer = 0
function identify(delay = 0) {
  clearTimeout(detectTimer)
  detectTimer = window.setTimeout(() => {
    if (stopped || composing) return
    const next = choice === 'auto' ? detect(body.toString()) : choice
    if (next !== lang) void setFormat(next)
  }, delay)
}
function showChoice() {
  format.value = choice
  format.dataset.language = lang
  label.textContent =
    choice === 'auto'
      ? lang === 'text'
        ? '自动识别'
        : '自动 · ' + modes[lang]
      : modes[lang]
  format.title =
    choice === 'auto' ? '自动识别 · ' + modes[lang] : '已指定 ' + modes[lang]
}
dark.onchange = () => code?.setDark(dark.matches)

function changed() {
  dirty = true
  if (choice === 'auto') identify(450)
  version++
  message('待保存')
  clearTimeout(timer)
  timer = window.setTimeout(() => sync(), 350)
}
async function render() {
  const key = ++previewVersion
  const html = await markdownHTML(body.toString())
  if (key === previewVersion && !preview.hidden) preview.innerHTML = html
}
async function setFormat(next: string, local = false) {
  if (!Object.hasOwn(modes, next) || stopped) return
  const hadFocus =
    host.contains(document.activeElement) || document.activeElement === text
  const key = ++viewVersion
  lang = next
  showChoice()
  action.hidden = next !== 'markdown' && next !== 'json'
  action.textContent = next === 'markdown' ? '预览' : '格式化'
  action.disabled = true
  preview.hidden = true
  if (next === 'text') {
    const selection = code?.selection()
    code?.destroy()
    code = undefined
    host.hidden = true
    text.hidden = false
    text.value = body.toString()
    if (selection) text.setSelectionRange(selection.from, selection.to)
    if (local || hadFocus) text.focus()
    return
  }
  try {
    const { editor } = await import('./editor')
    if (key !== viewVersion || stopped) return
    if (composing) {
      lang = code ? host.dataset.mode || 'text' : 'text'
      identify(400)
      return
    }
    host.dataset.mode = next
    const focus = local || document.activeElement === text
    host.hidden = false
    if (code) code.setMode(next)
    else {
      code = editor(
        host,
        { lang: next, writable: true },
        dark.matches,
        changed,
        schedule,
        doc,
      )
      code.select(text.selectionStart, text.selectionEnd)
      text.hidden = true
    }
    action.disabled = false
    if (focus) code.focus()
  } catch {
    message('编辑器加载失败，请刷新重试', true)
  }
}
format.onchange = () => {
  clearTimeout(detectTimer)
  choice = format.value
  langDirty = true
  changed()
  void setFormat(choice === 'auto' ? detect(body.toString()) : choice, true)
}
action.onclick = async () => {
  if (!code) return
  if (lang === 'json') {
    try {
      const value = prettyJSON(body.toString())
      if (value !== body.toString()) code.replace(value)
      code.focus()
    } catch {
      message('请检查 JSON 语法和嵌套层数', true)
    }
  } else if (lang === 'markdown') {
    preview.hidden = !preview.hidden
    host.hidden = !preview.hidden
    action.textContent = preview.hidden ? '预览' : '编辑'
    if (preview.hidden) code.focus()
    else await render()
  }
}
function clipboard(e: ClipboardEvent) {
  if (!e.clipboardData) return ''
  try {
    return fromClipboard(e.clipboardData.getData('text/html'))
  } catch {
    return ''
  }
}
text.addEventListener('paste', (e) => {
  if (choice !== 'auto' || text.readOnly || !e.clipboardData) return
  const whole =
    text.selectionStart === 0 && text.selectionEnd === text.value.length
  let value = e.clipboardData.getData('text/plain')
  let mode = whole ? detect(value) : 'text'
  if (mode === 'text') {
    const markdown = clipboard(e)
    if (!markdown) return
    mode = 'markdown'
    value = markdown
  }
  e.preventDefault()
  text.setRangeText(value, text.selectionStart, text.selectionEnd, 'end')
  edited()
  void setFormat(mode, true)
})
host.addEventListener(
  'paste',
  (e) => {
    if (lang !== 'markdown' || !code || stopped) return
    const value = clipboard(e)
    if (!value) return
    e.preventDefault()
    e.stopPropagation()
    code.insert(value)
  },
  true,
)
function receive(data: any) {
  apply(data)
  if (!langDirty && data.lang) choice = data.lang
  showChoice()
  identify()
  if (!preview.hidden) void render()
}

path.textContent = '/' + slug
document.title = slug + ' · 墨签'

function message(s: string, error = false) {
  status.textContent = s
  status.classList.toggle('error', error)
}
function encode() {
  const v = Y.encodeStateAsUpdate(doc)
  let s = ''
  for (let i = 0; i < v.length; i += 8192)
    s += String.fromCharCode(...v.subarray(i, i + 8192))
  return btoa(s)
}
function apply(data: any) {
  if (!data.state) return
  const update = Uint8Array.from(atob(data.state), (c) => c.charCodeAt(0))
  const test = new Y.Doc()
  try {
    Y.applyUpdate(test, update)
    const remote = test.getText('body')
    if (
      remote.toString() !== data.text ||
      !remote.toDelta().every((x: any) => typeof x.insert === 'string')
    )
      throw Error('同步数据异常')
  } finally {
    test.destroy()
  }
  const at = (i: number) =>
    Y.createRelativePositionFromTypeIndex(body, Math.min(i, body.length))
  const pos = (p: Y.RelativePosition) =>
    Y.createAbsolutePositionFromRelativePosition(p, doc)?.index || 0
  const start = at(text.selectionStart),
    end = at(text.selectionEnd)
  Y.applyUpdate(doc, update, 'remote')
  if (code) return
  if (text.value !== body.toString()) {
    const scroll = text.scrollTop
    text.value = body.toString()
    text.setSelectionRange(pos(start), pos(end))
    text.scrollTop = scroll
  }
}
function edited() {
  if (composing || text.readOnly) return
  const prev = body.toString(),
    next = text.value
  if (prev === next) return
  let i = 0,
    j = 0
  while (i < prev.length && prev[i] === next[i]) i++
  if (i && /[\uD800-\uDBFF]/.test(prev[i - 1])) i--
  while (
    j < Math.min(prev.length, next.length) - i &&
    prev[prev.length - 1 - j] === next[next.length - 1 - j]
  )
    j++
  if (j && /[\uDC00-\uDFFF]/.test(prev[prev.length - j])) j--
  doc.transact(() => {
    if (prev.length - i - j) body.delete(i, prev.length - i - j)
    if (next.length - i - j) body.insert(i, next.slice(i, next.length - j))
  })
  changed()
}
function schedule() {
  if (!stopped) void sync()
}
async function sync() {
  if (stopped) return
  if (busy || composing) {
    pending = true
    return
  }
  pending = false
  busy = true
  try {
    const seq = version,
      save = dirty
    const data = await api(save ? 'save' : 'get', {
      slug,
      id,
      rev,
      version: permissionVersion,
      ...(save
        ? {
            text: body.toString(),
            state: encode(),
            lang: langDirty ? choice : undefined,
          }
        : {}),
    })
    if (!save) {
      if (!data.writable || (currentUser && currentUser !== data.user)) {
        location.reload()
        return
      }
      currentUser = data.user
      permissionVersion = data.version
      share.hidden = !data.owner
      expiry.textContent =
        (data.owner
          ? {
              private: '仅自己',
              selected: '指定用户',
              users: '登录用户',
              public: '公开只读',
            }[data.scope]
          : '协作编辑') +
        (data.expires
          ? ' · ' + new Date(data.expires * 1000).toLocaleDateString() + ' 到期'
          : ' · 永久保存')
    }
    if (!data.unchanged) {
      if (!save) {
        if (composing) {
          pending = true
          return
        }
        receive(data)
      } else if (seq === version) {
        dirty = false
        langDirty = false
      }
      id = data.id
      rev = data.rev
      if (data.expires)
        expiry.setAttribute(
          'title',
          '过期时间 ' + new Date(data.expires * 1000).toLocaleString(),
        )
    }
    if (loading) {
      loading = false
      text.readOnly = false
      format.disabled = false
      if (matchMedia('(pointer:fine)').matches) text.focus()
    }
    message(dirty ? '待保存' : rev > 1 ? '已同步' : '自动保存')
  } catch (e: any) {
    if (e.status === 409) {
      // Reload and merge before retrying the exact revision, including two first writers.
      try {
        const data = await api('get', { slug, id })
        {
          if (!data.writable || currentUser !== data.user) {
            stopped = true
            host.inert = true
            text.readOnly = true
            format.disabled = true
            action.disabled = true
            message('编辑权限已变更，未保存的草稿暂留本页', true)
            return
          }
          permissionVersion = data.version
        }
        if (!composing) {
          receive(data)
          id = data.id
          rev = data.rev
        }
        pending = true
      } catch {
        message('同步中断，草稿暂留本页', true)
      }
    } else if ([400, 401, 403, 404, 410, 423].includes(e.status)) {
      stopped = true
      if (!dirty) {
        location.reload()
        return
      }
      text.readOnly = true
      format.disabled = true
      action.disabled = true
      host.inert = true
      message(e.message, true)
    } else message(e.status === 413 ? e.message : '连接中断，正在重试', true)
  } finally {
    busy = false
    if (pending && !composing && !stopped) setTimeout(schedule, 80)
  }
}
text.addEventListener('input', edited)
host.addEventListener('compositionstart', () => {
  composing = true
})
host.addEventListener('compositionend', () => {
  composing = false
  identify(450)
  if (pending) schedule()
})
text.addEventListener('compositionstart', () => (composing = true))
text.addEventListener('compositionend', () => {
  composing = false
  edited()
  if (pending) schedule()
})
window.addEventListener('beforeunload', (e) => {
  if (dirty || composing) {
    e.preventDefault()
    e.returnValue = ''
  }
})
document.addEventListener('visibilitychange', () => {
  if (!document.hidden || dirty) schedule()
})
window.addEventListener('online', schedule)
window.addEventListener('keydown', (e) => {
  if ((e.metaKey || e.ctrlKey) && e.key === 's') {
    e.preventDefault()
    schedule()
  }
})
share.onclick = () => window.dispatchEvent(new Event('inknote-share'))
window.addEventListener('inknote-policy', schedule)
path.onclick = () => {
  target.value = slug
  path.hidden = true
  target.hidden = false
  target.focus()
  target.select()
}
target.onblur = () => {
  target.hidden = true
  path.hidden = false
}
target.onkeydown = (e) => {
  if (e.key === 'Escape') target.blur()
  if (e.key === 'Enter') {
    const next = target.value.trim()
    location.assign(/^[a-z]{4,5}$/.test(next) ? link(next) : '/')
  }
}
setInterval(() => {
  if (!document.hidden) schedule()
}, 2000)
schedule()
