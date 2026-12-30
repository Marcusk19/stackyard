import { useState } from 'preact/hooks'
import { api, type EngineImages, type Image, type ImageUsage } from './api.ts'
import { count, formatSize, hasDate } from './images.ts'
import { useReload } from './reload.ts'
import { ago, Badge, Dialog, Notice } from './ui.tsx'

/** Measuring is slow, so this loads when opened and on request, never on container events. */
export function ImagesPage() {
  const [engines, setEngines] = useState<EngineImages[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(true)
  const [asking, setAsking] = useState<EngineImages | null>(null)
  const [removing, setRemoving] = useState('')
  const [done, setDone] = useState('')
  const load = useReload(async () => {
    setBusy(true)
    try { setEngines(await api.images()); setError('') } catch (e) { setError((e as Error).message) }
    setBusy(false)
  }, 0)

  const remove = async (e: EngineImages) => {
    setAsking(null); setRemoving(e.engine); setDone(''); setError('')
    try {
      const { removed, freed, usage } = await api.pruneImages(e.engine, unused(e.usage!).map(i => i.id))
      setEngines(all => all!.map(o => o.engine === e.engine ? { ...o, usage } : o))
      setDone(`Removed ${count(removed, 'image')} and freed ${formatSize(freed)}.`)
    } catch (err) {
      await load()
      setError((err as Error).message)
    }
    setRemoving('')
  }

  return (
    <>
      <header class="page-head">
        <h1 class="grow">Images</h1>
        <button disabled={busy || !!removing} onClick={load}>{busy && engines ? 'Measuring…' : 'Refresh'}</button>
      </header>
      {error && <Notice onClose={() => setError('')}>{error}</Notice>}
      {done && <Notice tone="good" onClose={() => setDone('')}>{done}</Notice>}
      {!engines && busy && <p class="muted" role="status">Measuring images. This can take a while.</p>}
      {engines?.length === 0 && <Notice>No container engine was found.</Notice>}
      {engines?.map(e => (
        <section key={e.engine} class="images" aria-label={`${e.label} images`}>
          {engines.length > 1 && <h2>{e.label}</h2>}
          {e.error && <Notice>{e.error}</Notice>}
          {e.usage && (
            <>
              <div class="totals">
                <dl>
                  <div><dt>On disk</dt><dd>{formatSize(e.usage.total)}</dd></div>
                  <div><dt>Not used by any container</dt><dd>{e.usage.unused > 0 && 'up to '}{formatSize(e.usage.unused)}</dd></div>
                  <div><dt>Images</dt><dd>{e.usage.images.length}</dd></div>
                </dl>
                <button disabled={busy || !!removing || !unused(e.usage).length} onClick={() => setAsking(e)}>{removing === e.engine ? 'Removing…' : 'Remove unused images…'}</button>
              </div>
              {e.usage.images.length > 0 && <ImageTable images={e.usage.images} />}
            </>
          )}
        </section>
      ))}
      {asking && <RemoveImages usage={asking.usage!} onClose={() => setAsking(null)} onRemove={() => remove(asking)} />}
    </>
  )
}

const unused = (u: ImageUsage) => u.images.filter(i => !i.containers)

function RemoveImages({ usage, onClose, onRemove }: { usage: ImageUsage; onClose: () => void; onRemove: () => void }) {
  const images = unused(usage)
  const local = images.filter(i => i.origin === 'local').length
  const unknown = images.filter(i => i.origin === 'unknown').length
  return (
    <Dialog title={`Remove ${count(images.length, 'unused image')}?`} onClose={onClose}>
      <p>This frees up to {formatSize(usage.unused)}. Images that a container uses stay, even if the container is stopped. An image you need again later is downloaded again.</p>
      {local + unknown > 0 && (
        <Notice tone="warn">
          {local > 0 && <p>{count(local, 'image')} marked <strong>Only here</strong> {local === 1 ? 'was' : 'were'} built or loaded on this machine. {local === 1 ? 'It' : 'They'} cannot be downloaded again, unless you pushed {local === 1 ? 'it' : 'them'} somewhere.</p>}
          {unknown > 0 && <p>{count(unknown, 'image')} marked <strong>Maybe only here</strong>: the engine does not say if {unknown === 1 ? 'it' : 'they'} can be downloaded again.</p>}
        </Notice>
      )}
      <ul class="going" tabIndex={0} aria-label="Images to remove">
        {images.map(i => (
          <li key={i.id}>
            <div class="grow"><ImageName image={i} /></div>
            {i.origin === 'local' && <Badge tone="warn">Only here</Badge>}
            {i.origin === 'unknown' && <Badge tone="idle">Maybe only here</Badge>}
            <span class="num nowrap">{formatSize(i.size)}</span>
          </li>
        ))}
      </ul>
      <div class="dialog-foot"><span class="grow" /><button autofocus onClick={onClose}>Cancel</button>
        <button class="danger" onClick={onRemove}>Remove {count(images.length, 'image')}</button></div>
    </Dialog>
  )
}

function ImageTable({ images }: { images: Image[] }) {
  return (
    <>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Image</th><th>Size</th><th>Containers</th><th>Created</th></tr></thead>
          <tbody>
            {images.map(i => (
              <tr key={i.id}>
                <td><ImageName image={i} /></td>
                <td class="num nowrap">{formatSize(i.size)}</td>
                <td>{i.containers ? <Badge tone="good" title={`Used by ${count(i.containers, 'container')}, running or stopped`}>In use</Badge> : <Badge tone="idle">Not used</Badge>}</td>
                <td class="num nowrap">{hasDate(i.created) ? `${ago(i.created)} ago` : '–'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p class="muted">Images can share layers. The total counts those once, so the sizes in the list can add up to more.</p>
    </>
  )
}

function ImageName({ image }: { image: Image }) {
  return (
    <>
      {image.names.map(n => <div key={n} class="image-name">{n}</div>)}
      {!image.names.length && <div class="muted">Untagged</div>}
      <div class="path">{image.id.slice(0, 12)}</div>
    </>
  )
}
