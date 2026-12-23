import { useEffect, useState } from 'preact/hooks'
import { api, type Engine, type Folder, type Suggestion } from './api.ts'
import { Badge, Dialog, Notice } from './ui.tsx'

export function AddStack({ engines, onClose, onAdded }: { engines: Engine[]; onClose: () => void; onAdded: (id: string) => void }) {
  const [engine, setEngine] = useState(engines[0]?.id ?? '')
  const [found, setFound] = useState<Suggestion[]>([])
  const [folder, setFolder] = useState<Folder | null>(null)
  const [path, setPath] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const open = async (dir: string) => {
    try {
      const f = await api.browse(dir)
      setFolder(f); setPath(f.dir); setError('')
    } catch (e) { setError((e as Error).message) }
  }
  useEffect(() => { open(''); api.suggestions().then(setFound, () => {}) }, [])

  const add = async (s: Parameters<typeof api.add>[0]) => {
    setBusy(true)
    try { onAdded((await api.add(s)).id) } catch (e) { setError((e as Error).message); setBusy(false) }
  }
  const label = (id: string) => engines.find(e => e.id === id)?.label ?? id

  return (
    <Dialog title="Add stack" onClose={onClose}>
      {error && <Notice>{error}</Notice>}
      {found.length > 0 && (
        <section>
          <h3>Already on this machine</h3>
          <ul class="pick">
            {found.map(s => (
              <li key={s.dir + s.project}>
                <div><strong>{s.project}</strong> <span class="muted">{label(s.engine)}</span><div class="path">{s.dir}</div></div>
                <button disabled={busy} onClick={() => add(s)}>Add</button>
              </li>
            ))}
          </ul>
        </section>
      )}
      <section>
        <h3>Choose a folder</h3>
        <form class="path-form" onSubmit={e => { e.preventDefault(); open(path) }}>
          <input value={path} aria-label="Folder path" spellcheck={false} onInput={e => setPath(e.currentTarget.value)} />
          <button type="submit">Open</button>
        </form>
        {folder && (
          <ul class="folders">
            {folder.dir !== folder.parent && <li><button class="quiet" onClick={() => open(folder.parent)}>↑ Parent folder</button></li>}
            {folder.dirs.map(d => (
              <li key={d.path}>
                <button class="quiet" onClick={() => open(d.path)}>{d.name}</button>
                {d.compose && <Badge tone="good">Compose file</Badge>}
              </li>
            ))}
            {!folder.dirs.length && <li class="muted">No folders inside.</li>}
          </ul>
        )}
        <div class="dialog-foot">
          {engines.length > 1 && (
            <label>Run with <select value={engine} onChange={e => setEngine(e.currentTarget.value)}>
              {engines.map(e => <option key={e.id} value={e.id}>{e.label}</option>)}
            </select></label>
          )}
          <span class="grow muted">{folder && path === folder.dir && !folder.compose && 'This folder has no compose file.'}</span>
          <button onClick={onClose}>Cancel</button>
          <button class="primary" disabled={busy || !path || (path === folder?.dir && !folder.compose)} onClick={() => add({ engine, dir: path })}>Add this folder</button>
        </div>
      </section>
    </Dialog>
  )
}
