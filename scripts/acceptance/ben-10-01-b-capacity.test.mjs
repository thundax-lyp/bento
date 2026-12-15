import assert from 'node:assert/strict'
import { test } from 'node:test'
import { capacityProbe, verifyRelease } from './ben-10-01-b-capacity.mjs'

const before = { bytes: 16384, ranges: [{ start: 1, end: 4, physical: 80 }] }
const trimmed = { bytes: 8192, ranges: [{ start: 1, end: 2, physical: 80 }] }

test('B capacity probe requires the full disposable container ID', () => {
    assert.throws(() => capacityProbe('bento-l3-acceptance-base-sandbox'))
})

test('B capacity release requires both target holes and matching host allocation', () => {
    verifyRelease(before, trimmed, trimmed, [3, 4], 8192)
    const wrong = { ...trimmed, ranges: [{ start: 3, end: 4, physical: 82 }] }
    assert.throws(() => verifyRelease(before, wrong, wrong, [3, 4], 8192))
    assert.throws(() => verifyRelease(before, trimmed, trimmed, [3, 3], 8192))
    assert.throws(() => verifyRelease(before, trimmed, trimmed, [], 0))
    assert.throws(() => verifyRelease(before, trimmed, before, [3, 4], 8192))
    const unchanged = { ...trimmed, bytes: before.bytes }
    assert.throws(() => verifyRelease(before, unchanged, unchanged, [3, 4], 8192))
})

test('CSI state replacement must have a matching hole at the former state offset', () => {
    const moved = { bytes: 8192, ranges: [
        { start: 1, end: 1, physical: 80 },
        { start: 3, end: 3, physical: 82 },
    ] }
    assert.equal(verifyRelease(before, moved, moved, [3, 4], 8192, [2], [3]), 2)
    assert.throws(() => verifyRelease(before, moved, moved, [3, 4], 8192, [2], [4]))
    assert.throws(() => verifyRelease(before, moved, moved, [3, 4], 8192, [2], []))
    assert.throws(() => verifyRelease(before, moved, moved, [3, 4], 8192, [3], [3]))
})
