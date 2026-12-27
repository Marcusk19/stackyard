import assert from 'node:assert/strict'
import { test } from 'node:test'
import { mustLogIn, Session, type SessionState } from './session.ts'

const IN = { password: true, active: true }
const OUT = { password: true, active: false }

function answering(...answers: SessionState[]) {
  return new Session(async () => answers.length > 1 ? answers.shift()! : answers[0])
}

test('a first visit asks for the password, without calling it an expired session', async () => {
  assert.equal(await answering(OUT).check(), 'loggedOut')
})

test('a session that ends is told apart from logging out, so edits can stay', async () => {
  const s = answering(IN, OUT)
  assert.equal(await s.check(), 'loggedIn')
  assert.equal(await s.check(), 'expired')
  assert.equal(await s.check(), 'expired')
  s.leave()
  assert.equal(s.access, 'loggedOut')
  assert.equal(await s.check(), 'loggedOut')
})

test('no password means no login', async () => {
  const s = answering({ password: false, active: true })
  assert.equal(await s.check(), 'open')
  assert.equal(mustLogIn(s.access), false)
})

test('a refusal from before the login does not undo the login', async () => {
  const s = answering(IN, OUT, IN)
  await s.check()
  const sentEarly = s.changes
  await s.check()
  await s.check()
  s.refused(sentEarly)
  assert.equal(s.access, 'loggedIn')
  s.refused(s.changes)
  assert.equal(s.access, 'expired')
})

test('an answer that was on its way during logout does not log back in', async () => {
  let answer = (_: SessionState) => {}
  const s = new Session(() => new Promise(r => { answer = r }))
  const first = s.check(); answer(IN); await first
  const late = s.check()
  s.leave()
  answer(IN)
  assert.equal(await late, 'loggedOut')
})

test('waiting for a login ends once, when it happens', async () => {
  const s = answering(OUT, IN)
  await s.check()
  let resumed = 0
  const waiting = s.untilLoggedIn().then(() => { resumed++ })
  s.leave()
  await new Promise(r => setTimeout(r))
  assert.equal(resumed, 0)
  await s.check()
  await waiting
  assert.equal(resumed, 1)
})
