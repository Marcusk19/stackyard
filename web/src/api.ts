import { mustLogIn, Session, type SessionState } from './session.ts'

export interface Engine { id: string; label: string }
export interface Port { host: string; container: string }
export interface Container {
  id: string; name: string; service: string; image: string; state: string; health: string
  exitCode: number; restarts: number; created: string; started: string; ports: Port[]; newImage: boolean
  traefik: Traefik | null
}
/** What the container's labels tell Traefik. `enabled` is null when no label says. */
export interface Traefik {
  enabled: boolean | null; network: string; hosts: { name: string; url: string }[]
  routers: { protocol: string; name: string; rule: string; entrypoints: string[]; tls: boolean; certResolver: string; middlewares: string[]; service: string }[]
  services: { protocol: string; name: string; port: string; scheme: string }[]
}
export interface Service {
  name: string; image: string; build: boolean; profiles: string[] | null
  containers: Container[]; drift: '' | 'config' | 'file'; newImage: boolean
  /** What the registry has. null when there is no tag to check, '' before the first answer. */
  update: { state: '' | 'current' | 'available' | 'unknown'; reason?: string; checked?: string } | null
}
export type JobState = 'running' | 'succeeded' | 'failed' | 'canceled'
/** How far a pull or redeploy got: images done, and a percentage once there is something to measure. */
export interface Progress { phase: 'pull' | 'update'; done: number; total: number; percent?: number }
export interface Job {
  id: number; action: Action; services: string[] | null; state: JobState; error?: string; started: string; finished?: string; progress?: Progress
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
export interface Image { id: string; names: string[]; size: number; created: string | null; containers: number; origin: 'registry' | 'local' | 'unknown' }
export interface ImageUsage { images: Image[]; total: number; unused: number }
export interface EngineImages { engine: string; label: string; usage: ImageUsage | null; error: string }
export interface Pruned { removed: number; freed: number; usage: ImageUsage }

export class ApiError extends Error {
  status: number
  retryAfter: number
  constructor(status: number, message: string, retryAfter = 0) { super(message); this.status = status; this.retryAfter = retryAfter }
}

const silent = () => new ApiError(0, 'Stackyard is not responding. Check that it is still running.')

async function send<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  let res: Response
  try {
    res = await fetch(base() + path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    })
  } catch {
    throw silent()
  }
  const data = res.status === 204 ? null : await res.json().catch(() => null)
  if (res.status >= 502 && res.status <= 504 && !data) throw silent()
  if (!res.ok) throw new ApiError(res.status, data?.error ?? `Request failed (${res.status}).`, Number(res.headers.get('Retry-After')) || 0)
  return data as T
}

const sendSession = <T>(method: string, body?: unknown) => send<T>(method, 'session', body, AbortSignal.timeout(10_000))

export const session = new Session(() => sendSession<SessionState>('GET'))

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  for (;;) {
    const sent = session.changes
    try {
      return await send<T>(method, path, body)
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 401) throw e
      session.refused(sent)
      if (method !== 'GET') throw new ApiError(401, 'Your session ended before this was done. Try again.')
      await session.untilLoggedIn()
    }
  }
}

export async function logIn(password: string) {
  await sendSession('POST', { password })
  if (mustLogIn(await session.check())) throw new ApiError(0, 'The password is right, but this browser did not keep the login. Allow cookies for this address.')
}

export async function logOut() {
  await sendSession('DELETE')
  await session.leave()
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
  checkUpdates: (id: string) => call<null>('POST', `${at(id)}/updates`),
  cancel: (id: string) => call<null>('DELETE', `${at(id)}/job`),
  suggestions: () => call<Suggestion[]>('GET', 'suggestions'),
  containerFolders: (id: string, container: string, dir: string) => call<Folder>('GET', `${at(id)}/folders/${encodeURIComponent(container)}?dir=${encodeURIComponent(dir)}`),
  images: () => call<EngineImages[]>('GET', 'images'),
  pruneImages: (engine: string, images: string[]) => call<Pruned>('POST', 'images/prune', { engine, images }),
  browse: (dir: string) => call<Folder>('GET', `browse?dir=${encodeURIComponent(dir)}`),
}

const RETRY_MS = 3000

/**
 * Listens to a server stream while the tab is visible and logged in. Hidden
 * tabs let go, because browsers allow only six connections per site across all tabs.
 */
export function listen(path: string, on: Record<string, (data: any, close: () => void) => void>, onOpen?: () => void): () => void {
  let source: EventSource | null = null
  let retry: ReturnType<typeof setTimeout> | undefined
  let refusals = 0
  let done = false
  const close = () => { source?.close(); source = null; clearTimeout(retry); retry = undefined }
  const finish = () => { done = true; close(); document.removeEventListener('visibilitychange', sync); forget() }
  const paused = () => done || document.hidden || mustLogIn(session.access)
  const later = (next: () => void) => { retry = setTimeout(() => { retry = undefined; next() }, RETRY_MS) }

  const findOutWhy = async () => {
    const access = await session.check().catch(() => 'no answer' as const)
    if (paused() || source || retry) return
    if (access === 'no answer') later(findOutWhy)
    else if (++refusals < 2) later(sync)
  }

  const sync = () => {
    if (paused()) return close()
    if (source || retry) return
    const opened = source = new EventSource(base() + path)
    opened.onopen = () => { refusals = 0; onOpen?.() }
    opened.onerror = () => {
      const browserRetries = opened.readyState !== EventSource.CLOSED
      if (browserRetries || opened !== source) return
      source = null
      findOutWhy()
    }
    for (const [event, fn] of Object.entries(on)) {
      opened.addEventListener(event, e => fn(JSON.parse((e as MessageEvent).data), finish))
    }
  }
  const forget = session.onChange(() => { refusals = 0; sync() })
  document.addEventListener('visibilitychange', sync)
  sync()
  return finish
}
