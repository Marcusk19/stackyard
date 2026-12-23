// Form edits as text splices. A change touches only the characters it needs,
// so comments, quoting and layout elsewhere in the file stay as they were.
import {
  isAlias, isCollection, isMap, isPair, isScalar, isSeq, parseDocument,
  type Document, type Pair, type Scalar, type YAMLMap, type YAMLSeq,
} from 'yaml'

export type ScalarField = 'image' | 'command' | 'restart'
export type ListField = 'ports' | 'volumes' | 'environment' | 'labels'

/** `locked` values can be shown but not edited. `shared` is what a merge key supplies when the service sets nothing. */
export interface Value { value: string; present: boolean; locked: boolean; shared: string }
/** `inherit` marks a variable with no value, which compose takes from the host. */
export interface Row { key: string; value: string; locked: boolean; inherit: boolean }
export interface ServiceForm {
  name: string
  scalars: Record<ScalarField, Value>
  lists: Record<ListField, { rows: Row[]; locked: boolean }>
}
/** `storage` holds the names under the file's own top-level "volumes". */
export type Reading = { services: ServiceForm[]; storage: string[]; problem: '' } | { services: null; problem: string }

/** Thrown when a form edit cannot be made without side effects. */
export class EditError extends Error {}

const keyed = (f: ListField) => f === 'environment' || f === 'labels'
const parseOptions = { merge: true } as const

function load(text: string): Document {
  return parseDocument(text, parseOptions)
}

export function read(text: string): Reading {
  const doc = load(text)
  if (doc.errors.length) return { services: null, problem: doc.errors[0].message }
  const map = doc.get('services')
  const declared = doc.get('volumes')
  const storage = isMap(declared) ? declared.items.map(keyText).filter(name => name !== '<<') : []
  if (map == null) return { services: [], storage, problem: '' }
  if (!isMap(map)) return { services: null, problem: '"services" should be a list of named services.' }
  const services: ServiceForm[] = []
  for (const pair of map.items) {
    const name = keyText(pair)
    if (name === '<<') continue
    const node = isMap(pair.value) ? pair.value : null
    services.push({
      name,
      scalars: {
        image: readScalar(node, 'image', doc),
        command: readScalar(node, 'command', doc),
        restart: readScalar(node, 'restart', doc),
      },
      lists: {
        ports: readList(node, 'ports', doc),
        volumes: readList(node, 'volumes', doc),
        environment: readList(node, 'environment', doc),
        labels: readList(node, 'labels', doc),
      },
    })
  }
  return { services, storage, problem: '' }
}

function keyText(pair: Pair): string {
  // With merging on, the library reads the "<<" key as a symbol.
  if (isScalar(pair.key)) return typeof pair.key.value === 'symbol' ? '<<' : String(pair.key.value)
  return String(pair.key)
}

function findPair(map: YAMLMap | null, key: string): Pair | undefined {
  return map?.items.find(p => keyText(p) === key)
}

/** The value a field gets through a "<<" merge key, or undefined. */
function merged(map: YAMLMap | null, field: string, doc: Document): unknown {
  const from = findPair(map, '<<')?.value
  for (const source of isSeq(from) ? from.items : [from]) {
    const node = isAlias(source) ? source.resolve(doc) : source
    if (!isMap(node)) continue
    const value = findPair(node, field)?.value ?? merged(node, field, doc)
    if (value !== undefined) return value
  }
  return undefined
}

function isBlockScalar(s: Scalar): boolean {
  return s.type === 'BLOCK_FOLDED' || s.type === 'BLOCK_LITERAL'
}

/** What the user typed: 1.10 stays "1.10" instead of becoming 1.1. */
function scalarText(s: Scalar): string {
  if (s.value === null) return s.source ?? ''
  return s.type === 'PLAIN' && s.source !== undefined ? s.source : String(s.value)
}

function editable(node: unknown): node is Scalar {
  return isScalar(node) && !isBlockScalar(node)
}

function readScalar(map: YAMLMap | null, field: ScalarField, doc: Document): Value {
  const pair = findPair(map, field)
  if (!pair) {
    const from = merged(map, field, doc)
    return { value: '', present: false, locked: false, shared: from === undefined ? '' : summary(from) }
  }
  const v = pair.value
  if (v == null) return { value: '', present: true, locked: false, shared: '' }
  if (editable(v)) return { value: scalarText(v), present: true, locked: false, shared: '' }
  return { value: summary(v), present: true, locked: true, shared: '' }
}

function readList(map: YAMLMap | null, field: ListField, doc: Document): { rows: Row[]; locked: boolean } {
  const v = findPair(map, field)?.value
  const shared = v === undefined ? merged(map, field, doc) : undefined
  if (shared !== undefined) return { rows: [{ key: '', value: `${summary(shared)} (shared, edit in the YAML)`, locked: true, inherit: false }], locked: true }
  if (v == null || (isScalar(v) && v.value === null)) return { rows: [], locked: false }
  if (isMap(v) && keyed(field)) {
    return {
      locked: false,
      rows: v.items.map(p => {
        const key = keyText(p)
        const value = p.value
        if (key === '<<') return { key, value: summary(value), locked: true, inherit: false }
        if (value == null || (isScalar(value) && value.value === null)) return { key, value: '', locked: false, inherit: true }
        if (editable(value)) return { key, value: scalarText(value), locked: false, inherit: false }
        return { key, value: summary(value), locked: true, inherit: false }
      }),
    }
  }
  if (isSeq(v)) return { locked: false, rows: v.items.map(item => readItem(item, field)) }
  return { rows: [{ key: '', value: summary(v), locked: true, inherit: false }], locked: true }
}

function readItem(item: unknown, field: ListField): Row {
  if (!editable(item)) return { key: '', value: summary(item), locked: true, inherit: false }
  const text = scalarText(item)
  if (!keyed(field)) return { key: '', value: text, locked: false, inherit: false }
  const i = text.indexOf('=')
  return i < 0
    ? { key: text, value: '', locked: false, inherit: true }
    : { key: text.slice(0, i), value: text.slice(i + 1), locked: false, inherit: false }
}

function summary(node: unknown): string {
  if (isAlias(node)) return `*${node.source}`
  if (isMap(node)) {
    const get = (k: string) => { const v = node.get(k); return v == null ? '' : String(v) }
    if (get('target')) return [get('published') || get('source'), get('target')].filter(Boolean).join(':')
  }
  if (isCollection(node)) return node.items.map(i => isPair(i) ? `${keyText(i)}: ${summary(i.value)}` : summary(i)).join(', ')
  return isScalar(node) ? String(node.value ?? '').trim() : ''
}

// Positions

type Ranged = { range?: [number, number, number] | null }
const start = (n: unknown) => (n as Ranged).range![0]

/** Where the visible content of a node ends, without trailing blank lines or comments. */
function contentEnd(node: unknown): number {
  if (isPair(node)) return node.value && (node.value as Ranged).range ? Math.max(contentEnd(node.key), contentEnd(node.value)) : contentEnd(node.key)
  if (isCollection(node) && !node.flow && node.items.length) return contentEnd(node.items[node.items.length - 1])
  const end = (node as Ranged).range![1]
  return isScalar(node) && isBlockScalar(node) ? Math.max(start(node), end - 1) : end
}

const lineStart = (t: string, pos: number) => t.lastIndexOf('\n', pos - 1) + 1
const lineEnd = (t: string, pos: number) => { const i = t.indexOf('\n', pos); return i < 0 ? t.length : i + 1 }
const indentAt = (t: string, pos: number) => /^ */.exec(t.slice(lineStart(t, pos)))![0]
const splice = (t: string, from: number, to: number, put: string) => t.slice(0, from) + put + t.slice(to)

function insertLines(t: string, pos: number, lines: string): string {
  const at = lineEnd(t, pos)
  if (at > 0 && t[at - 1] !== '\n') return splice(t, at, at, '\n' + lines)
  return splice(t, at, at, lines + '\n')
}

// Values

/** The data without shared references, or null when an alias points nowhere. */
function plain(doc: Document): unknown {
  try { return JSON.parse(JSON.stringify(doc.toJS())) } catch { return null }
}

function survives(source: string, value: string, flow: boolean): boolean {
  const text = flow ? `[${source}]` : `k: ${source}`
  // Compose tools differ in YAML version, so the value must read the same in both.
  return (['1.1', '1.2'] as const).every(version => {
    const doc = parseDocument(text, { version })
    if (doc.errors.length || doc.warnings.length) return false
    const v = plain(doc) as any
    return flow ? v?.length === 1 && v[0] === value : v?.k === value
  })
}

function render(value: string, style: { like?: Scalar; flow: boolean; quote?: boolean }): string {
  const { like, flow, quote } = style
  if (like?.type === 'QUOTE_SINGLE' && !/[\x00-\x1f\x7f]/.test(value)) return `'${value.replaceAll("'", "''")}'`
  const plain = !quote && like?.type !== 'QUOTE_DOUBLE'
  if (plain && !/[\r\n]/.test(value) && survives(value, value, flow)) return value
  return JSON.stringify(value)
}

const rowText = (row: { key: string; value: string }, inherit = false) => inherit ? row.key : `${row.key}=${row.value}`
const pairText = (row: { key: string; value: string }, flow: boolean) => `${render(row.key, { flow })}: ${render(row.value, { flow })}`

// Edits

interface Target { doc: Document; service: Pair; map: YAMLMap | null; pair?: Pair }

function locate(text: string, service: string, field: string): Target {
  const doc = load(text)
  if (doc.errors.length) throw new EditError('Fix the YAML error first.')
  const services = doc.get('services')
  const pair = isMap(services) ? findPair(services, service) : undefined
  if (!pair) throw new EditError(`"${service}" is not in this file.`)
  const map = isMap(pair.value) ? pair.value : null
  if (!map && pair.value != null && !(isScalar(pair.value) && pair.value.value === null)) {
    throw new EditError('This service is shared through a YAML anchor. Edit it in the YAML.')
  }
  return { doc, service: pair, map, pair: findPair(map, field) }
}

/** Parses the result and confirms that only the intended value changed. */
function verify(before: Document, text: string, service: string, field: string, expected: unknown): string {
  const after = load(text)
  if (after.errors.length === 0) {
    const [a, b] = [plain(before), plain(after)] as any[]
    if (!a || !b) throw new EditError('Fix the YAML error first.')
    const got = b.services?.[service]?.[field]
    a.services[service] ??= {}
    b.services[service] ??= {}
    delete a.services[service][field]
    delete b.services[service][field]
    if (canonical(a) === canonical(b) && (expected === undefined || canonical(got) === canonical(expected))) return text
  }
  throw new EditError('This value is shared or written in a way the form cannot change safely. Edit it in the YAML.')
}

function canonical(v: unknown): string {
  return JSON.stringify(v, (_, x) =>
    x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).sort(([p], [q]) => p < q ? -1 : 1)) : x)
}

const ownValue = (pair: Pair | undefined, doc: Document) => {
  const v = pair?.value as { toJS?: (d: Document) => unknown } | null | undefined
  return v?.toJS ? JSON.parse(JSON.stringify(v.toJS(doc) ?? null)) : null
}

/** Sets a single value. An empty string removes the key. */
export function setScalar(text: string, service: string, field: ScalarField, value: string): string {
  const { doc, map, pair, service: owner } = locate(text, service, field)
  let next: string
  if (value === '') {
    if (!pair) return text
    if (merged(map, field, doc) !== undefined) throw new EditError('Removing this would bring back a shared value. Edit it in the YAML.')
    next = removePair(text, map!, pair)
    return verify(doc, next, service, field, undefined)
  }
  if (!pair) next = addPair(text, owner, map, flow => `${field}: ${render(value, { flow })}`)
  else next = setPairValue(text, pair, value, !!map!.flow)
  return verify(doc, next, service, field, value)
}

export function setRow(text: string, service: string, field: ListField, index: number, row: { key: string; value: string }): string {
  const { doc, map, pair } = locate(text, service, field)
  const node = pair?.value
  const own = ownValue(pair, doc)
  if (isSeq(node)) {
    const item = node.items[index]
    if (!editable(item)) throw new EditError('Edit this entry in the YAML.')
    const old = readItem(item, field)
    const value = keyed(field) ? rowText(row, old.inherit && row.value === '') : row.value
    own[index] = value
    const next = splice(text, start(item), item.range![1], render(value, { like: item, flow: !!node.flow, quote: field === 'ports' }))
    return verify(doc, next, service, field, own)
  }
  if (isMap(node)) {
    const entry = node.items[index]
    const old = readList(map, field, doc).rows[index]
    if (!entry || old.locked) throw new EditError('Edit this entry in the YAML.')
    if (row.key !== old.key && row.key in own) throw new EditError(`${row.key} is already set.`)
    let next = text
    const expected = { ...own }
    if (row.value !== old.value) {
      next = setPairValue(next, entry, row.value, !!node.flow)
      expected[old.key] = row.value
    }
    if (row.key !== old.key) {
      const key = entry.key as Scalar
      next = splice(next, start(key), key.range![1], render(row.key, { like: key, flow: !!node.flow }))
      const kept = expected[old.key]
      delete expected[old.key]
      expected[row.key] = kept
    }
    return verify(doc, next, service, field, expected)
  }
  throw new EditError('Edit this in the YAML.')
}

export function addRow(text: string, service: string, field: ListField, row: { key: string; value: string }): string {
  const { doc, map, pair, service: owner } = locate(text, service, field)
  const node = pair?.value
  const own = ownValue(pair, doc)
  const item = (flow: boolean) => render(keyed(field) ? rowText(row) : row.value, { flow, quote: field === 'ports' })
  const itemValue = keyed(field) ? rowText(row) : row.value

  if (isSeq(node)) {
    if (keyed(field) && node.items.some(i => readItem(i, field).key === row.key)) throw new EditError(`${row.key} is already set.`)
    const last = node.items[node.items.length - 1]
    const next = node.flow
      ? addFlow(text, node, item(true))
      : insertLines(text, contentEnd(last), `${indentAt(text, start(last) || start(node))}- ${item(false)}`)
    return verify(doc, next, service, field, [...own, itemValue])
  }
  if (isMap(node)) {
    if (own && row.key in own) throw new EditError(`${row.key} is already set.`)
    const next = node.flow
      ? addFlow(text, node, pairText(row, true))
      : insertLines(text, contentEnd(node), indentAt(text, start(node.items[0].key)) + pairText(row, false))
    return verify(doc, next, service, field, { ...own, [row.key]: row.value })
  }
  if (merged(map, field, doc) !== undefined) throw new EditError(`${field} is shared through a YAML merge. Adding here would replace all of it. Edit it in the YAML.`)
  const expected = keyed(field) ? { [row.key]: row.value } : [itemValue]
  const flowBody = () => keyed(field) ? `{${pairText(row, true)}}` : `[${item(true)}]`
  const child = () => keyed(field) ? pairText(row, false) : `- ${item(false)}`
  let next: string
  if (pair && !map!.flow && (node == null || (isScalar(node) && node.value === null && !node.source))) {
    const pad = indentAt(text, start(pair.key))
    next = insertLines(text, start(pair.key), `${pad}  ${child()}`)
  } else if (pair) {
    throw new EditError('Edit this in the YAML.')
  } else {
    next = addPair(text, owner, map, (flow, pad) => flow ? `${field}: ${flowBody()}` : `${field}:\n${pad}  ${child()}`)
  }
  return verify(doc, next, service, field, expected)
}

export function removeRow(text: string, service: string, field: ListField, index: number): string {
  const { doc, map, pair } = locate(text, service, field)
  const node = pair?.value
  if (!isSeq(node) && !isMap(node)) throw new EditError('Edit this in the YAML.')
  if (node.items.length === 1 && merged(map, field, doc) !== undefined) throw new EditError('Removing the last entry would bring back shared ones. Edit it in the YAML.')
  if (node.items.length === 1) return verify(doc, removePair(text, map!, pair!), service, field, undefined)
  const own = ownValue(pair, doc)
  const gone = (node as YAMLSeq).items[index] as unknown
  if (Array.isArray(own)) own.splice(index, 1)
  else delete own[keyText(gone as Pair)]
  let next: string
  if (node.flow) next = removeFlow(text, node, index)
  else {
    const from = start(isPair(gone) ? gone.key : gone)
    next = splice(text, lineStart(text, from), lineEnd(text, contentEnd(gone)), '')
  }
  return verify(doc, next, service, field, own)
}

/** Lists a named volume under the top-level "volumes", which compose requires. */
export function declareStorage(text: string, name: string): string {
  const doc = load(text)
  if (doc.errors.length) throw new EditError('Fix the YAML error first.')
  const root = doc.contents
  if (!isMap(root)) throw new EditError('Add this storage in the YAML.')
  const pair = findPair(root, 'volumes')
  const node = pair?.value
  const own = ownValue(pair, doc) ?? {}
  if (Object.hasOwn(own, name)) return text
  const empty = node == null || (isScalar(node) && node.value === null && !node.source)
  const pad = root.items.length ? indentAt(text, start(root.items[0].key)) : ''
  const key = render(name, { flow: false })
  let next: string
  if (root.flow || !(empty || isMap(node))) throw new EditError('Add this storage in the YAML.')
  else if (!pair) next = insertLines(text, contentEnd(root), `\n${pad}volumes:\n${pad}  ${key}:`)
  else if (!isMap(node)) next = insertLines(text, start(pair.key), `${pad}  ${key}:`)
  else if (node.flow) next = addFlow(text, node, `${key}: {}`)
  else next = insertLines(text, contentEnd(node), `${indentAt(text, start(node.items[0].key))}${key}:`)

  const after = load(next)
  const [a, b] = [plain(doc), plain(after)] as any[]
  if (!after.errors.length && a && b && Object.hasOwn(b.volumes ?? {}, name)) {
    delete b.volumes[name]
    a.volumes ??= {}
    if (canonical(a) === canonical(b)) return next
  }
  throw new EditError('Add this storage in the YAML.')
}

const itemStart = (n: unknown) => start(isPair(n) ? n.key : n)

function addFlow(t: string, node: YAMLMap | YAMLSeq, item: string): string {
  const last = node.items[node.items.length - 1]
  return last === undefined
    ? splice(t, node.range![0] + 1, node.range![0] + 1, item)
    : splice(t, contentEnd(last), contentEnd(last), ', ' + item)
}

function removeFlow(t: string, node: YAMLMap | YAMLSeq, index: number): string {
  const { items } = node
  const own = [itemStart(items[index]), contentEnd(items[index])] as const
  // Take the item along with one comma, from whichever side has a neighbor.
  const from = index > 0 && index === items.length - 1 ? contentEnd(items[index - 1]) : own[0]
  const to = index < items.length - 1 ? itemStart(items[index + 1]) : own[1]
  const between = t.slice(from, own[0]) + t.slice(own[1], to)
  if (!/^[\s,]*$/.test(between)) throw new EditError('There is a comment or anchor next to this entry. Edit it in the YAML.')
  return splice(t, from, to, '')
}

function setPairValue(t: string, pair: Pair, value: string, flow: boolean): string {
  const v = pair.value
  if (v == null || (isScalar(v) && v.value === null && !v.source)) {
    const colon = t.indexOf(':', (pair.key as Scalar).range![1])
    return splice(t, colon + 1, colon + 1, ' ' + render(value, { flow }))
  }
  if (!editable(v)) throw new EditError('Edit this in the YAML.')
  return splice(t, start(v), v.range![1], render(value, { like: v, flow }))
}

function removePair(t: string, map: YAMLMap, pair: Pair): string {
  if (map.flow) return removeFlow(t, map, map.items.indexOf(pair))
  return splice(t, lineStart(t, start(pair.key)), lineEnd(t, contentEnd(pair)), '')
}

function addPair(t: string, service: Pair, map: YAMLMap | null, body: (flow: boolean, pad: string) => string): string {
  if (map?.flow) return addFlow(t, map, body(true, ''))
  if (!map || !map.items.length) {
    const pad = indentAt(t, start(service.key)) + '  '
    return insertLines(t, start(service.key), pad + body(false, pad))
  }
  const pad = indentAt(t, start(map.items[0].key))
  return insertLines(t, contentEnd(map), pad + body(false, pad))
}
