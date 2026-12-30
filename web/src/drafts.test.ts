import assert from 'node:assert/strict'
import { test } from 'node:test'
import { anyUnsaved, holdUnsaved, merge, saveOrder, toDisk } from './drafts.ts'

const file = (content: string, revision: string, name = 'compose.yaml') => ({ name, content, revision })

test('a clean file follows the disk', () => {
  const d = merge(merge({}, [file('a', '1')]), [file('b', '2')])
  assert.equal(d['compose.yaml'].text, 'b')
  assert.equal(d['compose.yaml'].revision, '2')
})

test('unsaved edits survive a disk change and are marked stale', () => {
  let d = merge({}, [file('a', '1')])
  d = { 'compose.yaml': { ...d['compose.yaml'], text: 'mine' } }
  d = merge(d, [file('theirs', '2')])
  assert.equal(d['compose.yaml'].text, 'mine')
  assert.equal(d['compose.yaml'].stale, true)
  assert.equal(d['compose.yaml'].revision, '1', 'saving must still hit the conflict check')
})

test('unsaved edits survive the file being deleted', () => {
  let d = merge({}, [file('a', '1')])
  d = merge({ 'compose.yaml': { ...d['compose.yaml'], text: 'mine' } }, [])
  assert.equal(d['compose.yaml'].text, 'mine')
})

test('windows line endings come back on save', () => {
  const d = merge({}, [file('a\r\nb\r\n', '1')])['compose.yaml']
  assert.equal(d.text, 'a\nb\n')
  assert.equal(toDisk({ ...d, text: 'a\nc\n' }).content, 'a\r\nc\r\n')
})

test('.env is saved first', () => {
  const d = merge({}, [file('a', '1'), file('b', '1', '.env')])
  for (const k in d) d[k] = { ...d[k], text: 'x' }
  assert.deepEqual(saveOrder(d).map(f => f.name), ['.env', 'compose.yaml'])
})

test('text typed outside the drafts counts as unsaved until it is let go', () => {
  const clean = merge({}, [file('a', '1')])
  assert.equal(anyUnsaved({ s: clean }), false)
  assert.equal(anyUnsaved({ s: { 'compose.yaml': { ...clean['compose.yaml'], text: 'mine' } } }), true)
  const letGo = holdUnsaved()
  assert.equal(anyUnsaved({ s: clean }), true)
  letGo()
  assert.equal(anyUnsaved({ s: clean }), false)
})
