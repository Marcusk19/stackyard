import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parse } from 'yaml'
import { addRow, declareStorage, EditError, read, removeRow, setRow, setScalar } from './yamledit.ts'

const FILE = `# My stack
name: shop

x-env: &shared
  TZ: UTC

services:
  # The front door
  web:
    image: nginx:1.25   # pinned on purpose
    restart: "no"
    ports:
      - "8080:80"   # public
      # admin port
      - 9000:9000

    environment:
      # who we are
      NAME: 'shop'
      PORT: 8080
      FROM_HOST:
      URL: http://\${HOST}/x

  db:
    image: postgres:16
    command: >
      postgres
      -c fsync=off
    environment:
      - A=1
      - B=x=y
      - HOSTVAR
    volumes: ["./data:/data", "logs:/logs"]
    ports:
      - target: 5432
        published: 5432

  worker:
    environment: *shared
  empty:
volumes:
  logs:
`

/** Lines that differ, as [removed, added]. */
function diff(a: string, b: string) {
  const [x, y] = [a.split('\n'), b.split('\n')]
  let i = 0
  while (i < x.length && x[i] === y[i]) i++
  let j = 0
  while (j < x.length - i && j < y.length - i && x[x.length - 1 - j] === y[y.length - 1 - j]) j++
  return [x.slice(i, x.length - j), y.slice(i, y.length - j)]
}

const service = (text: string, name: string) => read(text).services!.find(s => s.name === name)!

test('reads what the form shows', () => {
  const web = service(FILE, 'web')
  assert.equal(web.scalars.image.value, 'nginx:1.25')
  assert.equal(web.scalars.restart.value, 'no')
  assert.deepEqual(web.lists.ports.rows.map(r => r.value), ['8080:80', '9000:9000'])
  assert.deepEqual(web.lists.environment.rows.map(r => [r.key, r.value, r.inherit]), [
    ['NAME', 'shop', false], ['PORT', '8080', false], ['FROM_HOST', '', true], ['URL', 'http://${HOST}/x', false]])
  const db = service(FILE, 'db')
  assert.equal(db.scalars.command.locked, true)
  assert.deepEqual(db.lists.environment.rows.map(r => [r.key, r.value, r.inherit]), [['A', '1', false], ['B', 'x=y', false], ['HOSTVAR', '', true]])
  assert.deepEqual(db.lists.ports.rows, [{ key: '', value: '5432:5432', locked: true, inherit: false }])
})

test('an image change keeps the comment beside it', () => {
  assert.deepEqual(diff(FILE, setScalar(FILE, 'web', 'image', 'nginx:1.27')),
    [['    image: nginx:1.25   # pinned on purpose'], ['    image: nginx:1.27   # pinned on purpose']])
})

test('quotes values that YAML would read as something else', () => {
  assert.match(setScalar(FILE, 'db', 'restart', 'no'), /restart: "no"/)
  assert.match(setRow(FILE, 'web', 'environment', 3, { key: 'URL', value: 'yes' }), /URL: "yes"/)
  assert.match(setRow(FILE, 'web', 'environment', 3, { key: 'URL', value: 'a # b' }), /URL: "a # b"/)
  assert.match(setRow(FILE, 'web', 'environment', 0, { key: 'NAME', value: "it's" }), /NAME: 'it''s'/)
  assert.match(addRow(FILE, 'web', 'ports', { key: '', value: '22:22' }), /- "22:22"/)
})

test('list rows can be changed, added and removed', () => {
  assert.deepEqual(diff(FILE, setRow(FILE, 'web', 'ports', 0, { key: '', value: '80:80' })),
    [['      - "8080:80"   # public'], ['      - "80:80"   # public']])
  assert.deepEqual(diff(FILE, addRow(FILE, 'web', 'ports', { key: '', value: '443:443' })), [[], ['      - "443:443"']])
  assert.deepEqual(diff(FILE, removeRow(FILE, 'web', 'ports', 1)), [['      - 9000:9000'], []])
  assert.deepEqual(diff(FILE, setRow(FILE, 'db', 'environment', 1, { key: 'B', value: '2' })), [['      - B=x=y'], ['      - B=2']])
})

test('flow lists stay on one line', () => {
  assert.match(addRow(FILE, 'db', 'volumes', { key: '', value: './x:/x' }), /volumes: \["\.\/data:\/data", "logs:\/logs", \.\/x:\/x\]/)
  assert.match(removeRow(FILE, 'db', 'volumes', 0), /volumes: \["logs:\/logs"\]/)
})

test('map entries can be renamed, filled in, added and removed', () => {
  assert.deepEqual(diff(FILE, setRow(FILE, 'web', 'environment', 1, { key: 'HTTP_PORT', value: '8080' })),
    [['      PORT: 8080'], ['      HTTP_PORT: 8080']])
  assert.deepEqual(diff(FILE, setRow(FILE, 'web', 'environment', 2, { key: 'FROM_HOST', value: 'v' })),
    [['      FROM_HOST:'], ['      FROM_HOST: v']])
  assert.deepEqual(diff(FILE, addRow(FILE, 'web', 'environment', { key: 'NEW', value: '' })), [[], ['      NEW: ""']])
  assert.throws(() => addRow(FILE, 'web', 'environment', { key: 'PORT', value: '1' }), /already set/)
  assert.throws(() => setRow(FILE, 'web', 'environment', 0, { key: 'PORT', value: 'shop' }), /already set/)
})

test('removing the last row removes the key', () => {
  const text = 'services:\n  a:\n    image: x\n    ports:\n      - "1:1"\n'
  assert.equal(removeRow(text, 'a', 'ports', 0), 'services:\n  a:\n    image: x\n')
})

test('adds keys that were not there', () => {
  assert.deepEqual(parse(addRow(FILE, 'empty', 'environment', { key: 'K', value: 'v' })).services.empty, { environment: { K: 'v' } })
  assert.deepEqual(parse(setScalar(FILE, 'empty', 'image', 'x')).services.empty, { image: 'x' })
  assert.equal(addRow('services:\n  a:\n    image: x', 'a', 'ports', { key: '', value: '1:1' }), 'services:\n  a:\n    image: x\n    ports:\n      - "1:1"')
  assert.equal(addRow('services:\n  a:\n    ports:\n    image: x\n', 'a', 'ports', { key: '', value: '1:1' }), 'services:\n  a:\n    ports:\n      - "1:1"\n    image: x\n')
  assert.equal(setScalar('services: {a: {image: x}}', 'a', 'restart', 'always'), 'services: {a: {image: x, restart: always}}')
})

test('refuses edits that would leak into other services', () => {
  const anchored = 'services:\n  a:\n    image: x\n    environment: &e\n      K: v\n  b:\n    image: x\n    environment: *e\n'
  assert.throws(() => setRow(anchored, 'a', 'environment', 0, { key: 'K', value: 'w' }), EditError)
  assert.throws(() => addRow(FILE, 'worker', 'environment', { key: 'K', value: 'w' }), EditError)
  const whole = 'services:\n  a: &a\n    image: x\n  b: *a\n'
  assert.throws(() => setScalar(whole, 'a', 'image', 'y'), EditError)
  assert.throws(() => setScalar(whole, 'b', 'image', 'y'), EditError)
})

test('merge keys stay intact when a service overrides them', () => {
  assert.equal(service('x-base: &base\n  restart: always\nservices:\n  a:\n    <<: *base\n', 'a').scalars.restart.shared, 'always')
  const text = 'x-base: &base\n  restart: always\nservices:\n  a:\n    <<: *base\n    image: x\n'
  const next = setScalar(text, 'a', 'restart', 'unless-stopped')
  assert.deepEqual(diff(text, next), [[], ['    restart: unless-stopped']])
})

test('reports broken YAML instead of guessing', () => {
  assert.equal(read('services: [').services, null)
  assert.throws(() => setScalar('services: [', 'a', 'image', 'x'), EditError)
})

test('any awkward value survives a round trip', () => {
  for (const v of ['', ' lead', 'trail ', 'a: b', '- x', '{x}', '[x]', '*x', '&x', '!x', '%x', '@x', '`x', '"q"', "'q'", '0x1f', '1_000', '12:30:45',
    'null', '~', 'true', 'off', '1.10', '1e3', 'multi\nline', 'tab\tx', 'back\\slash', '$$x', '#x', 'é✓', '2026-01-01', '=', '<<', 'a,b', 'x]']) {
    for (const [svc, i] of [['web', 0], ['web', 3], ['db', 0]] as const) {
      const next = setRow(FILE, svc, 'environment', i, { key: 'Q', value: v })
      assert.equal(service(next, svc).lists.environment.rows[i].value, v, `${svc}/${i} ${JSON.stringify(v)}`)
    }
  }
})

test('a list that comes from a merge key is not silently replaced', () => {
  const text = 'x-c: &c\n  environment:\n    TZ: UTC\nservices:\n  a:\n    <<: *c\n    image: x\n'
  const env = service(text, 'a').lists.environment
  assert.equal(env.locked, true)
  assert.match(env.rows[0].value, /TZ: UTC/)
  assert.throws(() => addRow(text, 'a', 'environment', { key: 'FOO', value: '1' }), /shared/)
})

test('multi-line flow lists keep their comments and anchors', () => {
  const text = 'services:\n  a:\n    ports: [\n      &p "80:80", # web ui\n      "81:81", # admin\n      "82:82"\n    ]\n  b: {image: x, # why\n    restart: always}\n'
  assert.equal(addRow(text, 'a', 'ports', { key: '', value: '9:9' }), text.replace('"82:82"', '"82:82", "9:9"'))
  assert.throws(() => removeRow(text, 'a', 'ports', 1), EditError)
  assert.throws(() => setScalar(text, 'b', 'restart', ''), EditError)
  assert.equal(setRow(text, 'a', 'ports', 0, { key: '', value: '8:8' }), text.replace('"80:80"', '"8:8"'))
  const plain = 'services: {a: {ports: ["1:1", "2:2", "3:3"], labels: []}}'
  assert.equal(removeRow(plain, 'a', 'ports', 1), plain.replace('"2:2", ', ''))
  assert.equal(removeRow(plain, 'a', 'ports', 2), plain.replace(', "3:3"', ''))
  assert.equal(addRow(plain, 'a', 'labels', { key: 'k', value: 'v' }), plain.replace('[]', '[k=v]'))
})

test('removing an override does not silently bring back the shared value', () => {
  const text = 'x-c: &c\n  command: danger\n  environment: {TZ: UTC}\nservices:\n  a:\n    <<: *c\n    command: safe\n    environment:\n      A: b\n'
  assert.throws(() => setScalar(text, 'a', 'command', ''), /shared/)
  assert.throws(() => removeRow(text, 'a', 'environment', 0), /shared/)
  assert.match(setScalar(text, 'a', 'command', 'other'), /command: other/)
})

test('declares storage at the top level', () => {
  assert.deepEqual(diff(FILE, declareStorage(FILE, 'data')), [[], ['  data:']])
  assert.equal(declareStorage(FILE, 'logs'), FILE)
  const names = (t: string) => { const r = read(t); return r.services && r.storage }
  const bare = 'services:\n  web:\n    image: a\n# the end\n'
  const next = declareStorage(bare, 'data')
  assert.equal(next, 'services:\n  web:\n    image: a\n\nvolumes:\n  data:\n# the end\n')
  assert.deepEqual(names(next), ['data'])
  assert.equal(declareStorage('services: {}\nvolumes:  # none yet\n', 'd'), 'services: {}\nvolumes:  # none yet\n  d:\n')
  assert.equal(declareStorage('volumes: { a: {} }\n', 'd'), 'volumes: { a: {}, d: {} }\n')
  assert.equal(declareStorage('services: {}\nvolumes: {}', 'd'), 'services: {}\nvolumes: {d: {}}')
  assert.equal(declareStorage('services: {}', 'd'), 'services: {}\n\nvolumes:\n  d:')
  // Names YAML would read as something else still come out as names.
  for (const name of ['no', '12', '1.0', 'null', 'constructor']) assert.deepEqual(names(declareStorage(bare, name)), [name])
  assert.throws(() => declareStorage('x: &v {a: }\nvolumes: *v\n', 'd'), EditError)
})
