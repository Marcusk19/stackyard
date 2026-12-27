import './app.css'
import { render } from 'preact'
import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import { AddStack } from './add.tsx'
import { api, listen, type Action, type Engine, type Stack } from './api.ts'
import { dirty, type Drafts } from './drafts.ts'
import { useReload } from './reload.ts'
import { StackPage } from './stack.tsx'
import { Badge, Notice, StackStatus } from './ui.tsx'

/** #/stack/<id>/<tab> */
export function parseRoute(hash: string) {
  const [, page, id, tab] = hash.split('/')
  return page === 'stack' && id ? { id, tab: tab === 'configure' ? 'configure' as const : 'services' as const } : null
}

function App() {
  const [route, setRoute] = useState(() => parseRoute(location.hash))
  const [data, setData] = useState<{ engines: Engine[]; stacks: Stack[] } | null>(null)
  const [error, setError] = useState('')
  const [offline, setOffline] = useState('')
  const [adding, setAdding] = useState(false)
  const [version, setVersion] = useState(0)
  // Unsaved edits live here, so they survive moving between stacks.
  const drafts = useRef<Record<string, Drafts>>({})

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
      if (Object.values(drafts.current).some(d => Object.values(d).some(dirty))) e.preventDefault()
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

  const stacks = data?.stacks ?? []
  return (
    <div class="layout">
      <nav class={route ? 'side has-page' : 'side'} aria-label="Stacks">
        <a class="brand" href="#/">Stackyard</a>
        <ul>
          {stacks.map(s => (
            <li key={s.id}>
              <a href={`#/stack/${s.id}/${route?.tab ?? 'services'}`} aria-current={route?.id === s.id ? 'page' : undefined}>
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
      </nav>
      <main>
        {offline && <Notice>{offline}</Notice>}
        {error && <Notice onClose={() => setError('')}>{error}</Notice>}
        {route
          ? <StackPage key={route.id} id={route.id} tab={route.tab} engines={data?.engines ?? []} version={version} startedJob={startedJob} onChanged={refresh}
              drafts={drafts.current[route.id] ?? {}} setDrafts={d => { drafts.current[route.id] = d }} />
          : data && <Overview stacks={stacks} engines={data.engines} onAdd={() => setAdding(true)} onRun={run} />}
      </main>
      {adding && data && <AddStack engines={data.engines} onClose={() => setAdding(false)} onAdded={id => { setAdding(false); refresh(); location.hash = `#/stack/${id}/services` }} />}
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

render(<App />, document.getElementById('app')!)
