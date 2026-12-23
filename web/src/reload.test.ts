import assert from 'node:assert/strict'
import { test } from 'node:test'
import { serial } from './reload.ts'

test('constant updates cannot starve a slow load', async () => {
  let running = 0, runs = 0
  const reload = serial(async () => {
    assert.equal(++running, 1, 'loads must not overlap')
    await new Promise(r => setTimeout(r, 5))
    running--; runs++
  })
  const all = Array.from({ length: 50 }, () => reload())
  await Promise.all(all)
  assert.equal(runs, 2, 'one run, then one more for everything that arrived meanwhile')
  await reload()
  assert.equal(runs, 3)
})
