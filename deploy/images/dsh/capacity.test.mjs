import assert from 'node:assert/strict'
import test from 'node:test'
import { apply, wrap } from './capacity.mjs'

function failure(code) {
    const cause = Object.assign(new Error('private path'), { code })
    return Object.assign(new Error('write failed', { cause }), { code: 'ATTACHMENT_WRITE_FAILED' })
}

async function* chunks(stats) {
    try {
        for (let i = 0; i < 3; i++) {
            stats.read++
            yield Uint8Array.of(i)
        }
    } finally {
        stats.closed = true
    }
}

function failAfterFirst(error) {
    return async ({ data }) => {
        for await (const _ of data) throw error
        assert.fail('expected data')
    }
}

test('native success preserves receiver, stream, options, result and plugin disposal', async () => {
    const receipt = { bytes: 3 }
    const service = {
        async saveFileStream({ data, name }) {
            assert.equal(this, service)
            assert.equal(name, 'file')
            assert.deepEqual((await Array.fromAsync(data)).map(b => b[0]), [0, 1, 2])
            return receipt
        },
    }
    const original = service.saveFileStream
    let dispose
    apply({ attachments: service, effect: fn => { dispose = fn() } })
    assert.notEqual(service.saveFileStream, original)
    assert.equal(await service.saveFileStream({ data: chunks({ read: 0 }), name: 'file' }), receipt)
    dispose()
    assert.equal(service.saveFileStream, original)
})

for (const reason of ['ENOSPC', 'EDQUOT']) {
    test(reason + ' consumes remaining input and only reports the public error', async () => {
        const stats = { read: 0 }
        await assert.rejects(wrap(failAfterFirst(failure(reason)))({ data: chunks(stats) }), error => {
            assert.equal(error.code, 'session/attachment-invalid')
            assert.equal(error.isDSHRemoteError, true)
            assert.deepEqual(error.details, { reason })
            assert.doesNotMatch(error.message, /private path/)
            return true
        })
        assert.deepEqual(stats, { read: 3, closed: true })
    })
}

test('ordinary write errors and disconnects keep their identity and stop reading', async () => {
    for (const code of ['EIO', 'ECONNRESET', 'EROFS']) {
        const error = failure(code)
        const stats = { read: 0 }
        await assert.rejects(wrap(failAfterFirst(error))({ data: chunks(stats) }), e => e === error)
        assert.deepEqual(stats, { read: 1, closed: true })
    }
})

test('discard is bounded for an endless source', async () => {
    let count = 0
    const block = new Uint8Array(1024 * 1024)
    async function* source() {
        while (++count < 100) yield block
    }
    await assert.rejects(wrap(failAfterFirst(failure('ENOSPC')))({ data: source() }), /capacity/)
    assert.equal(count, 65)
})

test('timeout and client cancellation interrupt a stalled discard', { timeout: 2000 }, async () => {
    for (const abort of [false, true]) {
        const controller = new AbortController()
        async function* source() {
            yield Uint8Array.of(1)
            if (abort) setImmediate(() => controller.abort())
            await new Promise(() => {})
        }
        const save = wrap(failAfterFirst(failure('ENOSPC')), abort ? 5000 : 20)
        await assert.rejects(save({ data: source(), signal: controller.signal }), abort ? { name: 'AbortError' } : /capacity/)
    }
})
