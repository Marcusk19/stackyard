import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { JobState, Progress } from './api.ts'
import { progressOf } from './progress.ts'

const at = (state: JobState, progress?: Progress) => progressOf({ id: 1, action: 'redeploy', services: null, state, started: '', progress })

test('says what a pull and redeploy is doing', () => {
  assert.deepEqual(at('running', { phase: 'pull', done: 0, total: 0 }), { text: 'Pulling images', value: undefined })
  assert.deepEqual(at('running', { phase: 'pull', done: 1, total: 3, percent: 42 }), { text: 'Pulling images, 1 of 3 done', value: 42 })
  assert.deepEqual(at('running', { phase: 'update', done: 3, total: 3, percent: 90 }), { text: 'Updating containers', value: 90 })
})

test('says how it ended', () => {
  assert.deepEqual(at('succeeded', { phase: 'update', done: 3, total: 3, percent: 100 }), { text: 'Finished. 3 images are up to date.', value: 100 })
  assert.deepEqual(at('succeeded', { phase: 'pull', done: 1, total: 1, percent: 100 }), { text: 'Finished. 1 image is up to date.', value: 100 })
  assert.deepEqual(at('succeeded', { phase: 'pull', done: 0, total: 0, percent: 100 }), { text: 'Finished', value: 100 })
  assert.deepEqual(at('failed', { phase: 'pull', done: 0, total: 2 }), { text: 'Failed while pulling images. No container was changed.', value: 0 })
  assert.deepEqual(at('canceled', { phase: 'update', done: 2, total: 2, percent: 90 }), { text: 'Canceled while updating containers.', value: 90 })
})

test('leaves other actions alone', () => assert.equal(at('running'), null))
