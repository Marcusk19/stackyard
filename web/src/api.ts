export interface Engine { id: string; label: string }
export interface Port { host: string; container: string }
export interface Container {
  id: string; name: string; service: string; image: string; state: string; health: string
  exitCode: number; restarts: number; created: string; started: string; ports: Port[]; newImage: boolean
}
export interface Service {
  name: string; image: string; build: boolean; profiles: string[] | null
  containers: Container[]; drift: '' | 'config' | 'file'; newImage: boolean
}
export type JobState = 'running' | 'succeeded' | 'failed' | 'canceled'
export interface Job {
  id: number; action: Action; services: string[] | null; state: JobState; error?: string; started: string; finished?: string
}
export type Status = 'running' | 'partial' | 'stopped' | 'down' | 'invalid' | 'outside' | 'clash' | 'unknown'
export interface Stack {
  id: string; engine: string; dir: string; root: string; visible: string; name: string; status: Status; running: number; total: number
  pending: boolean; error: string; services: Service[]; leftovers: Container[]; job: Job | null
}
export interface DiskFile { name: string; content: string; revision: string; problem?: string }
export type Action = 'deploy' | 'pull' | 'redeploy' | 'restart' | 'stop' | 'down' | 'cleanup'
export interface Suggestion { engine: string; project: string; dir: string; files: string[] | null }
export interface Folder { dir: string; parent: string; compose: boolean; unseen?: boolean; dirs: { name: string; path: string; compose: boolean }[] }

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) { super(message); this.status = status }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(base() + path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Stackyard is not responding. Check that it is still running.')
  }
  const data = res.status === 204 ? null : await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, data?.error ?? `Request failed (${res.status}).`)
  return data as T
}

/** location.origin leaves out a password in the address, which fetch would reject. */
const base = () => `${location.origin}/api/`

const at = (id: string) => `stacks/${encodeURIComponent(id)}`

export const api = {
  stacks: () => call<{ engines: Engine[]; stacks: Stack[] }>('GET', 'stacks'),
  stack: (id: string) => call<{ stack: Stack; files: DiskFile[] }>('GET', at(id)),
  add: (s: { engine: string; dir: string; project?: string; files?: string[] | null }) => call<{ id: string }>('POST', 'stacks', s),
  remove: (id: string) => call<null>('DELETE', at(id)),
  setEngine: (id: string, engine: string) => call<null>('PUT', `${at(id)}/engine`, { engine }),
  check: (id: string, name: string, content: string) => call<{ problem: string }>('POST', `${at(id)}/check`, { name, content }),
  save: (id: string, f: DiskFile, force: boolean) => call<{ revision: string }>('PUT', `${at(id)}/file`, { name: f.name, content: f.content, revision: f.revision, force }),
  run: (id: string, action: Action, services: string[] = []) => call<Job>('POST', `${at(id)}/job`, { action, services }),
  cancel: (id: string) => call<null>('DELETE', `${at(id)}/job`),
  suggestions: () => call<Suggestion[]>('GET', 'suggestions'),
  containerFolders: (id: string, container: string, dir: string) => call<Folder>('GET', `${at(id)}/folders/${encodeURIComponent(container)}?dir=${encodeURIComponent(dir)}`),
  browse: (dir: string) => call<Folder>('GET', `browse?dir=${encodeURIComponent(dir)}`),
}

/**
 * Listens to a server stream while the tab is visible. Hidden tabs let go,
 * because browsers allow only six connections per site across all tabs.
 */
export function listen(path: string, on: Record<string, (data: any, close: () => void) => void>, onOpen?: () => void): () => void {
  let source: EventSource | null = null
  let done = false
  const close = () => { source?.close(); source = null }
  const finish = () => { done = true; close(); document.removeEventListener('visibilitychange', sync) }
  const sync = () => {
    if (document.hidden) return close()
    if (source || done) return
    source = new EventSource(base() + path)
    if (onOpen) source.onopen = onOpen
    for (const [event, fn] of Object.entries(on)) {
      source.addEventListener(event, e => fn(JSON.parse((e as MessageEvent).data), finish))
    }
  }
  document.addEventListener('visibilitychange', sync)
  sync()
  return finish
}
