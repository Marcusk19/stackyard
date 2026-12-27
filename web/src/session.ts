export type Access = 'unknown' | 'open' | 'loggedIn' | 'expired' | 'loggedOut'

export interface SessionState { password: boolean; active: boolean }

export const mustLogIn = (a: Access) => a === 'expired' || a === 'loggedOut'

export class Session {
  access: Access = 'unknown'
  changes = 0
  #listeners = new Set<() => void>()
  #ask: () => Promise<SessionState>

  constructor(ask: () => Promise<SessionState>) { this.#ask = ask }

  #become(access: Access) {
    if (access === this.access) return
    this.access = access
    this.changes++
    for (const tell of [...this.#listeners]) tell()
  }

  onChange(tell: () => void): () => void {
    this.#listeners.add(tell)
    return () => { this.#listeners.delete(tell) }
  }

  async check(): Promise<Access> {
    const asked = this.changes
    const { password, active } = await this.#ask()
    if (asked !== this.changes) return this.access
    if (active) this.#become(password ? 'loggedIn' : 'open')
    else this.#lose()
    return this.access
  }

  #lose() { this.#become(this.access === 'loggedIn' || this.access === 'open' || this.access === 'expired' ? 'expired' : 'loggedOut') }

  refused(changesWhenSent: number) { if (changesWhenSent === this.changes) this.#lose() }

  async leave() {
    const { password } = await this.#ask().catch(() => ({ password: true }))
    this.#become(password ? 'loggedOut' : 'open')
  }

  async untilLoggedIn(): Promise<void> {
    if (!mustLogIn(this.access)) return
    await new Promise<void>(resolve => {
      const stop = this.onChange(() => { if (!mustLogIn(this.access)) { stop(); resolve() } })
    })
  }
}
