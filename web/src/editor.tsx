import { basicSetup } from 'codemirror'
import { yaml } from '@codemirror/lang-yaml'
import { HighlightStyle, StreamLanguage, syntaxHighlighting } from '@codemirror/language'
import { properties } from '@codemirror/legacy-modes/mode/properties'
import { EditorState } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { indentWithTab } from '@codemirror/commands'
import { tags as t } from '@lezer/highlight'
import { useEffect, useRef } from 'preact/hooks'

const colors = syntaxHighlighting(HighlightStyle.define([
  { tag: [t.propertyName, t.definition(t.propertyName), t.definition(t.variableName)], color: 'var(--code-key)' },
  { tag: [t.string, t.special(t.string), t.quote], color: 'var(--code-string)' },
  { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--code-number)' },
  { tag: [t.comment, t.lineComment], color: 'var(--muted)', fontStyle: 'italic' },
  { tag: [t.labelName, t.typeName, t.meta], color: 'var(--accent-text)' },
]))

/** `getText` must return the newest text; `text` only signals that it changed. */
interface Props { file: string; text: string; getText: () => string; onChange: (text: string) => void; onSave: () => void }

export function Editor({ file, text, getText, onChange, onSave }: Props) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const live = useRef({ onChange, onSave })
  live.current = { onChange, onSave }

  useEffect(() => {
    const v = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: getText(),
        extensions: [
          keymap.of([{ key: 'Mod-s', preventDefault: true, run: () => { live.current.onSave(); return true } }, indentWithTab]),
          basicSetup,
          colors,
          file === '.env' ? StreamLanguage.define(properties) : yaml(),
          EditorView.contentAttributes.of({ 'aria-label': `Contents of ${file}` }),
          EditorView.updateListener.of(u => {
            if (u.docChanged && !u.transactions.some(tr => tr.isUserEvent('sync'))) live.current.onChange(u.state.doc.toString())
          }),
        ],
      }),
    })
    view.current = v
    return () => v.destroy()
  }, [file])

  // Form edits arrive as new text. Only the changed part is replaced, so the
  // cursor stays put and undo covers form edits as well.
  useEffect(() => {
    const v = view.current!
    // A render can lag behind fast typing. Going by its text would undo keystrokes.
    const text = getText()
    const old = v.state.doc.toString()
    if (old === text) return
    let from = 0
    while (from < old.length && from < text.length && old[from] === text[from]) from++
    let tail = 0
    while (tail < old.length - from && tail < text.length - from && old[old.length - 1 - tail] === text[text.length - 1 - tail]) tail++
    v.dispatch({
      changes: { from, to: old.length - tail, insert: text.slice(from, text.length - tail) },
      effects: EditorView.scrollIntoView(from, { y: 'nearest', yMargin: 60 }),
      userEvent: 'sync',
    })
  }, [text])

  return <div class="editor" ref={host} />
}
