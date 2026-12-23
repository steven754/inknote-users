import {
  EditorView,
  placeholder,
  keymap,
  drawSelection,
  lineNumbers,
  highlightActiveLineGutter,
} from '@codemirror/view'
import { EditorState, Compartment } from '@codemirror/state'
import { defaultKeymap, indentWithTab } from '@codemirror/commands'
import {
  bracketMatching,
  syntaxHighlighting,
  defaultHighlightStyle,
} from '@codemirror/language'
import { search, searchKeymap, openSearchPanel } from '@codemirror/search'
import { markdown } from '@codemirror/lang-markdown'
import { json } from '@codemirror/lang-json'
import { yaml } from '@codemirror/lang-yaml'
import { javascript } from '@codemirror/lang-javascript'
import { sql } from '@codemirror/lang-sql'
import { python } from '@codemirror/lang-python'
import { oneDark } from '@codemirror/theme-one-dark'
import * as Y from 'yjs'
import { yCollab, yUndoManagerKeymap } from 'y-codemirror.next'

import { html } from '@codemirror/lang-html'
import { css } from '@codemirror/lang-css'
export { modes } from './formats'
const langs = {
  markdown,
  json,
  yaml,
  javascript,
  python,
  sql,
  html,
  css,
  typescript: () => javascript({ typescript: true }),
}
const decode = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
function encode(data: Uint8Array) {
  let s = ''
  for (let i = 0; i < data.length; i += 8192)
    s += String.fromCharCode(...data.subarray(i, i + 8192))
  return btoa(s)
}
export function editor(
  host: HTMLElement,
  n: any,
  dark: boolean,
  onChange: (s: string) => void,
  onSave: () => void,
  shared?: Y.Doc,
) {
  const doc = shared ?? new Y.Doc(),
    y = doc.getText('body'),
    mode = new Compartment(),
    theme = new Compartment()
  if (n.state) {
    // Check the shared snapshot against its plain-text fallback before binding it.
    // A corrupt snapshot must not prevent the operator from retrieving the text.
    const probe = new Y.Doc()
    let valid = false
    try {
      Y.applyUpdate(probe, decode(n.state))
      const body = probe.getText('body')
      valid =
        body.toString() === n.text &&
        body.toDelta().every((part: any) => typeof part.insert === 'string')
    } catch {
    } finally {
      probe.destroy()
    }
    if (valid) Y.applyUpdate(doc, decode(n.state))
    else if (n.text) y.insert(0, n.text)
  } else if (n.text) y.insert(0, n.text)
  const writable = n.owner || n.writable
  const undo = new Y.UndoManager(y)
  const language = (m: string) =>
    m === 'text'
      ? []
      : [
          m === 'markdown' ? [] : [lineNumbers(), highlightActiveLineGutter()],
          langs[m](),
        ]
  const view = new EditorView({
    parent: host,
    doc: y.toString(),
    extensions: [
      EditorView.lineWrapping,
      drawSelection(),
      syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
      EditorView.contentAttributes.of({
        'aria-label': '便签正文',
        spellcheck: 'false',
      }),
      placeholder(writable ? '从这里开始写…' : '这张便签是空的'),
      mode.of(language(n.lang)),
      theme.of(dark ? oneDark : []),
      bracketMatching(),
      search({ top: true }),
      keymap.of([
        {
          key: 'Mod-s',
          run() {
            onSave()
            return true
          },
        },
        ...(writable ? [...yUndoManagerKeymap, indentWithTab] : []),
        ...searchKeymap,
        ...defaultKeymap,
      ]),
      EditorState.readOnly.of(!writable),
      EditorView.editable.of(!!writable),
      yCollab(y, null, { undoManager: undo }),
    ],
  })
  const changed = (_: Uint8Array, origin: unknown) => {
    if (origin !== 'remote' && writable) onChange(y.toString())
  }
  doc.on('update', changed)
  return {
    insert(value: string) {
      view.dispatch(view.state.replaceSelection(value))
    },
    selection: () => view.state.selection.main,
    select(from: number, to: number) {
      view.dispatch({
        selection: { anchor: from, head: to },
        scrollIntoView: true,
      })
    },
    state: () => encode(Y.encodeStateAsUpdate(doc)),
    merge(state: string) {
      Y.applyUpdate(doc, decode(state), 'remote')
      return y.toString()
    },
    setMode(m: string) {
      view.dispatch({ effects: mode.reconfigure(language(m)) })
    },
    setDark(d: boolean) {
      view.dispatch({ effects: theme.reconfigure(d ? oneDark : []) })
    },
    replace(s: string) {
      if (writable) {
        undo.stopCapturing()
        view.dispatch({
          changes: { from: 0, to: view.state.doc.length, insert: s },
        })
        undo.stopCapturing()
      }
    },
    find: () => openSearchPanel(view),
    undo: () => undo.undo(),
    redo: () => undo.redo(),
    focus: () => view.focus(),
    destroy() {
      view.destroy()
      undo.destroy()
      doc.off('update', changed)
      if (!shared) doc.destroy()
    },
  }
}
