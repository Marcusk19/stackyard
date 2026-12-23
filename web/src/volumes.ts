// Reading and writing "HOST:CONTAINER:OPTIONS", and the paths on both sides.

export interface Mount { host: string; container: string; options: string[] }

/** Splits at colons, except inside ${NAME:-default}. */
function parts(value: string): string[] {
  const out = ['']
  let depth = 0
  for (let i = 0; i < value.length; i++) {
    if (value.startsWith('${', i)) depth++
    if (value[i] === '}' && depth) depth--
    if (value[i] === ':' && !depth) out.push('')
    else out[out.length - 1] += value[i]
  }
  return out
}

/** Null for anything that is not plainly a host side and a container side. */
export function splitVolume(value: string): Mount | null {
  const [host, container, options, ...rest] = parts(value)
  if (!host || !container || !/^[/$]/.test(container) || options === '' || rest.length) return null
  return { host, container, options: options?.split(',') ?? [] }
}

export const joinVolume = (m: Mount) => [m.host, m.container, m.options.join(',')].filter(Boolean).join(':')

export const readOnly = (m: Mount) => m.options.includes('ro')
export const withReadOnly = (options: string[], on: boolean) => [...options.filter(o => o !== 'ro' && o !== 'rw'), ...(on ? ['ro'] : [])]

const hasColon = (v: string) => parts(v).length > 1

export const isPath = (v: string) => /^([/~$]|\.\.?(\/|$))/.test(v)
export const storageName = /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/

export const tidy = (p: string) => '/' + p.split('/').reduce<string[]>((out, k) => {
  if (k === '..') out.pop()
  else if (k && k !== '.') out.push(k)
  return out
}, []).join('/')
export const up = (p: string) => p.replace(/\/[^/]*$/, '') || '/'
export const inside = (p: string, top: string) => top === '/' || p === top || p.startsWith(top + '/')

// Compose reads $NAME as a variable, and $$ as a plain $.
export const escape = (folder: string) => folder.replaceAll('$', () => '$$')
export const unescape = (value: string) => value.replaceAll('$$', () => '$')

/** The real folder a value in the compose file means, or null when only the engine can tell. */
export function toFolder(value: string, root: string): string | null {
  const literal = value.replaceAll('$$', '')
  if (!isPath(value) || value.startsWith('~') || literal.includes('$')) return null
  const p = unescape(value)
  return tidy(p.startsWith('/') ? p : `${root}/${p}`)
}

/** How a real folder is written in the compose file. */
export function fromFolder(folder: string, root: string): string {
  const p = folder === root ? './' : root !== '/' && folder.startsWith(root + '/') ? '.' + folder.slice(root.length) : folder
  return escape(p)
}

export function hostProblem(v: string, storage: string[]): string {
  if (!v) return 'Pick a folder on this server.'
  if (hasColon(v)) return 'A path cannot contain a colon.'
  if (!isPath(v) && !storage.includes(v)) return `Pick “${v}” from the list, or start with ./ for a folder.`
  return ''
}

export function containerProblem(v: string, taken: string[]): string {
  if (!v) return 'Pick a folder in the container.'
  if (hasColon(v)) return 'A path cannot contain a colon.'
  if (!/^[/$]/.test(v)) return 'Start the container folder with /.'
  if (v.startsWith('/') && tidy(v) === '/') return 'Pick a folder inside the container, not / itself.'
  if (taken.includes(place(v))) return 'Another volume already uses that container folder.'
  return ''
}

/** The container side of any volume, including anonymous ones, or "" when there is none to tell. */
export function target(value: string): string {
  const container = splitVolume(value)?.container ?? (value.startsWith('/') ? parts(value)[0] : '')
  return container && place(container)
}

/** For telling whether two container sides are the same folder. */
export const place = (v: string) => v.startsWith('/') ? tidy(v) : v
