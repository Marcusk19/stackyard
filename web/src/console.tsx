import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { api, listen, type Container, type Job } from './api.ts'
import { jobText } from './ui.tsx'

export type ConsoleView = { kind: 'job'; id: number } | { kind: 'logs'; container: Container } | { kind: 'stack-logs' }

export function Console({ stackId, view, onClose }: { stackId: string; view: ConsoleView; onClose: () => void }) {
  const [text, setText] = useState('')
  const [job, setJob] = useState<Job | null>(null)
  const [ended, setEnded] = useState(false)
  const box = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  const key = view.kind === 'job' ? `job/${view.id}` : view.kind === 'logs' ? view.container.id : 'all'

  useEffect(() => {
    setText(''); setJob(null); setEnded(false)
    follow.current = true
    // Every connection replays from the start, so begin with a clean screen.
    const reset = () => setText('')
    const add = (more: string) => setText(t => (t + more.replace(/\x1b\[[0-9;?]*[a-zA-Z]/g, '')).slice(-400_000))
    if (view.kind === 'job') {
      return listen(`stacks/${stackId}/job/stream`, {
        output: (d: { job: Job; lines: string[] }, close) => {
          setJob(d.job)
          if (d.lines.length) add(d.lines.join('\n') + '\n')
          if (d.job.state !== 'running') close()
        },
      }, reset)
    }
    return listen(`stacks/${stackId}/logs${view.kind === 'logs' ? `/${view.container.id}` : ''}`, {
      log: (d: string) => add(d),
      end: (_, close) => { setEnded(true); close() },
    }, reset)
  }, [stackId, key])

  useLayoutEffect(() => { if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight }, [text])

  const words = job && jobText[job.action]
  const scope = job?.services?.length ? job.services.join(', ') : 'the whole stack'
  return (
    <section class="console" aria-label={view.kind === 'job' ? 'Job output' : 'Container logs'}>
      <header>
        <strong role="status">
          {view.kind === 'logs' && <>Logs: {view.container.name}{ended && ' (ended)'}</>}
          {view.kind === 'stack-logs' && <>Logs: all containers{ended && ' (ended)'}</>}
          {job && job.state === 'running' && `${words!.doing}: ${scope}`}
          {job && job.state === 'succeeded' && `${words!.done}: ${scope}`}
          {job && job.state === 'failed' && `Failed (${job.error}): ${scope}`}
          {job && job.state === 'canceled' && `Canceled: ${scope}`}
        </strong>
        {job?.state === 'running' && <button onClick={() => api.cancel(stackId)}>Cancel</button>}
        <button class="quiet" onClick={onClose} aria-label="Close panel">✕</button>
      </header>
      <pre ref={box} tabIndex={0} onScroll={e => {
        const b = e.currentTarget
        follow.current = b.scrollHeight - b.scrollTop - b.clientHeight < 30
      }}>{text || (view.kind !== 'job' ? (ended ? 'Nothing was logged.' : 'Waiting for log lines…') : 'Starting…')}</pre>
    </section>
  )
}
