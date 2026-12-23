import { useEffect, useRef, useState } from 'preact/hooks'
import { addRow, EditError, removeRow, setRow, setScalar, type ListField, type Row, type ScalarField, type ServiceForm } from './yamledit.ts'

type Apply = (edit: (text: string) => string) => string

/** A text box that keeps what is being typed until it can be applied. */
function Field({ value, label, onValue, allowEmpty, placeholder, clearOnBlur }: {
  value: string; label: string; onValue: (v: string) => string; allowEmpty?: boolean; placeholder?: string; clearOnBlur?: boolean
}) {
  const [text, setText] = useState(value)
  const [error, setError] = useState('')
  const focused = useRef(false)
  const before = useRef(value) // while deleting, half-deleted text has already been applied
  useEffect(() => { if (!focused.current) { setText(value); setError('') } }, [value])
  return (
    <span class="field">
      <input
        value={text} aria-label={label} placeholder={placeholder} aria-invalid={!!error} spellcheck={false} autocapitalize="off" autocomplete="off"
        onFocus={() => { focused.current = true; before.current = value }}
        onInput={e => {
          const next = e.currentTarget.value
          setText(next)
          if (next !== '' || allowEmpty) setError(onValue(next))
        }}
        onBlur={() => {
          focused.current = false
          if (text === '' && clearOnBlur && value !== '') {
            const refused = onValue('')
            setError(refused)
            if (refused) { setText(before.current); onValue(before.current) }
          }
          else if (text === '' && !allowEmpty) { setText(before.current); setError(value === before.current ? '' : onValue(before.current)) }
          else if (!error) setText(value)
        }}
      />
      {error && <small class="error">{error}</small>}
    </span>
  )
}

const listInfo: Record<ListField, { title: string; add: string; example: string }> = {
  ports: { title: 'Ports', add: 'Add port', example: '8080:80' },
  volumes: { title: 'Volumes', add: 'Add volume', example: './data:/data' },
  environment: { title: 'Environment', add: 'Add variable', example: 'value' },
  labels: { title: 'Labels', add: 'Add label', example: 'value' },
}

export function ServiceFormView({ form, onEdit }: { form: ServiceForm; onEdit: (edit: (text: string) => string) => void }) {
  const apply: Apply = edit => {
    try { onEdit(edit); return '' } catch (e) {
      if (e instanceof EditError) return e.message
      throw e
    }
  }
  const scalar = (field: ScalarField, label: string, placeholder?: string) => {
    const v = form.scalars[field]
    return (
      <div class="form-row">
        <span class="label">{label}</span>
        {v.locked
          ? <span class="locked" title="Edit this in the YAML">{v.value}</span>
          : <Field value={v.value} label={label} placeholder={v.shared ? `${v.shared} (shared)` : placeholder} clearOnBlur onValue={next => apply(t => setScalar(t, form.name, field, next))} />}
      </div>
    )
  }
  const restart = form.scalars.restart
  const [restartError, setRestartError] = useState('')
  const choices = ['no', 'always', 'on-failure', 'unless-stopped']
  if (restart.value && !choices.includes(restart.value)) choices.push(restart.value)
  return (
    <div class="service-form">
      {scalar('image', 'Image', 'nginx:1.27')}
      {scalar('command', 'Command', 'From the image')}
      <label class="form-row">
        <span class="label">Restart</span>
        <select value={restart.value} disabled={restart.locked}
          onChange={e => { const v = e.currentTarget.value; setRestartError(apply(t => setScalar(t, form.name, 'restart', v))) }}>
          <option value="">{restart.shared ? `${restart.shared} (shared)` : 'Not set'}</option>
          {choices.map(c => <option key={c} value={c}>{c}</option>)}
        </select>
      </label>
      {restartError && <small class="error">{restartError}</small>}
      {(['ports', 'volumes', 'environment', 'labels'] as const).map(f => <Rows key={f} form={form} field={f} apply={apply} />)}
    </div>
  )
}

function Rows({ form, field, apply }: { form: ServiceForm; field: ListField; apply: Apply }) {
  const { rows, locked } = form.lists[field]
  const { title, add } = listInfo[field]
  const keyed = field === 'environment' || field === 'labels'
  const [adding, setAdding] = useState(false)
  const [error, setError] = useState('')
  const set = (i: number, row: Row, change: Partial<Row>) => apply(t => setRow(t, form.name, field, i, { ...row, ...change }))
  return (
    <fieldset>
      <legend>{title}</legend>
      {rows.map((row, i) => (
        <div class="list-row" key={i}>
          {row.locked
            ? <span class="locked" title="Edit this in the YAML">{row.key && `${row.key}: `}{row.value}</span>
            : <>
              {keyed && <Field value={row.key} label={`${title} ${i + 1} name`} onValue={key => set(i, row, { key })} />}
              <Field value={row.value} label={keyed ? `${row.key} value` : `${title} ${i + 1}`} allowEmpty={keyed}
                placeholder={row.inherit ? 'From the host' : ''} onValue={value => set(i, row, { value })} />
            </>}
          {!locked && <button class="quiet" aria-label={`Remove ${row.key || row.value}`} title="Remove"
            onClick={() => setError(apply(t => removeRow(t, form.name, field, i)))}>✕</button>}
        </div>
      ))}
      {adding && <NewRow field={field} keyed={keyed} onClose={() => { setAdding(false); setError('') }}
        onAdd={row => { const problem = apply(t => addRow(t, form.name, field, row)); setError(problem); return !problem }} />}
      {error && <small class="error">{error}</small>}
      {!adding && !locked && <button class="quiet add" onClick={() => setAdding(true)}>+ {add}</button>}
    </fieldset>
  )
}

/** Added to the file on Enter or when focus leaves the row. */
function NewRow({ field, keyed, onAdd, onClose }: { field: ListField; keyed: boolean; onAdd: (r: { key: string; value: string }) => boolean; onClose: () => void }) {
  const [key, setKey] = useState('')
  const [value, setValue] = useState('')
  const row = useRef<HTMLDivElement>(null)
  const first = useRef<HTMLInputElement>(null)
  useEffect(() => { first.current!.focus() }, [])
  const closed = useRef(false) // removing a focused row fires focusout once more
  const close = () => { closed.current = true; onClose() }
  const commit = (again: boolean) => {
    if (closed.current) return
    let next = { key: key.trim(), value: keyed ? value : value.trim() }
    const eq = next.key.indexOf('=')
    if (eq > 0 && !next.value) next = { key: next.key.slice(0, eq), value: next.key.slice(eq + 1) }
    if (!(keyed ? next.key : next.value)) return close()
    if (!onAdd(next)) return
    if (!again) return close()
    setKey(''); setValue(''); first.current!.focus()
  }
  const keys = (e: KeyboardEvent) => {
    if (e.key === 'Enter') { e.preventDefault(); commit(true) }
    if (e.key === 'Escape') close()
  }
  return (
    <div class="list-row" ref={row} onKeyDown={keys}
      onFocusOut={e => { if (row.current && !row.current.contains(e.relatedTarget as Node | null)) commit(false) }}>
      {keyed && <span class="field"><input ref={first} value={key} aria-label="New name" placeholder="NAME" spellcheck={false} autocapitalize="off" onInput={e => setKey(e.currentTarget.value)} /></span>}
      <span class="field"><input ref={keyed ? undefined : first} value={value} aria-label="New value" placeholder={listInfo[field].example} spellcheck={false} autocapitalize="off" onInput={e => setValue(e.currentTarget.value)} /></span>
      <button class="quiet" aria-label="Cancel" title="Cancel" onPointerDown={e => { e.preventDefault(); close() }} onClick={close}>✕</button>
    </div>
  )
}
