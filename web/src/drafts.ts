import type { DiskFile } from './api.ts'

/** Unsaved text of one file. Text always uses \n; the file's own line ending returns on save. */
export interface Draft { name: string; text: string; base: string; revision: string; crlf: boolean; stale: boolean; problem: string }

export type Drafts = Record<string, Draft>

const fromDisk = (f: DiskFile): Draft => {
  const text = f.content.replaceAll('\r\n', '\n')
  return { name: f.name, text, base: text, revision: f.revision, crlf: f.content.includes('\r\n'), stale: false, problem: f.problem ?? '' }
}

export const dirty = (d: Draft) => d.text !== d.base

const elsewhere = new Set<object>()

/** Counts text typed outside the drafts, such as a new volume not added yet, as unsaved until the returned function runs. */
export function holdUnsaved(): () => void {
  const mark = {}
  elsewhere.add(mark)
  return () => { elsewhere.delete(mark) }
}

export const anyUnsaved = (stacks: Record<string, Drafts>) => elsewhere.size > 0 || Object.values(stacks).some(d => Object.values(d).some(dirty))

/** Takes new disk content in, without touching files that have unsaved edits. */
export function merge(drafts: Drafts, files: DiskFile[]): Drafts {
  const next: Drafts = {}
  for (const f of files) {
    const mine = drafts[f.name]
    const disk = fromDisk(f)
    // Unreadable right now says nothing about what is on disk, so keep the edits.
    if (mine && dirty(mine) && f.problem) next[f.name] = { ...mine, stale: true }
    else if (!mine || !dirty(mine) || mine.text === disk.text) next[f.name] = disk
    else next[f.name] = { ...mine, stale: mine.revision !== f.revision }
  }
  // A file that vanished from disk keeps its unsaved edits.
  for (const [name, d] of Object.entries(drafts)) {
    if (!(name in next) && dirty(d)) next[name] = { ...d, stale: true }
  }
  return next
}

export const toDisk = (d: Draft): DiskFile => ({
  name: d.name,
  content: d.crlf ? d.text.replaceAll('\n', '\r\n') : d.text,
  revision: d.revision,
})

/** .env first, because compose files may need its values to be valid. */
export const saveOrder = (drafts: Drafts): Draft[] =>
  Object.values(drafts).filter(dirty).sort((a, b) => Number(b.name === '.env') - Number(a.name === '.env'))
