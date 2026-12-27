import type { ComponentChildren } from 'preact'
import { useEffect, useId, useRef, useState } from 'preact/hooks'
import { api, ApiError, type Folder } from './api.ts'
import { holdUnsaved } from './drafts.ts'
import { containerProblem, escape, fromFolder, hostProblem, inside, isPath, storageName, tidy, toFolder, unescape, up } from './volumes.ts'

/** What the folder lists need to know about the stack. `running` is the ID of a running container, or "". */
export interface Place { stack: string; root: string; visible: string; service: string; running: string }
export interface Volume { host: string; container: string; readOnly: boolean; newStorage: boolean }

type Side = 'host' | 'container'
type Listing = { names: string[]; note: string; state: 'loading' | 'ok' | 'failed' }
type Option = { key: string; label: string; spoken?: string; icon?: keyof typeof icons; into?: boolean; off?: boolean; chosen?: boolean; run: (byKey: boolean) => void }

const STORAGE = 'storage' // stands in for a folder on the host side
const LOADING = 'Loading…'
const UNSEEN = 'Stackyard runs in a container that cannot see this folder. You can still type its path.'
const other = (s: Side): Side => s === 'host' ? 'container' : 'host'
const join = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name
/** Raising the keyboard on a phone would cover the folders. */
const touch = () => matchMedia('(pointer: coarse)').matches

/** One box in two halves, and a panel that shows the folders of both sides. */
export function NewVolume({ where, storage, taken, onAdd, onClose }: {
  where: Place; storage: string[]; taken: string[]; onAdd: (v: Volume) => string; onClose: () => void
}) {
  const id = useId()
  const box = useRef<HTMLDivElement>(null)
  const inputs = { host: useRef<HTMLInputElement>(null), container: useRef<HTMLInputElement>(null) }
  const [side, setSide] = useState<Side>('host')
  const [text, setText] = useState({ host: '', container: '' })
  const [dir, setDir] = useState({ host: where.root, container: '/' })
  const [find, setFind] = useState({ host: '', container: '' })
  const [wanted, setAt] = useState('') // key of the option the arrow keys are on
  const [naming, setNaming] = useState<'' | 'folder' | 'storage'>('')
  const [made, setMade] = useState({ folder: '', storage: '' }) // named here, not there yet
  const [readOnly, setReadOnly] = useState(false)
  const [told, setTold] = useState(false)
  const [refused, setRefused] = useState('')
  const filled = !!(text.host || text.container)
  useEffect(() => filled ? holdUnsaved() : undefined, [filled])

  const known = made.storage && !storage.includes(made.storage) ? [...storage, made.storage] : storage
  const hidden = !inside(dir.host, where.visible)
  const lists: Record<Side, Listing> = {
    host: useFolders(dir.host === STORAGE || hidden ? '' : dir.host, dir.host, api.browse),
    container: useFolders(where.running && dir.container, where.running + dir.container, d => api.containerFolders(where.stack, where.running, d)),
  }

  useEffect(() => {
    if (!touch()) inputs.host.current!.focus({ preventScroll: true })
    // Clear of the save bar. When there is no room for all of it, the text box matters most.
    const el = box.current!, covered = parseFloat(getComputedStyle(el).scrollMarginBottom)
    el.scrollIntoView({ block: el.offsetHeight + covered > innerHeight ? 'start' : 'nearest' })
  }, [])

  // Values
  const clean = {
    host: (v: string) => { const f = toFolder(v, where.root); return f === null ? v : fromFolder(f, where.root) },
    container: (v: string) => v.startsWith('/') ? tidy(v) : v,
  }
  const now = { host: clean.host(text.host.trim()), container: clean.container(text.container.trim()) }
  const problems = { host: hostProblem(now.host, known), container: containerProblem(now.container, taken) }

  const turn = (to: Side) => {
    setSide(to); setAt('')
    if (!touch() || box.current!.contains(document.activeElement)) inputs[to].current!.focus({ preventScroll: true })
  }
  const go = (s: Side, to: string, byKey: boolean) => {
    if (side !== s) turn(s)
    setDir({ ...dir, [s]: to }); setFind({ ...find, [s]: '' }); setNaming('')
    // Text that is not a path was only a filter.
    if (find[s] && !isPath(text[s])) setText({ ...text, [s]: '' })
    setAt(byKey ? 'use' : '')
  }
  const choose = (s: Side, value: string) => {
    setText({ ...text, [s]: value }); setFind({ ...find, [s]: '' }); setNaming(''); setTold(false); setRefused('')
    turn(problems[other(s)] ? other(s) : s)
  }
  const type = (s: Side, raw: string) => {
    const v = raw.trim()
    setText({ ...text, [s]: raw }); setSide(s); setAt(''); setNaming(''); setTold(false); setRefused('')
    const cut = v.lastIndexOf('/') + 1
    const folder = s === 'host' ? toFolder(cut ? v.slice(0, cut) : './', where.root) : unescape(tidy(v.slice(0, cut)))
    if (isPath(v) && folder !== null) {
      setDir({ ...dir, [s]: folder })
      const rest = v.slice(cut)
      setFind({ ...find, [s]: /^\.\.?$/.test(rest) || (!cut && rest[0] === '~') || rest.replaceAll('$$', '').includes('$') ? '' : unescape(rest) })
    } else {
      setFind({ ...find, [s]: isPath(v) ? '' : v })
      if (s === 'container') setDir({ ...dir, container: '/' })
      else if (dir.host === STORAGE) setDir({ ...dir, host: where.root })
    }
  }
  const nameNew = (what: 'folder' | 'storage', name: string): string => {
    if (!name) return 'Type a name.'
    if (what === 'storage' && !storageName.test(name)) return 'Use only letters, digits, dots, dashes and underscores.'
    if (what === 'folder' && (/[/:]/.test(name) || /^\.\.?$/.test(name))) return 'A folder name cannot contain / or a colon.'
    const value = what === 'storage' ? name : fromFolder(join(dir.host, name), where.root)
    setMade({ ...made, [what]: value })
    choose('host', value)
    return ''
  }
  const add = () => {
    if (problems.host || problems.container) {
      setTold(true)
      return turn(problems.host ? 'host' : 'container')
    }
    setRefused(onAdd({ ...now, readOnly, newStorage: now.host === made.storage && !storage.includes(made.storage) }))
  }

  // What each side offers
  const offers = (s: Side) => {
    const here = dir[s], list = lists[s], word = find[s]
    const head: Option[] = [], body: Option[] = [], foot: Option[] = []
    const matches = (n: string) => n.toLowerCase().includes(word.toLowerCase())
    const pick = (value: string): Option =>
      ({ key: '=' + value, label: value, spoken: `Use storage ${value}`, icon: 'disk', chosen: now.host === value, run: () => choose('host', value) })
    const path = (folder: string) => s === 'host' ? fromFolder(folder, where.root) : escape(folder)

    if (here === STORAGE) {
      head.push({ key: 'up', label: 'Up', spoken: 'Back to the folders', icon: 'up', run: k => go('host', where.root, k) })
      body.push(...known.map(pick))
      foot.push({ key: 'name', label: 'New storage', icon: 'plus', run: () => { setNaming('storage'); setAt('') } })
      return { head, body, foot, note: 'The container engine keeps the files for you. Good when you do not need to open them yourself.' }
    }
    if (s === 'container' && !where.running) return { head, body, foot, note: `${where.service} is not running, so its folders cannot be listed. You can still type a path.` }

    const above = s === 'host' && hidden ? where.root : up(here)
    if (here !== '/' && (s === 'container' || hidden || inside(above, where.visible))) {
      head.push({ key: 'up', label: 'Up', spoken: `Up to ${path(above)}`, icon: 'up', run: k => go(s, above, k) })
    }
    if (here !== '/' && !word && list.state !== 'failed') {
      const value = path(here), used = s === 'container' && taken.includes(value)
      head.push({ key: 'use', label: used ? 'Already in use' : now[s] === value ? 'Picked' : 'Use this folder', spoken: used ? undefined : `Use ${value}`, off: used, chosen: now[s] === value, run: () => choose(s, value) })
    }
    const names = list.names.filter(matches)
    body.push(...names.map((n): Option => {
      const folder = join(here, n)
      return { key: '/' + n, label: n, spoken: `Open ${n}`, icon: 'folder', into: true, chosen: now[s] === path(folder), run: k => go(s, folder, k) }
    }))
    let note = s === 'host' && hidden ? UNSEEN : list.note
    if (list.state === 'ok' && !names.length) note = word ? 'No folder by that name.' : 'No folders inside.'
    if (s === 'host') {
      const bare = word && !isPath(text.host.trim())
      if (bare) body.push(...known.filter(matches).map(pick))
      if (word && list.state === 'ok' && !names.includes(word)) body.push({ key: 'folder', label: `New folder “${word}”`, icon: 'plus', run: () => nameNew('folder', word) })
      if (bare && !known.includes(word) && storageName.test(word)) body.push({ key: 'storage', label: `New storage “${word}”`, icon: 'plus', run: () => nameNew('storage', word) })
      if (!word) {
        if (list.state === 'ok') foot.push({ key: 'name', label: 'New folder', icon: 'plus', run: () => { setNaming('folder'); setAt('') } })
        foot.push({ key: 'managed', label: 'Managed storage', icon: 'disk', into: true, run: k => go('host', STORAGE, k) })
      }
    }
    return { head, body, foot, note }
  }
  const shown = { host: offers('host'), container: offers('container') }
  const live = [...shown[side].head, ...shown[side].body, ...shown[side].foot].filter(o => !o.off)
  // A folder just opened may not offer what the arrow keys were meant to land on.
  const at = wanted && (live.find(o => o.key === wanted) ?? live[0])?.key || ''
  useEffect(() => { if (at) box.current!.querySelector('.opt.at')?.scrollIntoView({ block: 'nearest' }) }, [at])

  const keys = (e: KeyboardEvent) => {
    const all = live
    const i = all.findIndex(o => o.key === at)
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (e.isComposing) return
    if (step && all.length) {
      e.preventDefault()
      const first = Math.max(0, all.findIndex(o => o.key !== 'up'))
      setAt(all[i < 0 ? (step > 0 ? first : all.length - 1) : (i + step + all.length) % all.length].key)
    } else if (e.key === 'ArrowRight' && all[i]?.into) { e.preventDefault(); all[i].run(true) }
    else if (e.key === 'ArrowLeft' && i >= 0 && all[0].key === 'up') { e.preventDefault(); all[0].run(true) }
    else if (e.key === 'Enter') {
      e.preventDefault()
      if (all[i]) all[i].run(true)
      else if (problems[side]) setTold(true)
      else if (problems[other(side)]) turn(other(side))
      else add()
    }
  }

  const optionId = (s: Side, key: string) => `${id}-${s}-${encodeURIComponent(key)}` // an ID cannot hold spaces
  const option = (s: Side, o: Option, cls = '') => {
    const on = side === s && at === o.key
    return (
      <div key={o.key} id={optionId(s, o.key)} role="option" aria-selected={!!o.chosen} aria-disabled={o.off} aria-label={o.spoken} title={o.label}
        class={`opt ${cls} ${on ? 'at' : ''} ${o.chosen ? 'chosen' : ''}`} onClick={() => { if (!o.off) o.run(false) }}>
        {o.icon && <Icon name={o.icon} />}<span class="name">{o.label}</span>
        {o.chosen && <Icon name="tick" />}{o.into && <Icon name="into" />}
      </div>
    )
  }

  const column = (s: Side) => {
    const { head, body, foot, note } = shown[s]
    const above = head.find(o => o.key === 'up'), use = head.find(o => o.key === 'use')
    const title = dir[s] === STORAGE ? 'Managed storage' : s === 'container' && !where.running ? '' : s === 'host' ? fromFolder(dir.host, where.root) : escape(dir.container)
    return (
      <div class={`col ${s} ${side === s ? 'on' : ''}`} onClick={e => { if (side !== s && !(e.target as Element).closest('.opt, .naming')) turn(s) }}>
        <div class="list" role="listbox" id={`${id}-${s}`} aria-label={s === 'host' ? 'Folders on this server' : 'Folders in the container'}>
          {(above || title) && <div class="where" role="presentation">
            {above && option(s, above, 'up')}
            <span class="here" title={title}><bdi>{title}</bdi></span>
          </div>}
          {use && option(s, use, 'use')}
          <div class="scroll" role="presentation">
            {note && <p class="note" aria-hidden="true">{note}</p>}
            {body.map(o => option(s, o))}
          </div>
          {!naming || s !== 'host' ? foot.length > 0 && <div class="more" role="presentation">{foot.map(o => option(s, o))}</div> : null}
        </div>
        {naming && s === 'host' && <Naming what={naming} onName={n => nameNew(naming, n)} onClose={() => { setNaming(''); inputs.host.current!.focus({ preventScroll: true }) }} />}
      </div>
    )
  }

  const half = (s: Side, tag: ComponentChildren, label: string) => (
    <label class={`half ${s} ${side === s ? 'on' : ''}`}>
      <span class="tag">{tag}</span>
      <input ref={inputs[s]} value={text[s]} role="combobox" aria-label={label} aria-expanded={side === s} aria-controls={`${id}-${s}`} aria-autocomplete="list"
        aria-activedescendant={side === s && at ? optionId(s, at) : undefined} aria-invalid={told && !!problems[s]}
        placeholder="Pick or type" spellcheck={false} autocapitalize="off" autocomplete="off" title={text[s]}
        onFocus={() => { if (side !== s) { setSide(s); setAt('') } }} onInput={e => type(s, e.currentTarget.value)} onKeyDown={keys} />
    </label>
  )

  const problem = refused || (told && (problems.host || problems.container))
  return (
    <div class={`vol open on-${side}`} role="group" aria-label="New volume" ref={box}
      onKeyDown={e => { if (e.key === 'Escape') { e.preventDefault(); onClose() } }}>
      <div class="box">
        {half('host', 'This server (host)', 'New volume, folder on this server (host)')}
        {half('container', <><Icon name="to" />Container</>, 'New volume, folder in the container')}
        <button class="x" aria-label="Cancel" title="Cancel" onClick={onClose}>✕</button>
      </div>
      {/* The cursor stays in the text box while the lists are clicked. */}
      <div class="panel" onMouseDown={e => { if (!(e.target as Element).closest('input, button, label')) e.preventDefault() }}>
        <p class="sr" role="status">{shown[side].note === LOADING ? '' : shown[side].note}</p>
        <div class="cols">{column('host')}{column('container')}</div>
        <div class="foot">
          <label class="check"><input type="checkbox" checked={readOnly} onChange={e => setReadOnly(e.currentTarget.checked)} />Read-only: the container cannot change the files</label>
          <p class={problem ? 'says error' : 'says'} aria-live="polite">{problem || summary()}</p>
          <button class={problems.host || problems.container ? '' : 'primary'} onClick={add}>Add volume</button>
        </div>
      </div>
    </div>
  )

  function summary(): ComponentChildren {
    const from = now.host === './' ? 'the stack folder' : <>{isPath(now.host) ? '' : 'the storage '}<code>{now.host}</code></>
    if (problems.host && problems.container) return 'Pick a folder on each side.'
    if (problems.container) return <>Now pick where {from} goes in the container.</>
    if (problems.host) return <>Now pick what the container sees at <code>{now.container}</code>.</>
    return <>The container sees {from} at <code>{now.container}</code>{readOnly && ', read-only'}.{now.host === made.folder && ' The folder is created when you deploy.'}</>
  }
}

function Naming({ what, onName, onClose }: { what: 'folder' | 'storage'; onName: (name: string) => string; onClose: () => void }) {
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const use = () => setError(onName(name.trim()))
  const input = useRef<HTMLInputElement>(null)
  const id = useId()
  useEffect(() => { input.current!.focus({ preventScroll: true }) }, [])
  return (
    <div class="naming" onKeyDown={e => {
      if (e.key === 'Enter' && e.target === input.current) { e.preventDefault(); use() }
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose() }
    }}>
      <label for={id}>{what === 'folder' ? 'New folder name' : 'New storage name'}</label>
      <div>
        <input id={id} ref={input} value={name} spellcheck={false} autocapitalize="off" autocomplete="off" aria-invalid={!!error} onInput={e => { setName(e.currentTarget.value); setError('') }} />
        <button onClick={use}>Use</button>
      </div>
      {error && <small class="error" role="alert">{error}</small>}
    </div>
  )
}

/** The folders inside `dir`. A list is kept while the panel is open, a failure only until the folder is opened again. */
function useFolders(dir: string, key: string, load: (dir: string) => Promise<Folder>): Listing {
  const [seen, setSeen] = useState<Record<string, Listing>>({})
  useEffect(() => {
    if (!dir || seen[key]?.state === 'ok') return
    let current = true
    const keep = (l: Listing) => { if (current) setSeen(s => ({ ...s, [key]: l })) }
    load(dir).then(
      f => keep(f.unseen ? { names: [], note: UNSEEN, state: 'failed' } : { names: f.dirs.map(d => d.name).sort((a, b) => a.localeCompare(b)), note: '', state: 'ok' }),
      (e: Error) => {
        const status = e instanceof ApiError ? e.status : 0
        const note = status === 404 ? 'This folder is not there, or cannot be opened.' : status === 403 ? 'Stackyard may not open this folder.' : `${e.message[0].toUpperCase()}${e.message.slice(1)}.`
        keep({ names: [], note: `${note.replace(/\.\.$/, '.')} You can still type a path.`, state: 'failed' })
      })
    return () => { current = false }
  }, [key, dir])
  return seen[key] ?? { names: [], note: dir ? LOADING : '', state: dir ? 'loading' : 'failed' }
}

const icons = {
  folder: 'M1.5 3.5h4l1.5 2h5.5v6h-11z', into: 'M5 3l4 4-4 4', up: 'M7 11.5v-9M3 6.5l4-4 4 4', tick: 'M2.5 7.5l3 3 6-7', to: 'M1.5 7h10M8 3.5L11.5 7 8 10.5',
  plus: 'M7 2.5v9M2.5 7h9', disk: 'M2 3.8c0-2.4 10-2.4 10 0v6.4c0 2.4-10 2.4-10 0zM2 3.8c0 2.4 10 2.4 10 0',
}
export function Icon({ name }: { name: keyof typeof icons }) {
  return <svg class={`icon ${name}`} width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><path d={icons[name]} /></svg>
}
