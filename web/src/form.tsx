import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Icon, NewVolume, type Place } from './newvolume.tsx'
import { Field } from './ui.tsx'
import { joinVolume, place, readOnly, splitVolume, target, withReadOnly, type Mount } from './volumes.ts'
import { addRow, declareStorage, EditError, removeRow, setRow, setScalar, type ListField, type Row, type ScalarField, type ServiceForm } from './yamledit.ts'

type Apply = (edit: (text: string) => string) => string

type PlainList = Exclude<ListField, 'volumes'>

const listInfo: Record<PlainList, { title: string; add: string; example: string }> = {
  ports: { title: 'Ports', add: 'Add port', example: '8080:80' },
  environment: { title: 'Environment', add: 'Add variable', example: 'value' },
  labels: { title: 'Labels', add: 'Add label', example: 'value' },
}

export function ServiceFormView({ form, storage, where, onEdit }: { form: ServiceForm; storage: string[]; where: Place; onEdit: (edit: (text: string) => string) => void }) {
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
      <Rows form={form} field="ports" apply={apply} />
      <Volumes form={form} storage={storage} where={where} apply={apply} />
      <Rows form={form} field="environment" apply={apply} />
      <Rows form={form} field="labels" apply={apply} />
    </div>
  )
}

function Rows({ form, field, apply }: { form: ServiceForm; field: PlainList; apply: Apply }) {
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

function Volumes({ form, storage, where, apply }: { form: ServiceForm; storage: string[]; where: Place; apply: Apply }) {
  const { rows, locked } = form.lists.volumes
  const [adding, setAdding] = useState(false)
  const [error, setError] = useState('')
  const more = useRef<HTMLButtonElement>(null)
  const wasAdding = useRef(false)
  useEffect(() => {
    if (wasAdding.current && !adding) more.current?.focus()
    wasAdding.current = adding
  }, [adding])
  // Typed text can become splittable halfway through. Splitting then would take the cursor away.
  const [typing, setTyping] = useState(-1)
  const taken = rows.map(r => target(r.value))
  return (
    <fieldset>
      <legend>Volumes</legend>
      {rows.map((row, i) => {
        const mount = row.locked || typing === i ? null : splitVolume(row.value)
        const set = (value: string) => apply(t => setRow(t, form.name, 'volumes', i, { key: '', value }))
        const remove = !locked && <button class={mount ? 'x' : 'quiet'} aria-label={`Remove ${row.value}`} title="Remove"
          onPointerDown={e => e.preventDefault()} /* the text box keeps the cursor, so the row does not split under the click */
          onClick={() => { setTyping(-1); setError(apply(t => removeRow(t, form.name, 'volumes', i))) }}>✕</button>
        if (mount) return <VolumeRow key={i} name={`Volume ${i + 1}`} mount={mount} taken={taken.filter((_, j) => j !== i)} onMount={m => set(joinVolume(m))}>{remove}</VolumeRow>
        return (
          <div class="list-row" key={i} onFocusIn={() => { if (!row.locked) setTyping(i) }} onFocusOut={e => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setTyping(-1) }}>
            {row.locked ? <span class="locked" title="Edit this in the YAML">{row.value}</span> : <Field value={row.value} label={`Volume ${i + 1}`} onValue={set} />}
            {remove}
          </div>
        )
      })}
      {adding && <NewVolume where={where} storage={storage} taken={taken} onClose={() => setAdding(false)}
        onAdd={v => {
          const value = joinVolume({ host: v.host, container: v.container, options: v.readOnly ? ['ro'] : [] })
          const problem = apply(t => addRow(v.newStorage ? declareStorage(t, v.host) : t, form.name, 'volumes', { key: '', value }))
          if (!problem) setAdding(false)
          return problem
        }} />}
      {error && <small class="error">{error}</small>}
      {!adding && !locked && <button class="quiet add" ref={more} onClick={() => { setError(''); setAdding(true) }}>+ Add volume</button>}
    </fieldset>
  )
}

function VolumeRow({ name, mount, taken, onMount, children }: { name: string; mount: Mount; taken: string[]; onMount: (m: Mount) => string; children: ComponentChildren }) {
  const [error, setError] = useState('')
  // A side that would move the colon between the two is not a side any more.
  const change = (part: Partial<Mount>) => {
    const next = { ...mount, ...part }
    if (part.container !== undefined && taken.includes(place(part.container))) return 'Another volume already uses that container folder.'
    const back = splitVolume(joinVolume(next))
    if (back?.host === next.host && back.container === next.container) return onMount(next)
    return part.container !== undefined && !/^[/$]/.test(part.container) ? 'Start the container folder with /.' : 'A path cannot contain a colon.'
  }
  const others = mount.options.filter(o => o !== 'ro' && o !== 'rw')
  return (
    <div class="vol" role="group" aria-label={name}>
      <div class="box">
        <label class="half host"><span class="tag">This server (host)</span>
          <Field value={mount.host} label={`${name}, on this server (host)`} restore onValue={host => change({ host: host.trim() })} /></label>
        <label class="half container"><span class="tag"><Icon name="to" />Container</span>
          <Field value={mount.container} label={`${name}, in the container`} restore onValue={container => change({ container: container.trim() })} /></label>
        {children}
      </div>
      <div class="options">
        <label class="check"><input type="checkbox" aria-label={`${name}, read-only`} checked={readOnly(mount)}
          onChange={e => setError(change({ options: withReadOnly(mount.options, e.currentTarget.checked) }))} />Read-only</label>
        {others.length > 0 && <span>Other options: <code>{others.join(',')}</code></span>}
      </div>
      {error && <small class="error">{error}</small>}
    </div>
  )
}

/** Added to the file on Enter or when focus leaves the row. */
function NewRow({ field, keyed, onAdd, onClose }: { field: PlainList; keyed: boolean; onAdd: (r: { key: string; value: string }) => boolean; onClose: () => void }) {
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
