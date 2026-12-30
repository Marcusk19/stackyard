import { useState } from 'preact/hooks'
import { api, type EngineImages, type Image } from './api.ts'
import { count, formatSize, hasDate } from './images.ts'
import { useReload } from './reload.ts'
import { ago, Badge, Notice } from './ui.tsx'

/** Measuring is slow, so this loads when opened and on request, never on container events. */
export function ImagesPage() {
  const [engines, setEngines] = useState<EngineImages[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(true)
  const load = useReload(async () => {
    setBusy(true)
    try { setEngines(await api.images()); setError('') } catch (e) { setError((e as Error).message) }
    setBusy(false)
  }, 0)

  return (
    <>
      <header class="page-head">
        <h1 class="grow">Images</h1>
        <button disabled={busy} onClick={load}>{busy && engines ? 'Measuring…' : 'Refresh'}</button>
      </header>
      {error && <Notice>{error}</Notice>}
      {!engines && busy && <p class="muted" role="status">Measuring images. This can take a while.</p>}
      {engines?.length === 0 && <Notice>No container engine was found.</Notice>}
      {engines?.map(e => (
        <section key={e.engine} class="images" aria-label={`${e.label} images`}>
          {engines.length > 1 && <h2>{e.label}</h2>}
          {e.error && <Notice>{e.error}</Notice>}
          {e.usage && (
            <>
              <dl class="totals">
                <div><dt>On disk</dt><dd>{formatSize(e.usage.total)}</dd></div>
                <div><dt>Not used by any container</dt><dd>{e.usage.unused > 0 && 'up to '}{formatSize(e.usage.unused)}</dd></div>
                <div><dt>Images</dt><dd>{e.usage.images.length}</dd></div>
              </dl>
              {e.usage.images.length > 0 && <ImageTable images={e.usage.images} />}
            </>
          )}
        </section>
      ))}
    </>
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
