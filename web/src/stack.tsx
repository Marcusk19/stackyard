import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api, ApiError, type Action, type Container, type Engine, type Service, type Stack, type Traefik } from './api.ts'
import { Console, type ConsoleView } from './console.tsx'
import { dirty, merge, saveOrder, toDisk, type Draft, type Drafts } from './drafts.ts'
import { Editor } from './editor.tsx'
import { ServiceFormView } from './form.tsx'
import { useReload } from './reload.ts'
import { checks, outdated } from './updates.ts'
import { ago, Badge, ContainerState, Dialog, Menu, Notice, StackStatus } from './ui.tsx'
import { read } from './yamledit.ts'

interface Props {
  id: string; tab: 'services' | 'configure'; engines: Engine[]; version: number; startedJob: { current: number }; onChanged: () => void
  drafts: Drafts; setDrafts: (d: Drafts) => void
}

const errorTitle: Partial<Record<Stack['status'], string>> = {
  invalid: 'The compose tool rejects these files.',
  outside: 'Stackyard only works with stacks inside the stacks folder.',
  clash: 'Another stack uses the same project name.',
  unknown: 'The container engine did not answer.',
}

type Problem = { file: string; message: string; kind: 'invalid' | 'conflict' | 'other' }

export function StackPage({ id, tab, engines, version, startedJob, onChanged, drafts: saved, setDrafts: keep }: Props) {
  const [stack, setStack] = useState<Stack | null>(null)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [view, setView] = useState<ConsoleView | null>(null)
  const [confirm, setConfirm] = useState<'down' | 'remove' | null>(null)
  const [selected, setSelected] = useState('')
  const [saving, setSaving] = useState(false)
  const [checking, setChecking] = useState(false)
  const [problem, setProblem] = useState<Problem | null>(null)

  // The ref is the newest text, so quick edits never build on an old render.
  const latest = useRef(saved)
  const [drafts, show] = useState(saved)
  const setDrafts = (next: Drafts) => { latest.current = next; show(next); keep(next) }

  const shownJob = useRef<number | null>(null)
  const saveRun = useRef<Promise<boolean> | null>(null)
  // Counts saves, so a read that began before a save cannot bring old text back.
  const saves = useRef(0)
  const alive = useRef(true)
  useEffect(() => () => { alive.current = false }, [])
  const load = useReload(async () => {
    const began = saves.current
    try {
      const d = await api.stack(id)
      if (!alive.current) return
      setStack(d.stack); setLoadError('')
      if (saves.current === began) setDrafts(merge(latest.current, d.files))
      // Show output of a job started elsewhere, such as the overview.
      const job = d.stack.job
      if (job && (job.state === 'running' || job.id === startedJob.current) && shownJob.current !== job.id) { startedJob.current = 0; shownJob.current = job.id; setView({ kind: 'job', id: job.id }) }
    } catch (e) { if (alive.current) setLoadError((e as Error).message) }
  }, version)

  if (!stack) return loadError ? <Notice>{loadError}</Notice> : <p class="muted">Loading…</p>

  const busy = stack.job?.state === 'running' || stack.status === 'clash' || stack.status === 'outside'
  const update = outdated(stack.services)
  const deployFirst = stack.pending && !update // only a pull fetches an update
  const unsaved = Object.values(drafts).some(dirty)

  const run = async (action: Action, services: string[] = []) => {
    try {
      const job = await api.run(id, action, services)
      shownJob.current = job.id
      setView({ kind: 'job', id: job.id }); setError('')
      onChanged()
    } catch (e) { setError((e as Error).message) }
  }

  const checkUpdates = async () => {
    setChecking(true); setError('')
    location.hash = `#/stack/${id}/services` // where the result shows
    try { await api.checkUpdates(id); await load() } catch (e) { setError((e as Error).message) }
    setChecking(false)
  }

  const setText = (name: string, text: string) => {
    setProblem(null)
    setDrafts({ ...latest.current, [name]: { ...latest.current[name], text } })
  }

  // Pressing save again while one runs waits for that one instead of racing it.
  const save = (force = false): Promise<boolean> => saveRun.current ??= saveAll(force).finally(() => { saveRun.current = null })

  const saveAll = async (force: boolean): Promise<boolean> => {
    setSaving(true); setProblem(null)
    let name = ''
    try {
      for (const d of saveOrder(latest.current)) {
        name = d.name
        saves.current++
        const { revision } = await api.save(id, toDisk(d), force)
        saves.current++
        const now = latest.current[d.name]
        setDrafts({ ...latest.current, [d.name]: { ...now, base: d.text, revision, stale: false } })
      }
      onChanged()
      return true
    } catch (e) {
      const status = e instanceof ApiError ? e.status : 0
      setProblem({ file: name, message: (e as Error).message, kind: status === 422 ? 'invalid' : status === 409 ? 'conflict' : 'other' })
      if (status === 409) load() // not awaited: steady updates would keep the buttons off
      return false
    } finally { setSaving(false) }
  }

  const discard = (names: string[]) => {
    setProblem(null)
    const next = { ...latest.current }
    for (const n of names) next[n] = { ...next[n], text: next[n].base, stale: false }
    setDrafts(next)
    load()
  }

  const overwrite = async (name: string) => {
    try {
      const disk = (await api.stack(id)).files.find(f => f.name === name)
      setDrafts({ ...latest.current, [name]: { ...latest.current[name], revision: disk?.revision ?? '', stale: false } })
      await save()
    } catch (e) { setError((e as Error).message) }
  }

  const configure = (service: string) => {
    setSelected(service)
    location.hash = `#/stack/${id}/configure`
  }

  return (
    <div class="stack-page">
      <header class="page-head">
        <div>
          <h1>{stack.name}</h1>
          <div class="path">{stack.dir}</div>
        </div>
        <StackStatus stack={stack} />
        {update && <Badge tone="new" title="Pull and redeploy to use the newer image">Update available</Badge>}
        <span class="grow" />
        <button class={deployFirst ? 'primary' : ''} disabled={busy} onClick={() => run('deploy')}>Deploy</button>
        <button class={deployFirst ? '' : 'primary'} disabled={busy} onClick={() => run('redeploy')}>Pull and redeploy</button>
        <Menu label="More">
          <button disabled={checking || !stack.services.some(s => s.update)} title="Asks the registry about every deployed image that has a tag" onClick={checkUpdates}>Check for updates</button>
          <button disabled={busy} onClick={() => run('pull')}>Pull images only</button>
          <button disabled={busy} onClick={() => run('restart')}>Restart</button>
          <button disabled={busy} onClick={() => run('stop')}>Stop</button>
          <button disabled={busy} onClick={() => setConfirm('down')}>Take down…</button>
          {stack.job && <button onClick={() => setView({ kind: 'job', id: stack.job!.id, log: true })}>Show last output</button>}
          <button onClick={() => setConfirm('remove')}>Remove from dashboard…</button>
        </Menu>
      </header>

      <div class="tabs">
        <a href={`#/stack/${id}/services`} aria-current={tab === 'services' ? 'page' : undefined}>Services</a>
        <a href={`#/stack/${id}/configure`} aria-current={tab === 'configure' ? 'page' : undefined}>Configure{unsaved && <span title="Unsaved changes"> •</span>}</a>
        <span class="grow" />
        {(engines.length > 1 || !engines.some(e => e.id === stack.engine)) && (
          <label class="engine">Run with <select value={stack.engine} disabled={busy}
            onChange={e => api.setEngine(id, e.currentTarget.value).then(onChanged, err => setError(err.message))}>
            {!engines.some(e => e.id === stack.engine) && <option value={stack.engine}>{stack.engine} (missing)</option>}
            {engines.map(e => <option key={e.id} value={e.id}>{e.label}</option>)}
          </select></label>
        )}
      </div>

      {loadError && <Notice>{loadError}</Notice>}
      {error && <Notice onClose={() => setError('')}>{error}</Notice>}
      {stack.error && <Notice><strong>{errorTitle[stack.status]}</strong><pre>{stack.error}</pre></Notice>}

      {stack.status === 'outside'
        ? <p class="muted">Stackyard does not read, change or run it. Put all of its files inside the stacks folder, or choose More, then Remove from dashboard.</p>
        : tab === 'services'
        ? <Services stack={stack} busy={busy} checking={checking} onRun={run} onConfigure={configure} logsOf={view?.kind === 'logs' ? view.container.id : ''} onLogs={container => setView({ kind: 'logs', container })} />
        : <Configure stack={stack} id={id} drafts={drafts} selected={selected} onSelect={setSelected} saving={saving} problem={problem} busy={busy}
            getText={name => latest.current[name].text} onText={setText} onSave={save} onDiscard={discard} onOverwrite={overwrite}
            onSaveAndDeploy={async () => { if (await save()) await run('deploy') }} />}

      {view && <Console stackId={id} view={view} onClose={() => setView(null)} />}

      {confirm === 'down' && (
        <Dialog title={`Take down ${stack.name}?`} onClose={() => setConfirm(null)}>
          <p>This stops and removes the stack's containers and networks. Named volumes and your files stay.</p>
          <div class="dialog-foot"><span class="grow" /><button onClick={() => setConfirm(null)}>Cancel</button>
            <button class="danger" onClick={() => { setConfirm(null); run('down') }}>Take down</button></div>
        </Dialog>
      )}
      {confirm === 'remove' && (
        <Dialog title={`Remove ${stack.name} from the dashboard?`} onClose={() => setConfirm(null)}>
          <p>Containers keep running and files stay where they are. You can add the folder again later.{unsaved && ' Your unsaved edits will be lost.'}</p>
          <div class="dialog-foot"><span class="grow" /><button onClick={() => setConfirm(null)}>Cancel</button>
            <button class="danger" onClick={() => api.remove(id).then(() => { setDrafts({}); location.hash = '#/'; onChanged() }, e => { setConfirm(null); setError(e.message) })}>Remove</button></div>
        </Dialog>
      )}
    </div>
  )
}

function why(s: Service): string {
  const reasons = []
  if (s.drift === 'config') reasons.push('Config changed since the last deploy.')
  if (s.drift === 'file') reasons.push('Files were edited after this container was created.')
  if (s.newImage) reasons.push('A newer image has been pulled.')
  return reasons.join(' ')
}

function Services({ stack, busy, checking, onRun, onConfigure, logsOf, onLogs }: {
  stack: Stack; busy: boolean; checking: boolean; onRun: (a: Action, s: string[]) => void; onConfigure: (s: string) => void; logsOf: string; onLogs: (c: Container) => void
}) {
  const { since, failed } = checks(stack.services)
  if (stack.status === 'invalid' && !stack.leftovers.length) return <p><a href={`#/stack/${stack.id}/configure`}>Open the configuration</a> to fix it.</p>
  return (
    <>
      {stack.services.length > 0 && <div class="services">
        {stack.services.map(s => (
          <article key={s.name}>
            <div class="service-head">
              <h2>{s.name}</h2>
              <code>{s.image || (s.build ? 'Built from a Dockerfile' : 'No image')}</code>
              {(s.drift || s.newImage) && <Badge tone="warn" title={why(s)}>{s.drift === 'file' ? 'Files edited' : s.newImage && !s.drift ? 'New image ready' : 'Config changed'}</Badge>}
              {s.update?.state === 'available' && <Badge tone="new" title="The registry has a newer image under this tag. Pull and redeploy to use it.">Update available</Badge>}
              <span class="grow" />
              <button onClick={() => onConfigure(s.name)}>Configure</button>
              <button class={s.update?.state === 'available' ? 'primary' : ''} disabled={busy} onClick={() => onRun('redeploy', [s.name])}>Pull and redeploy</button>
              {s.containers.length > 0 && <button disabled={busy} onClick={() => onRun('restart', [s.name])}>Restart</button>}
            </div>
            {s.containers.map(c => <ContainerRow key={c.id} c={c} open={c.id === logsOf} onLogs={onLogs} />)}
            {!s.containers.length && <p class="muted">{s.profiles?.length ? `Only runs with profile ${s.profiles.join(' or ')}.` : stack.status === 'unknown' ? 'State unknown.' : 'Not deployed yet.'}</p>}
          </article>
        ))}
      </div>}
      {checking ? <p class="muted" role="status">Checking for newer images…</p> : (since || failed.length > 0) && (
        <div class="muted">
          {since && <p>Checked for newer images {Date.now() - Date.parse(since) < 60_000 ? 'just now' : `${ago(since)} ago`}.</p>}
          {failed.map(f => <p key={f}>{f}</p>)}
        </div>
      )}
      {stack.leftovers.length > 0 && (
        <section class="services leftovers">
          <article>
            <div class="service-head">
              <h2>{stack.status === 'invalid' ? 'Containers' : 'No longer in the compose file'}</h2>
              <span class="grow" />
              {stack.status !== 'invalid' && <button disabled={busy} onClick={() => onRun('cleanup', [])}>Deploy and remove these</button>}
            </div>
            {stack.leftovers.map(c => <ContainerRow key={c.id} c={c} open={c.id === logsOf} onLogs={onLogs} />)}
          </article>
        </section>
      )}
    </>
  )
}

function ContainerRow({ c, open, onLogs }: { c: Container; open: boolean; onLogs: (c: Container) => void }) {
  const [showTraefik, setShowTraefik] = useState(false)
  const t = c.traefik
  return (
    <>
      <div class={open ? 'container-row on' : 'container-row'}>
        <ContainerState c={c} />
        {/* Covers the whole row, so a click anywhere but on a link or button opens the logs. */}
        <button class="cname" aria-label={`Logs: ${c.name}`} aria-pressed={open} onClick={() => onLogs(c)}>{c.name}</button>
        <span class="ports">
          {t?.hosts.map(h => h.url && c.state === 'running'
            ? <a key={h.name} class="host" href={h.url} target="_blank" rel="noreferrer">{h.name}</a>
            : <span key={h.name} class="host muted">{h.name}</span>)}
          {c.ports.map(p => p.container.endsWith('/tcp')
            ? <a key={p.host + p.container} href={`http://${location.hostname}:${p.host}`} target="_blank" rel="noreferrer">{p.host}→{p.container.replace('/tcp', '')}</a>
            : <span key={p.host + p.container}>{p.host}→{p.container}</span>)}
        </span>
        <span class="muted num">{c.state === 'running' && `Up ${ago(c.started)}`}{c.restarts > 0 && `, ${c.restarts} restarts`}</span>
        {t && <button class="quiet traefik-toggle" aria-expanded={showTraefik} aria-label={`Traefik settings: ${c.name}`} onClick={() => setShowTraefik(!showTraefik)}>
          {t.enabled === false ? 'Traefik off' : 'Traefik'} <span aria-hidden="true">{showTraefik ? '▴' : '▾'}</span></button>}
        <span class="logs-hint" aria-hidden="true">Logs</span>
      </div>
      {t && showTraefik && <TraefikSettings t={t} />}
    </>
  )
}

function TraefikSettings({ t }: { t: Traefik }) {
  const target = (s: Traefik['services'][number]) => [s.name, s.port && `port ${s.port}`, s.scheme].filter(Boolean).join(', ')
  // Without a name, Traefik takes the container's only service.
  const serviceOf = (r: Traefik['routers'][number]) => {
    const own = t.services.filter(s => s.protocol === r.protocol)
    return r.service ? own.find(s => s.name.toLowerCase() === r.service.replace(/@docker$/, '').toLowerCase()) : own.length === 1 ? own[0] : undefined
  }
  const used = t.routers.map(serviceOf)
  const spare = t.services.filter(s => !used.includes(s))
  return (
    <div class="traefik">
      {t.enabled === false && <p>Turned off by <code>traefik.enable</code>, so Traefik ignores this container.</p>}
      {t.enabled === null && <p class="muted">No <code>traefik.enable</code> label, so Traefik's own settings decide whether it uses this container.</p>}
      {!t.routers.length && t.enabled !== false && <p class="muted">The labels set no router. Traefik then uses its default rule.</p>}
      <div class="routers">
        {t.routers.map((r, i) => (
          <dl key={r.protocol + r.name}>
            <dt>Router</dt><dd><strong>{r.name}</strong>{r.protocol !== 'http' && ` (${r.protocol.toUpperCase()})`}</dd>
            {r.protocol !== 'udp' && <><dt>Rule</dt><dd>{r.rule ? <code>{r.rule}</code> : <span class="muted">Traefik's default</span>}</dd></>}
            <dt>Entrypoints</dt><dd>{r.entrypoints.join(', ') || <span class="muted">Traefik's default</span>}</dd>
            {r.protocol !== 'udp' && <><dt>TLS</dt><dd>{r.tls ? `On${r.certResolver && `, certificate from ${r.certResolver}`}` : <span class="muted">Not set</span>}</dd></>}
            {r.middlewares.length > 0 && <><dt>Middlewares</dt><dd>{r.middlewares.join(', ')}</dd></>}
            {(used[i] || r.service) && <><dt>Service</dt><dd>{used[i] ? target(used[i]!) : r.service}</dd></>}
          </dl>
        ))}
      </div>
      {(t.network || spare.length > 0) && (
        <dl>
          {spare.length > 0 && <><dt>Service</dt><dd>{spare.map(s => <div key={s.protocol + s.name}>{target(s)}</div>)}</dd></>}
          {t.network && <><dt>Network</dt><dd>{t.network}</dd></>}
        </dl>
      )}
    </div>
  )
}

/** A running container of a service, or "". */
const running = (stack: Stack, service: string) =>
  stack.services.find(s => s.name === service)?.containers.find(c => c.state === 'running')?.id ?? ''

function Configure({ stack, id, drafts, selected, onSelect, saving, problem, busy, getText, onText, onSave, onSaveAndDeploy, onDiscard, onOverwrite }: {
  stack: Stack; id: string; drafts: Drafts; selected: string; onSelect: (s: string) => void; saving: boolean; problem: Problem | null; busy: boolean
  getText: (name: string) => string; onText: (name: string, text: string) => void; onSave: (force?: boolean) => Promise<boolean>
  onSaveAndDeploy: () => void; onDiscard: (names: string[]) => void; onOverwrite: (name: string) => void
}) {
  const names = Object.keys(drafts)
  const [file, setFile] = useState(() => names.find(n => read(drafts[n].text).services?.some(s => s.name === selected)) ?? names[0])
  const draft: Draft | undefined = drafts[file] ?? drafts[names[0]]
  const env = draft?.name === '.env'
  const reading = useMemo(() => env || !draft ? null : read(draft.text), [draft?.text, env])
  const live = useCheck(id, draft)
  if (!draft) return <Notice>There is no compose file in this folder any more.</Notice>

  const changed = names.filter(n => dirty(drafts[n]))
  const service = reading?.services?.find(s => s.name === selected) ?? reading?.services?.[0]
  const syntax = reading?.problem ?? ''
  return (
    <div class="configure">
      <div class="files" role="group" aria-label="Files">
        {names.map(n => <button key={n} class={n === draft.name ? 'file on' : 'file'} aria-pressed={n === draft.name} onClick={() => setFile(n)}>
          {n}{dirty(drafts[n]) ? ' •' : drafts[n].revision === '' && !drafts[n].problem ? ' (new)' : ''}</button>)}
      </div>

      {(draft.stale || problem?.kind === 'conflict' && problem.file === draft.name) && (
        <Notice tone="warn">
          <strong>{draft.name} changed on disk while you were editing.</strong>
          <div class="row"><button onClick={() => onDiscard([draft.name])}>Load the version on disk</button>
            <button onClick={() => onOverwrite(draft.name)}>Keep mine and overwrite</button></div>
        </Notice>
      )}
      {problem && problem.kind !== 'conflict' && (
        <Notice>
          <strong>{problem.file} was not saved.</strong><pre>{problem.message}</pre>
          {problem.kind === 'invalid' && <button onClick={() => onSave(true)}>Save anyway</button>}
        </Notice>
      )}

      {draft.problem ? <Notice><strong>{draft.name} cannot be edited here.</strong><pre>{draft.problem}</pre></Notice> : <div class={env ? 'split only' : 'split'}>
        {!env && (
          <div class="form-pane">
            {reading?.services && reading.services.length > 0 && service && <>
              <div class="service-tabs" role="group" aria-label="Services">
                {reading.services.map(s => <button key={s.name} class={s === service ? 'on' : ''} aria-pressed={s === service} onClick={() => onSelect(s.name)}>{s.name}</button>)}
              </div>
              <ServiceFormView key={`${draft.name}/${service.name}`} form={service} storage={reading.storage}
                where={{ stack: stack.id, root: stack.root, visible: stack.visible, service: service.name, running: running(stack, service.name) }} onEdit={edit => onText(draft.name, edit(getText(draft.name)))} />
            </>}
            {reading?.services?.length === 0 && <p class="muted">This file has no services yet. Add one in the YAML.</p>}
            {syntax && <p class="muted">The form comes back once the YAML is valid.</p>}
          </div>
        )}
        <div class="editor-pane">
          <Editor key={draft.name} file={draft.name} text={draft.text} getText={() => getText(draft.name)} onChange={t => onText(draft.name, t)} onSave={() => { if (changed.length) onSave() }} />
          {(syntax || live) && <pre class="lint" role="status">{syntax || live}</pre>}
        </div>
      </div>}

      <footer class="savebar">
        <span class="grow muted">{changed.length ? `Unsaved: ${changed.join(', ')}` : 'All changes are saved.'}</span>
        <button disabled={!changed.length || saving} onClick={() => onDiscard(changed)}>Discard</button>
        <button disabled={!changed.length || saving} onClick={() => onSave()}>Save</button>
        <button class="primary" disabled={!changed.length || saving || busy} onClick={onSaveAndDeploy}>Save and deploy</button>
      </footer>
    </div>
  )
}

/** Asks the compose tool about unsaved text once typing pauses. */
function useCheck(id: string, draft: Draft | undefined): string {
  const [problem, setProblem] = useState('')
  const changed = !!draft && dirty(draft)
  useEffect(() => {
    if (!changed) { setProblem(''); return }
    let current = true
    const timer = setTimeout(() => {
      api.check(id, draft.name, draft.text).then(r => { if (current) setProblem(r.problem) }, () => {})
    }, 600)
    return () => { current = false; clearTimeout(timer) }
  }, [id, draft?.name, draft?.text, changed])
  return problem
}
