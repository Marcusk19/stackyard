import './app.css'
import { render } from 'preact'
import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import { AddStack } from './add.tsx'
import { api, listen, logOut, session, type Action, type Engine, type Stack } from './api.ts'
import { anyUnsaved, type Drafts } from './drafts.ts'
import { ImagesPage } from './imagespage.tsx'
import { Login } from './login.tsx'
import { useReload } from './reload.ts'
import { mustLogIn } from './session.ts'
import { StackPage } from './stack.tsx'
import { Badge, Dialog, Notice, StackStatus } from './ui.tsx'

/** #/stack/<id>/<tab> or #/images */
export function parseRoute(hash: string) {
  const [, page, id, tab] = hash.split('/')
  if (page === 'images') return { page: 'images' as const }
  return page === 'stack' && id ? { page: 'stack' as const, id, tab: tab === 'configure' ? 'configure' as const : 'services' as const } : null
}

function App({ canLogOut }: { canLogOut: boolean }) {
  const [route, setRoute] = useState(() => parseRoute(location.hash))
  const [data, setData] = useState<{ engines: Engine[]; stacks: Stack[] } | null>(null)
  const [error, setError] = useState('')
  const [offline, setOffline] = useState('')
  const [adding, setAdding] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const [loggingOut, setLoggingOut] = useState(false)
  const [version, setVersion] = useState(0)
  // Unsaved edits live here, so they survive moving between stacks.
  const drafts = useRef<Record<string, Drafts>>({})
  const unsaved = () => anyUnsaved(drafts.current)

  // Shown by the stack page even when it finished before the page loaded.
  const startedJob = useRef(0)

  const refresh = useCallback(() => setVersion(v => v + 1), [])

  useReload(async () => {
    try { setData(await api.stacks()); setOffline('') } catch (e) { setOffline((e as Error).message) }
  }, version)

  useEffect(() => {
    let timer = 0
    const soon = () => { timer ||= window.setTimeout(() => { timer = 0; refresh() }, 150) }
    const stop = listen('events', { changed: soon }, soon)
    const navigate = () => setRoute(parseRoute(location.hash))
    // Files edited in another program do not cause container events.
    window.addEventListener('focus', soon)
    window.addEventListener('hashchange', navigate)
    const warn = (e: BeforeUnloadEvent) => {
      if (unsaved()) e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      stop(); clearTimeout(timer)
      window.removeEventListener('focus', soon)
      window.removeEventListener('hashchange', navigate)
      window.removeEventListener('beforeunload', warn)
    }
  }, [])

  const run = async (id: string, action: Action) => {
    try { startedJob.current = (await api.run(id, action)).id; refresh(); location.hash = `#/stack/${id}/services` } catch (e) { setError((e as Error).message) }
  }

  const leave = async () => {
    setLeaving(false); setLoggingOut(true)
    try { await logOut() } catch (e) { setError((e as Error).message) }
    setLoggingOut(false)
  }

  const stacks = data?.stacks ?? []
  const open = route?.page === 'stack' ? route : null
  return (
    <div class="layout" inert={loggingOut}>
      <nav class={route ? 'side has-page' : 'side'} aria-label="Stacks">
        <div class="side-head">
          <a class="brand" href="#/">Stackyard</a>
          {canLogOut && <button class="quiet" onClick={() => unsaved() ? setLeaving(true) : leave()}>Log out</button>}
        </div>
        <ul>
          {stacks.map(s => (
            <li key={s.id}>
              <a href={`#/stack/${s.id}/${open?.tab ?? 'services'}`} aria-current={open?.id === s.id ? 'page' : undefined}>
                <span class="name">{s.name}</span>
                <span class="marks">
                  {s.pending && <Badge tone="warn" title="Deploying would change something">Changes</Badge>}
                  <StackStatus stack={s} />
                </span>
              </a>
            </li>
          ))}
        </ul>
        <button onClick={() => setAdding(true)} disabled={!data}>Add stack</button>
        <a class="side-link" href="#/images" aria-current={route?.page === 'images' ? 'page' : undefined}>Images</a>
      </nav>
      <main>
        {offline && <Notice>{offline}</Notice>}
        {error && <Notice onClose={() => setError('')}>{error}</Notice>}
        {route?.page === 'images' ? <ImagesPage /> : open
          ? <StackPage key={open.id} id={open.id} tab={open.tab} engines={data?.engines ?? []} version={version} startedJob={startedJob} onChanged={refresh}
              drafts={drafts.current[open.id] ?? {}} setDrafts={d => { drafts.current[open.id] = d }} />
          : data && <Overview stacks={stacks} engines={data.engines} onAdd={() => setAdding(true)} onRun={run} />}
      </main>
      {adding && data && <AddStack engines={data.engines} onClose={() => setAdding(false)} onAdded={id => { setAdding(false); refresh(); location.hash = `#/stack/${id}/services` }} />}
      {leaving && (
        <Dialog title="Log out without saving?" onClose={() => setLeaving(false)}>
          <p>Your unsaved edits will be lost.</p>
          <div class="dialog-foot"><span class="grow" /><button onClick={() => setLeaving(false)}>Cancel</button>
            <button class="danger" onClick={leave}>Log out and lose edits</button></div>
        </Dialog>
      )}
    </div>
  )
}

function Overview({ stacks, engines, onAdd, onRun }: { stacks: Stack[]; engines: Engine[]; onAdd: () => void; onRun: (id: string, a: Action) => void }) {
  if (!engines.length) {
    return <Notice>No compose tool was found. Install Docker Compose (Podman needs it too) or nerdctl, then restart Stackyard.</Notice>
  }
  if (!stacks.length) {
    return (
      <div class="empty">
        <h1>Add your first stack</h1>
        <p>Pick a folder that has a compose file. Stackyard edits that file in place and runs it with {engines.map(e => e.label).join(' or ')}.</p>
        <button class="primary" onClick={onAdd}>Add stack</button>
      </div>
    )
  }
  return (
    <>
      <header class="page-head"><h1>All stacks</h1></header>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Stack</th><th>Status</th><th>Containers</th><th>Engine</th><th><span class="sr">Actions</span></th></tr></thead>
          <tbody>
            {stacks.map(s => (
              <tr key={s.id}>
                <td><a class="strong" href={`#/stack/${s.id}/services`}>{s.name}</a><div class="path">{s.dir}</div></td>
                <td><StackStatus stack={s} /> {s.pending && <Badge tone="warn" title="Deploying would change something">Changes</Badge>}</td>
                <td class="num">{['invalid', 'outside', 'clash', 'unknown'].includes(s.status) ? '–' : `${s.running} of ${s.total}`}</td>
                <td>{engines.find(e => e.id === s.engine)?.label ?? s.engine}</td>
                <td class="right"><button disabled={s.job?.state === 'running' || ['invalid', 'outside', 'clash'].includes(s.status)} onClick={() => onRun(s.id, 'redeploy')}>Pull and redeploy</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  )
}

function Root() {
  const [access, setAccess] = useState(session.access)
  const [error, setError] = useState('')
  useEffect(() => session.onChange(() => setAccess(session.access)), [])
  useEffect(() => {
    const ask = () => { session.check().catch(e => { setError(e.message); setTimeout(ask, 3000) }) }
    ask()
  }, [])
  if (access === 'unknown') return error ? <main><Notice>{error}</Notice></main> : null
  return (
    <>
      {access !== 'loggedOut' && <App canLogOut={access !== 'open'} />}
      {mustLogIn(access) && <Login expired={access === 'expired'} />}
    </>
  )
}

render(<Root />, document.getElementById('app')!)
