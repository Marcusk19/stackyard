import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Service } from './api.ts'
import { checks, outdated } from './updates.ts'

const service = (name: string, update: Service['update']) => ({ name, update }) as Service

test('a failed or missing check never counts as checked', () => {
  const services = [service('built', null), service('new', { state: '' }), service('web', { state: 'unknown', reason: 'x.io did not answer', checked: '2026-01-01T00:00:00Z' })]
  assert.deepEqual(checks(services), { since: '', failed: ['Could not check web for a newer image: x.io did not answer.'] })
  assert.equal(outdated(services), false)
})

test('the oldest answer counts, and services with the same problem share a line', () => {
  const services = [
    service('a', { state: 'current', checked: '2026-01-01T12:00:00+02:00' }), service('b', { state: 'available', checked: '2026-01-01T11:00:00Z' }),
    service('c', { state: 'unknown', reason: 'no' }), service('d', { state: 'unknown', reason: 'no' }), service('e', { state: 'unknown', reason: 'busy' }),
  ]
  assert.deepEqual(checks(services), {
    since: '2026-01-01T12:00:00+02:00',
    failed: ['Could not check c, d for a newer image: no.', 'Could not check e for a newer image: busy.'],
  })
  assert.equal(outdated(services), true)
})
