import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { api, listen, type Container, type Job } from './api.ts'
import { progressOf } from './progress.ts'
import { jobText } from './ui.tsx'

/** With `log`, a job that shows a progress bar starts with its log open. */
export type ConsoleView = { kind: 'job'; id: number; log?: boolean } | { kind: 'logs'; container: Container }

export function Console({ stackId, view, onClose }: { stackId: string; view: ConsoleView; onClose: () => void }) {
  const [text, setText] = useState('')
  const [job, setJob] = useState<Job | null>(null)
  const [ended, setEnded] = useState(false)
  const [showLog, setShowLog] = useState(false)
  const box = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  const key = view.kind === 'job' ? `job/${view.id}` : view.container.id

  useEffect(() => {
    setText(''); setJob(null); setEnded(false); setShowLog(false)
    follow.current = true
    // Every connection replays from the start, so begin with a clean screen.
    const reset = () => setText('')
    const add = (more: string) => setText(t => (t + more.replace(/\x1b\[[0-9;?]*[a-zA-Z]/g, '')).slice(-400_000))
    if (view.kind === 'job') {
      return listen(`stacks/${stackId}/job/stream`, {
        output: (d: { job: Job; lines: string[] }, close) => {
          setJob(d.job)
          if (d.lines.length) add(d.lines.join('\n') + '\n')
          if (d.job.state === 'failed') setShowLog(true)
          if (d.job.state !== 'running') close()
        },
      }, reset)
    }
    return listen(`stacks/${stackId}/logs/${view.container.id}`, {
      log: (d: string) => add(d),
      end: (_, close) => { setEnded(true); close() },
    }, reset)
  }, [stackId, key])

  useEffect(() => { if (view.kind === 'job' && view.log) setShowLog(true) }, [view])

  const progress = job && progressOf(job)
  const hidden = view.kind === 'job' && (!job || !!progress && !showLog)
  useLayoutEffect(() => { if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight }, [text, hidden])

  const words = job && jobText[job.action]
  const scope = job?.services?.length ? job.services.join(', ') : 'the whole stack'
  return (
    <section class="console" aria-label={view.kind === 'job' ? 'Job output' : 'Container logs'}>
      <header>
        <strong role="status">
          {view.kind === 'logs' && <>Logs: {view.container.name}{ended && ' (ended)'}</>}
          {job && job.state === 'running' && `${words!.doing}: ${scope}`}
          {job && job.state === 'succeeded' && `${words!.done}: ${scope}`}
          {job && job.state === 'failed' && `Failed (${job.error}): ${scope}`}
          {job && job.state === 'canceled' && `Canceled: ${scope}`}
        </strong>
        {job?.state === 'running' && <button onClick={() => api.cancel(stackId)}>Cancel</button>}
        <button class="quiet" onClick={onClose} aria-label="Close panel">✕</button>
      </header>
      {progress && (
        <div class={`progress ${job.state}`}>
          <span>{progress.text}</span>
          <span class="muted num">{job.state === 'running' && progress.value !== undefined && `${progress.value}%`}</span>
          <button onClick={() => { follow.current = true; setShowLog(!showLog) }}>{showLog ? 'Hide log' : 'Show log'}</button>
          <div class="bar" role="progressbar" aria-label={words!.doing} aria-valuemin={0} aria-valuemax={100} aria-valuenow={progress.value} aria-valuetext={progress.text}>
            <div style={{ width: progress.value === undefined ? undefined : `${progress.value}%` }} />
          </div>
        </div>
      )}
      <pre ref={box} hidden={hidden} tabIndex={0} onScroll={e => {
        const b = e.currentTarget
        follow.current = b.scrollHeight - b.scrollTop - b.clientHeight < 30
      }}>{text || (view.kind === 'logs' ? (ended ? 'This container wrote no logs.' : 'Waiting for log lines…') : 'Starting…')}</pre>
    </section>
  )
}
