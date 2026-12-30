import assert from 'node:assert/strict'
import { test } from 'node:test'
import { count, formatSize, hasDate } from './images.ts'

test('sizes read like the container tools print them', () => {
  const cases: [number, string][] = [
    [0, '0 B'], [999, '999 B'], [1000, '1 kB'], [88_140, '88.1 kB'], [999_999, '1 MB'], [184e6, '184 MB'], [8_028_109_751, '8.03 GB'], [1.2e12, '1.2 TB'],
  ]
  for (const [bytes, text] of cases) assert.equal(formatSize(bytes), text)
})

test('counts use the right word', () => {
  assert.deepEqual([0, 1, 2].map(n => count(n, 'image')), ['0 images', '1 image', '2 images'])
})

test('placeholder dates do not count', () => {
  assert.deepEqual(['1970-01-01T00:00:00Z', '1980-01-01T00:00:01Z', null, '2026-12-30T16:45:08Z'].map(hasDate), [false, false, false, true])
})
