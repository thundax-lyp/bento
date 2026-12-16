import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
import { readFileSync, writeFileSync, unlinkSync, statfsSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { Worker } from 'node:worker_threads';
import { once } from 'node:events';
import { setTimeout as delay } from 'node:timers/promises';
const { chromium } = await import(process.env.BENTO_TEST_PLAYWRIGHT_MODULE);
const browser = await chromium.launch({
    args: ['--no-proxy-server', '--host-resolver-rules=MAP *.capacity.localhost 127.0.0.1'],
});
const members = ['alice', 'bob'];
const roots = members.map((m) => process.env['BENTO_DISK_' + m]);
const mib = 1024 ** 2;
const size = 32 * mib + 1;
const digest = (data) => createHash('sha256').update(data).digest('hex');
const free = (i) => {
    const { bavail, bsize } = statfsSync(roots[i]);
    return bavail * bsize;
};
async function open(member) {
    const context = await browser.newContext({
        ignoreHTTPSErrors: true,
        locale: 'en-US',
    });
    const page = await context.newPage();
    page.setDefaultTimeout(20000);
    const entry = process.env['BENTO_ENTRY_' + member];
    const response = await page.goto(entry, { waitUntil: 'domcontentloaded' }).catch(() => {
        throw Error('entry failed ' + member);
    });
    assert.equal(response.status(), 200);
    assert.equal(page.url(), new URL(entry).origin + '/');
    const sessionId = randomUUID();
    await page.evaluate(
        async ({ sessionId, cwd }) => {
            const method = 'session/create';
            const r = await fetch('/api/' + method, {
                method: 'POST',
                headers: { 'content-type': 'application/json' },
                body: JSON.stringify({
                    type: 'client-request',
                    rpcId: crypto.randomUUID(),
                    method,
                    payload: { args: { request: { cwd, sessionId } } },
                }),
            });
            const v = await r.json();
            if (v.result?.value?.sessionId !== sessionId) throw Error('session creation failed ' + r.status);
        },
        { sessionId, cwd: process.env['BENTO_DISK_' + member] },
    );
    return { page, sessionId };
}
try {
    const users = await Promise.all(members.map(open));
    console.log('shared browser sessions ready', browser.version());
    await exercise(users);
} finally {
    await browser.close();
}
function verifyAttachment(i, name, bytes, fill) {
    const hash = digest(Buffer.alloc(bytes, fill));
    const path = roots[i] + '/.dsh/attachments/v1/files/' + hash.slice(0, 2) + '/' + hash + '/' + name;
    assert.equal(digest(readFileSync(path)), hash);
    return path;
}
async function transfer(user, i, kind, round, full = false) {
    const name = 'same.bin';
    const fill = round + 1 + 16 * i;
    const upload = kind === 'upload';
    const bytes = upload ? size : size - 1;
    const result = await user.page.evaluate(
        async ({ sessionId, name, fill, upload, bytes, path }) => {
            const body = upload ? new Uint8Array(bytes).fill(fill) : null;
            const method = 'workspaceFiles/readBytes';
            const rpcId = crypto.randomUUID();
            const start = Date.now();
            const r = await fetch(
                upload ? '/api/session/uploadFileBinary?' + new URLSearchParams({ name, sessionId }) : '/api/' + method,
                {
                    method: 'POST',
                    signal: AbortSignal.timeout(60000),
                    headers: {
                        'content-type': upload ? 'application/octet-stream' : 'application/json',
                    },
                    body:
                        body ??
                        JSON.stringify({
                            type: 'client-request',
                            rpcId,
                            method,
                            payload: {
                                args: {
                                    workspaceFileScopeId: sessionId,
                                    path,
                                    options: {},
                                },
                            },
                        }),
                },
            );
            if (r.status !== 200) throw Error('transfer HTTP ' + r.status);
            if (upload) {
                const v = await r.json();
                if (v.ok && (!v.value?.receiptId || v.value.file?.name !== name))
                    throw Error('missing receipt or wrong file');
                if (!v.ok && v.value?.receiptId) throw Error('failure produced a receipt');
                return {
                    start,
                    end: Date.now(),
                    ok: v.ok,
                    code: v.error?.code,
                    message: v.error?.message,
                    reason: v.error?.details?.reason,
                    bytes: v.value?.file?.bytes,
                    hash: v.value?.file?.attachmentId?.slice(7),
                };
            }
            const form = await r.formData();
            const meta = JSON.parse(form.get('metadata'));
            if (
                meta.rpcId !== rpcId ||
                !meta.result?.ok ||
                !meta.result.value.eof ||
                meta.result.value.absolutePath !== path
            )
                throw Error('invalid RPC');
            const part = meta.attachments.find((a) => a.codec === 'bytes' && a.path[0] === 'data');
            const data = await form.get(part.part).arrayBuffer();
            const end = Date.now();
            const hash = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', data)), (b) =>
                b.toString(16).padStart(2, '0'),
            ).join('');
            return { start, end, ok: true, bytes: data.byteLength, hash };
        },
        {
            sessionId: user.sessionId,
            name,
            fill,
            upload,
            bytes,
            path: roots[i] + '/boundary.bin',
        },
    );
    assert.ok(result.end - result.start <= 60000);
    if (full) {
        assert.equal(result.ok, false);
        assert.equal(result.code, 'session/attachment-invalid');
        assert.equal(result.reason, 'ENOSPC');
        assert.equal(result.message, 'Workspace storage capacity exceeded.');
    } else {
        assert.equal(result.ok, true);
        assert.equal(result.bytes, bytes);
        assert.equal(result.hash, digest(Buffer.alloc(bytes, upload ? fill : 100 + i)));
        if (upload) verifyAttachment(i, name, bytes, fill);
    }
    return result;
}

function summarizeMemory(samples, transfers, loadStart, loadEnd, closedAt) {
    const peaks = (rows) => {
        assert.ok(rows.length, 'missing memory samples');
        return Object.fromEntries(
            Object.keys(rows[0].rssKiB).map((role) => [role, Math.max(...rows.map((row) => row.rssKiB[role]))]),
        );
    };
    const windowSamples = (start, end) => samples.filter((s) => s.at >= start && s.at <= end);
    const load = windowSamples(loadStart, loadEnd);
    const peakKiB = peaks(load);
    const totalPeak = load.find((s) => s.rssKiB.total === peakKiB.total);
    const idle = [1000, 5000, 10000, 20000].map((ms) => {
        const sample = samples.find((s) => s.at >= closedAt + ms);
        assert.ok(sample, 'missing idle RSS');
        return { elapsedMs: sample.at - closedAt, rssKiB: sample.rssKiB };
    });
    const phases = transfers.map(({ kind, round, full, results }) => {
        const start = Math.min(...results.map((r) => r.start));
        const end = Math.max(...results.map((r) => r.end));
        const rows = windowSamples(start, end);
        return {
            kind,
            round,
            full,
            start,
            end,
            count: rows.length,
            peakKiB: peaks(rows),
        };
    });
    console.log(
        JSON.stringify({
            memory: {
                loadStart,
                loadEnd,
                closedAt,
                baseline: samples[0],
                peakKiB,
                totalPeak,
                phases,
                idle,
                count: samples.length,
            },
        }),
    );
    assert.ok(idle.at(-1).rssKiB.total < peakKiB.total, 'idle RSS must be lower than load peak');
}

async function exercise(users) {
    const transfers = [];
    const verify = () => {
        members.forEach((_, i) => {
            assert.equal(digest(readFileSync(roots[i] + '/boundary.bin')), digest(Buffer.alloc(size - 1, 100 + i)));
            for (let round = 0; round < 5; round++) verifyAttachment(i, 'same.bin', size, round + 1 + 16 * i);
        });
        verifyAttachment(1, 'same.bin', size, 22);
    };
    const pair = async (kind, round, full = false) => {
        const results = await Promise.all(
            users.map((user, i) => transfer(user, i, kind, full && i === 1 ? 5 : round, full && i === 0)),
        );
        transfers.push({ kind, round, full, results });
        const overlap = Math.min(...results.map((r) => r.end)) - Math.max(...results.map((r) => r.start));
        console.log(
            JSON.stringify({
                kind,
                round,
                full,
                overlap,
                results,
                available: roots.map((_, i) => free(i)),
            }),
        );
        assert.ok(overlap > 0, 'requests must overlap');
    };
    if (process.env.BENTO_PHASE === 'remount') {
        console.log('BEN-05-06 / BEN-11-01: verify original files and attachments after remount');
        verify();
        await pair('download', 0);
        console.log('remount verified');
        return;
    }
    for (const [i, root] of roots.entries())
        writeFileSync(root + '/boundary.bin', Buffer.alloc(size - 1, 100 + i), {
            flag: 'wx',
            flush: true,
        });
    const pids = {
        gateway: Number(process.env.BENTO_GATEWAY_PID),
        alice: Number(process.env.BENTO_PID_alice),
        bob: Number(process.env.BENTO_PID_bob),
    };
    const intervalMs = 40;
    const worker = new Worker(new URL('./rss.mjs', import.meta.url), {
        workerData: { pids, intervalMs },
    });
    const samples = [];
    let samplingError;
    worker.once('error', (error) => {
        samplingError = error;
    });
    const finished = new Promise((resolve) => worker.once('exit', resolve));
    worker.on('message', (sample) => samples.push(sample));
    let loadStart, loadEnd, closedAt;
    try {
        await once(worker, 'message');
        // Start before the first transfer to include the initial file read.
        loadStart = Date.now();
        await pair('download', -1);
        console.log('BEN-05-06 / BEN-11-01: full disk, peer upload and space recovery');
        const initial = free(0);
        const filler = roots[0] + '/.capacity-filler';
        const count = Math.floor(initial / mib) - 16;
        assert.ok(count > 150 && count < 256);
        execFileSync('dd', ['if=/dev/zero', 'of=' + filler, 'bs=1m', 'count=' + count], { stdio: 'ignore' });
        const filled = free(0);
        assert.ok(filled > 0 && filled < size);
        let minFree = filled;
        const meter = setInterval(() => {
            minFree = Math.min(minFree, free(0));
        }, 2);
        try {
            await pair('upload', 0, true);
        } finally {
            clearInterval(meter);
        }
        assert.equal(digest(readFileSync(roots[0] + '/boundary.bin')), digest(Buffer.alloc(size - 1, 100)));
        assert.ok(minFree < mib, 'volume did not reach its limit');
        const failed = free(0);
        assert.ok(failed > filled - mib, 'unexpected staging data left on volume');
        unlinkSync(filler);
        const reclaimed = free(0);
        assert.ok(reclaimed >= failed + count * mib);
        console.log({ initial, filled, minFree, failed, reclaimed });
        console.log('BEN-05-06 / BEN-12-03: retry, same-name files and five concurrent transfer rounds');
        for (let round = 0; round < 5; round++) {
            await pair('upload', round);
            await pair('download', round);
        }
        verify();
        loadEnd = Date.now();
        await Promise.all(users.map((u) => u.page.context().close()));
        closedAt = Date.now();
        await delay(20000);
    } finally {
        worker.postMessage('stop');
        const code = await finished;
        if (samplingError) throw samplingError;
        assert.equal(code, 0);
        console.log(JSON.stringify({ rssTrace: { pids, intervalMs, samples } }));
    }
    console.log('BEN-12-03: idle RSS after closing both contexts');
    summarizeMemory(samples, transfers, loadStart, loadEnd, closedAt);
}
