import assert from 'node:assert/strict'
import { beforeEach, mock, test } from 'node:test'

class FakeSource {
  static CLOSED = 2
  static all: FakeSource[] = []
  static get open() { return FakeSource.all.filter(s => s.readyState !== 2) }
  url: string
  readyState = 1
  onopen?: () => void
  onerror?: () => void
  heard: Record<string, (e: { data: string }) => void> = {}
  constructor(url: string) { this.url = url; FakeSource.all.push(this) }
  addEventListener(name: string, fn: (e: { data: string }) => void) { this.heard[name] = fn }
  close() { this.readyState = 2 }
  refuse() { this.readyState = 2; this.onerror!() }
}

const server = { password: true, active: true, up: true, seen: [] as string[], headers: {} as Record<string, string>, refuse: 0 }
const page = Object.assign(new EventTarget(), { hidden: false })
Object.assign(globalThis, {
  EventSource: FakeSource,
  document: page,
  location: { origin: 'http://box.lan' },
  fetch: async (url: string, { method }: { method: string }) => {
    const path = url.replace('http://box.lan/api/', '')
    server.seen.push(`${method} ${path}`)
    if (!server.up) throw new TypeError('no connection')
    if (server.refuse) return Response.json({ error: 'no' }, { status: server.refuse, headers: server.headers })
    if (path === 'session') {
      if (method === 'GET') return Response.json({ password: server.password, active: server.active })
      server.active = method === 'POST'
      return new Response(null, { status: 204 })
    }
    return server.active ? Response.json({ path }) : Response.json({ error: 'no' }, { status: 401 })
  },
})
const { api, listen, logIn, logOut, session } = await import('./api.ts')

const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(r => setImmediate(r)) }

beforeEach(async () => {
  Object.assign(server, { password: true, active: true, up: true, refuse: 0, headers: {} })
  page.hidden = false
  await session.check()
  FakeSource.all = []
  server.seen = []
})

test('a read that meets an ended session finishes after the login', async () => {
  server.active = false
  const read = api.browse('/x')
  await settle()
  assert.equal(session.access, 'expired')
  await logIn('pw')
  assert.deepEqual(await read, { path: 'browse?dir=%2Fx' })
})

test('a write that meets an ended session fails and is never sent again', async () => {
  server.active = false
  await assert.rejects(api.run('a', 'deploy'), { status: 401, message: /session ended/ })
  await logIn('pw')
  await settle()
  assert.equal(server.seen.filter(s => s.includes('/job')).length, 1)
})

test('login problems say what happened', async () => {
  Object.assign(server, { refuse: 429, headers: { 'Retry-After': '8' } })
  await assert.rejects(logIn('x'), { status: 429, retryAfter: 8 })
  server.refuse = 401
  await assert.rejects(logIn('x'), { status: 401 })
  assert.equal(session.access, 'loggedIn', 'a wrong password says nothing about the session')
  server.up = false
  await assert.rejects(logIn('x'), { status: 0, message: /not responding/ })
})

test('streams stop when the session ends and come back after the login', async () => {
  let opened = 0
  const stop = listen('events', {}, () => { opened++ })
  FakeSource.all[0].onopen!()
  server.active = false
  FakeSource.all[0].refuse()
  await settle()
  assert.equal(session.access, 'expired')
  assert.equal(FakeSource.open.length, 0)
  await logIn('pw')
  assert.equal(FakeSource.open.length, 1)
  FakeSource.open[0].onopen!()
  assert.equal(opened, 2)
  await logOut()
  assert.equal(FakeSource.open.length, 0)
  stop()
  await logIn('pw')
  assert.equal(FakeSource.open.length, 0)
})

test('logging out follows the server on whether a password is needed', async () => {
  server.password = false
  await logOut()
  assert.equal(session.access, 'open')
  server.password = true
  await session.check()
  await logOut()
  assert.equal(session.access, 'loggedOut')
})

test('streams survive a proxy that answers for a stopped server', async () => {
  mock.timers.enable({ apis: ['setTimeout'] })
  try {
    const stop = listen('events', {})
    server.up = false
    FakeSource.all[0].refuse()
    for (let i = 0; i < 3; i++) { await settle(); mock.timers.tick(3000) }
    assert.equal(FakeSource.open.length, 0)
    server.up = true
    await settle(); mock.timers.tick(3000); await settle(); mock.timers.tick(3000)
    assert.equal(FakeSource.open.length, 1)
    stop()
  } finally { mock.timers.reset() }
})

test('a stream the server has nothing for is not asked for forever', async () => {
  mock.timers.enable({ apis: ['setTimeout'] })
  try {
    const stop = listen('stacks/a/job/stream', {})
    for (let i = 0; i < 5; i++) { FakeSource.open[0]?.refuse(); await settle(); mock.timers.tick(3000) }
    assert.equal(FakeSource.all.length, 2)
    stop()
  } finally { mock.timers.reset() }
})

test('a hidden tab lets go of its stream', () => {
  const stop = listen('events', {})
  page.hidden = true
  page.dispatchEvent(new Event('visibilitychange'))
  assert.equal(FakeSource.open.length, 0)
  page.hidden = false
  page.dispatchEvent(new Event('visibilitychange'))
  assert.equal(FakeSource.open.length, 1)
  stop()
})
