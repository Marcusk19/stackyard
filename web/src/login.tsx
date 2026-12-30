import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { ApiError, logIn, session } from './api.ts'

function useSecondsUntil(time: number): number {
  const [, tick] = useState(0)
  const left = () => Math.max(0, Math.ceil((time - Date.now()) / 1000))
  useEffect(() => {
    if (!left()) return
    const timer = setInterval(() => { tick(n => n + 1); if (!left()) clearInterval(timer) }, 250)
    return () => clearInterval(timer)
  }, [time])
  return left()
}

export function Login({ expired }: { expired: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const password = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)
  const [waitUntil, setWaitUntil] = useState(0)
  const wait = useSecondsUntil(waitUntil)

  useLayoutEffect(() => {
    const cover = dialog.current!
    cover.showModal()
    const noticeLoginElsewhere = () => { session.check().catch(() => {}) }
    window.addEventListener('focus', noticeLoginElsewhere)
    return () => { window.removeEventListener('focus', noticeLoginElsewhere); cover.close() }
  }, [])

  const submit = async (e: Event) => {
    e.preventDefault()
    if (busy || wait) return
    setBusy(true); setError(null)
    try {
      await logIn(password.current!.value)
    } catch (e) {
      const failure = e as ApiError
      setError(failure)
      if (failure.status === 429) setWaitUntil(Date.now() + failure.retryAfter * 1000)
      if (failure.status === 401) { password.current?.focus(); password.current?.select() }
    } finally { setBusy(false) }
  }

  const message = wait ? 'Too many wrong passwords. Wait a moment, then try again.' : error?.status === 429 ? '' : error?.message
  return (
    <dialog class="login" ref={dialog} aria-labelledby="login-title" onCancel={e => e.preventDefault()} onClose={() => dialog.current?.showModal()}>
      <form method="post" onSubmit={submit}>
        <span class="brand">Stackyard</span>
        <h1 id="login-title">Log in</h1>
        {expired && <p class="muted">Your session ended. Log in to carry on. Any unsaved edits are still here.</p>}
        <input hidden readOnly name="username" autocomplete="username" value="stackyard" />
        <label for="password">Password</label>
        <input ref={password} id="password" name="password" type="password" autocomplete="current-password" required autofocus
          aria-invalid={error?.status === 401} aria-describedby="login-message" />
        <p id="login-message" class="error" role="alert">{message}</p>
        <button class="primary" type="submit" disabled={busy || wait > 0}>{wait ? `Wait ${wait} s` : 'Log in'}</button>
      </form>
    </dialog>
  )
}
