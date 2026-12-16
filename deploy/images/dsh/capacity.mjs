// DSH 0.2.2-rc.5 wraps filesystem failures before the upload route sees them.
// Keep the original stream alive until we know whether the bridge needs to
// consume a bounded remainder to deliver the error to a still-sending client.
export const inject = ['attachments']

const maxDiscard = 64 * 1024 * 1024
async function discard(iterator, signal, timeout) {
    let remaining = maxDiscard
    const deadline = performance.now() + timeout
    while (remaining > 0 && !signal.aborted && performance.now() < deadline) {
        const item = await iterator.next()
        if (item.done) return
        remaining -= item.value.byteLength
    }
}

export function wrap(save, timeout = 5000) {
    return async function (input) {
        const iterator = input.data[Symbol.asyncIterator]()
        const data = {
            [Symbol.asyncIterator]() { return this },
            next() { return iterator.next() },
        }
        try {
            return await save.call(this, { ...input, data })
        } catch (error) {
            const reason = error?.code === 'ATTACHMENT_WRITE_FAILED' ? error.cause?.code : error?.code
            if (input.signal?.aborted || !['ENOSPC', 'EDQUOT'].includes(reason)) throw error
            const stop = new AbortController()
            const signal = input.signal ? AbortSignal.any([input.signal, stop.signal]) : stop.signal
            let timer
            let onAbort
            try {
                await Promise.race([
                    discard(iterator, signal, timeout),
                    new Promise(resolve => {
                        onAbort = resolve
                        signal.addEventListener('abort', onAbort, { once: true })
                        timer = setTimeout(resolve, timeout)
                    }),
                ])
            } finally {
                signal.removeEventListener('abort', onAbort)
                clearTimeout(timer)
                stop.abort()
            }
            input.signal?.throwIfAborted()
            // DSH remoteErrorOf uses this structural contract across plugin bundles.
            throw Object.assign(new Error('Workspace storage capacity exceeded.'), {
                isDSHRemoteError: true, code: 'session/attachment-invalid', details: { reason },
            })
        } finally {
            // A pending read must not hold the response open past the deadline.
            Promise.resolve().then(() => iterator.return?.()).catch(() => {})
        }
    }
}

export function apply(ctx) {
    ctx.effect(() => {
        const service = ctx.attachments
        const original = Object.getOwnPropertyDescriptor(service, 'saveFileStream')
        const adapter = wrap(service.saveFileStream)
        Object.defineProperty(service, 'saveFileStream', { configurable: true, writable: true, value: adapter })
        return () => {
            if (Object.getOwnPropertyDescriptor(service, 'saveFileStream')?.value !== adapter) return
            if (original) Object.defineProperty(service, 'saveFileStream', original)
            else delete service.saveFileStream
        }
    }, 'Bento attachment capacity errors')
}
