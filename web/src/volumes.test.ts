import assert from 'node:assert/strict'
import { test } from 'node:test'
import { containerProblem, fromFolder, hostProblem, joinVolume, splitVolume, target, toFolder, withReadOnly } from './volumes.ts'
import { read } from './yamledit.ts'

test('splits what has two sides and puts it back unchanged', () => {
  for (const [value, host, container, options] of [
    ['./a:/b', './a', '/b', ''], ['logs:/logs:ro', 'logs', '/logs', 'ro'], ['~/x:/x:rw,z', '~/x', '/x', 'rw,z'],
    ['${DATA:-./d}:/d', '${DATA:-./d}', '/d', ''], ['./a:${T:-/t}:ro', './a', '${T:-/t}', 'ro'],
  ]) {
    const m = splitVolume(value)!
    assert.deepEqual([m.host, m.container, m.options.join()], [host, container, options])
    assert.equal(joinVolume(m), value)
  }
})

test('leaves everything else as one value', () => {
  for (const v of ['', '/anonymous', 'C:\\data:/data', './a:b', ':/b', './a:', './a:/b:', './a:/b:ro:z', '${X:-a']) assert.equal(splitVolume(v), null, v)
})

test('read-only keeps other options', () => {
  assert.deepEqual(withReadOnly(['rw', 'z'], true), ['z', 'ro'])
  assert.deepEqual(withReadOnly(['ro', 'z'], false), ['z'])
})

test('folders are written relative to the stack and read back', () => {
  const root = '/srv/blog'
  for (const [folder, value] of [['/srv/blog', './'], ['/srv/blog/a/b', './a/b'], ['/srv/blogs', '/srv/blogs'], ['/', '/'], ['/srv/blog/a$b', './a$$b'], ['/x/$$y', '/x/$$$$y']]) {
    assert.equal(fromFolder(folder, root), value)
    assert.equal(toFolder(value, root), folder)
  }
  assert.equal(toFolder('../wiki/./x/', root), '/srv/wiki/x')
  assert.equal(fromFolder('/etc', '/'), '/etc')
  for (const v of ['~/x', '${X}/y', './$X', './$$$X', 'name']) assert.equal(toFolder(v, root), null, v)
})

test('says what is wrong with a side', () => {
  assert.equal(hostProblem('./a', []), '')
  assert.equal(hostProblem('data', ['data']), '')
  assert.match(hostProblem('data', []), /start with \.\//)
  assert.match(hostProblem('./a:b', []), /colon/)
  assert.equal(hostProblem('${X:-./a}', []), '')
  assert.equal(containerProblem('/a', ['/b']), '')
  assert.match(containerProblem('/a/', ['/a']), /already/)
  assert.match(containerProblem('/a/..', []), /not \/ itself/)
  assert.match(containerProblem('a', []), /Start/)
})

test('finds the container folder of every kind of volume', () => {
  for (const [value, want] of [['./a:/b/', '/b'], ['/anon', '/anon'], ['/anon:ro', '/anon'], ['*shared', ''], ['logs', '']]) assert.equal(target(value), want)
  // How the form shows a long-form entry.
  const form = read('services:\n  w:\n    volumes:\n      - {type: bind, source: ./z, target: /opt}\n      - {type: tmpfs, target: /tmp}\n').services![0]
  assert.deepEqual(form.lists.volumes.rows.map(r => target(r.value)), ['/opt', '/tmp'])
})
