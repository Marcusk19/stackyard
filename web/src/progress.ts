import type { Job } from './api.ts'

/** What the bar of a pull or redeploy says. Without a value there is nothing to measure yet. */
export function progressOf(job: Job): { text: string; value?: number } | null {
  const p = job.progress
  if (!p) return null
  const pulling = p.phase === 'pull'
  switch (job.state) {
    case 'running':
      return { text: !pulling ? 'Updating containers' : p.total ? `Pulling images, ${p.done} of ${p.total} done` : 'Pulling images', value: p.percent }
    case 'succeeded':
      return { text: !p.total ? 'Finished' : `Finished. ${p.total === 1 ? '1 image is' : `${p.total} images are`} up to date.`, value: 100 }
    default: {
      const how = job.state === 'failed' ? 'Failed' : 'Canceled'
      return { text: pulling ? `${how} while pulling images. No container was changed.` : `${how} while updating containers.`, value: p.percent ?? 0 }
    }
  }
}
