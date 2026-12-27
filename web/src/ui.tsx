import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import type { Container, Stack, Status } from './api.ts'

export const statusText: Record<Status, string> = {
  running: 'Running', partial: 'Partly running', stopped: 'Stopped', down: 'Not deployed', invalid: 'Config error', outside: 'Not allowed', clash: 'Name in use', unknown: 'Engine unreachable',
}

export function Badge({ tone, children, title }: { tone: string; children: ComponentChildren; title?: string }) {
  return <span class={`badge ${tone}`} title={title}>{children}</span>
}

const tones: Record<Status, string> = { running: 'good', partial: 'warn', stopped: 'idle', down: 'idle', invalid: 'bad', outside: 'bad', clash: 'bad', unknown: 'bad' }

export function StackStatus({ stack }: { stack: Stack }) {
  if (stack.job?.state === 'running') return <Badge tone="busy">{jobText[stack.job.action].doing}</Badge>
  const count = stack.status === 'partial' ? ` ${stack.running} of ${stack.total}` : ''
  return <Badge tone={tones[stack.status]}>{statusText[stack.status]}{count}</Badge>
}

export function ContainerState({ c }: { c: Container }) {
  if (c.state === 'running') {
    if (c.health === 'unhealthy') return <Badge tone="bad">Unhealthy</Badge>
    if (c.health === 'starting') return <Badge tone="warn">Starting</Badge>
    return <Badge tone="good">{c.health === 'healthy' ? 'Healthy' : 'Running'}</Badge>
  }
  if (c.state === 'restarting') return <Badge tone="bad">Restarting</Badge>
  if (c.state === 'exited' || c.state === 'dead') return <Badge tone={c.exitCode ? 'bad' : 'idle'}>Exited, code {c.exitCode}</Badge>
  return <Badge tone="idle">{c.state[0]?.toUpperCase() + c.state.slice(1)}</Badge>
}

export const jobText: Record<string, { doing: string; done: string }> = {
  deploy: { doing: 'Deploying', done: 'Deployed' },
  pull: { doing: 'Pulling images', done: 'Images pulled' },
  redeploy: { doing: 'Pulling and redeploying', done: 'Redeployed' },
  restart: { doing: 'Restarting', done: 'Restarted' },
  stop: { doing: 'Stopping', done: 'Stopped' },
  down: { doing: 'Taking down', done: 'Taken down' },
  cleanup: { doing: 'Removing leftovers', done: 'Leftovers removed' },
}

export function ago(iso: string): string {
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000)
  for (const [unit, size] of [['d', 86400], ['h', 3600], ['min', 60]] as const) if (s >= size) return `${Math.floor(s / size)} ${unit}`
  return `${Math.floor(s)} s`
}

export function Notice({ tone = 'bad', children, onClose }: { tone?: string; children: ComponentChildren; onClose?: () => void }) {
  return (
    <div class={`notice ${tone}`} role={tone === 'bad' ? 'alert' : 'status'}>
      <div>{children}</div>
      {onClose && <button class="quiet" onClick={onClose} aria-label="Dismiss">✕</button>}
    </div>
  )
}

export function Dialog({ title, children, onClose }: { title: string; children: ComponentChildren; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => { ref.current!.showModal() }, [])
  return (
    <dialog ref={ref} onClose={onClose} onClick={e => { if (e.target === ref.current) onClose() }} aria-label={title}>
      <div class="dialog-body">
        <h2>{title}</h2>
        {children}
      </div>
    </dialog>
  )
}

export function Menu({ label, children }: { label: string; children: ComponentChildren }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const away = (e: Event) => { if (!ref.current!.contains(e.target as Node)) setOpen(false) }
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('pointerdown', away)
    document.addEventListener('keydown', esc)
    return () => { document.removeEventListener('pointerdown', away); document.removeEventListener('keydown', esc) }
  }, [open])
  return (
    <div class="menu" ref={ref}>
      <button aria-expanded={open} onClick={() => setOpen(!open)}>{label} <span aria-hidden="true">▾</span></button>
      {open && <div class="menu-items" onClick={() => setOpen(false)}>{children}</div>}
    </div>
  )
}

/** A text box that keeps what is being typed until it can be applied. With `restore`, leaving it on a refused value puts the old one back. */
export function Field({ value, label, onValue, allowEmpty, placeholder, clearOnBlur, restore }: {
  value: string; label: string; onValue: (v: string) => string; allowEmpty?: boolean; placeholder?: string; clearOnBlur?: boolean; restore?: boolean
}) {
  const [text, setText] = useState(value)
  const [error, setError] = useState('')
  const focused = useRef(false)
  const before = useRef(value) // while deleting, half-deleted text has already been applied
  useEffect(() => { if (!focused.current) { setText(value); setError('') } }, [value])
  return (
    <span class="field">
      <input
        value={text} aria-label={label} placeholder={placeholder} aria-invalid={!!error} spellcheck={false} autocapitalize="off" autocomplete="off"
        onFocus={() => { focused.current = true; before.current = value }}
        onInput={e => {
          const next = e.currentTarget.value
          setText(next)
          if (next !== '' || allowEmpty) setError(onValue(next))
        }}
        onBlur={() => {
          focused.current = false
          if (text === '' && clearOnBlur && value !== '') {
            const refused = onValue('')
            setError(refused)
            if (refused) { setText(before.current); onValue(before.current) }
          }
          else if (text === '' && !allowEmpty) { setText(before.current); setError(value === before.current ? '' : onValue(before.current)) }
          else if (error && restore) { setText(before.current); if (value !== before.current) onValue(before.current) }
          else if (!error) setText(value)
        }}
      />
      {error && <small class="error">{error}</small>}
    </span>
  )
}
