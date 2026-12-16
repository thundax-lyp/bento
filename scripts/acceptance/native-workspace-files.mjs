import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';

const digest = (bytes) => createHash('sha256').update(bytes).digest('hex');
const samples = [
    ['report.pdf', 'application/pdf', Buffer.from('%PDF-1.4\n%%EOF\n')],
    ['notes.txt', 'text/plain', Buffer.from('Bento 原生附件\n')],
    ['data.bin', 'application/octet-stream', Buffer.from([0, 255, 16, 127])],
    ['README', 'application/octet-stream', Buffer.from('extensionless')],
];

export async function verifyNativeFiles(page, origin) {
    const uploads = [];
    const matches = (r, path) => new URL(r.url()).origin === origin && new URL(r.url()).pathname === path;
    const input = page.locator('input[type=file][multiple]:enabled').first();
    await input.waitFor({ state: 'attached' });
    for (const [name, mimeType, buffer] of [
        ...samples,
        ['large.bin', 'application/octet-stream', Buffer.alloc(32 * 1024 * 1024 + 1)],
    ]) {
        const [res] = await Promise.all([
            page.waitForResponse(
                (r) =>
                    matches(r, '/api/session/uploadFileBinary') &&
                    new URL(r.url()).searchParams.get('name') === name,
            ),
            input.setInputFiles({ name, mimeType, buffer }),
        ]);
        assert.equal(res.status(), 200);
        await res.finished();
        uploads.push({ name, bytes: buffer.length, sha256: digest(buffer) });
    }
    console.log(JSON.stringify({ uploads }));
    const expand = page.locator('[data-sidebar-right-expand]');
    if (await expand.isVisible()) await expand.click();
    const files = page.locator('[data-sidebar-right-guide-entry="files"]');
    if (await files.isVisible()) await files.click();
    for (const [name] of [...samples, ['boundary.bin']]) {
        const row = page.locator('[data-files-entry="file"][data-files-path="/workspace/' + name + '"]');
        await row.getByRole('button', { name, exact: true }).click({ button: 'right' });
        const [item, read] = await Promise.all([
            page.waitForEvent('download'),
            page.waitForResponse((r) => matches(r, '/api/workspaceFiles/readBytes')),
            page.getByRole('menuitem', { name: 'Download', exact: true }).click(),
        ]);
        assert.equal(read.status(), 200);
        const suggested = item.suggestedFilename();
        assert.ok(suggested === name || (name === 'README' && suggested === 'README.txt'));
        const received = await readFile(await item.path());
        assert.equal(
            digest(received),
            digest(name === 'boundary.bin' ? Buffer.alloc(32 * 1024 * 1024) : 'native-download:' + name),
        );
        console.log(
            JSON.stringify({ downloaded: name, suggested, bytes: received.length, sha256: digest(received) }),
        );
    }
    await page
        .locator('[data-files-path="/workspace/over.bin"]')
        .getByRole('button', { name: 'over.bin', exact: true })
        .click({ button: 'right' });
    const menu = page.getByRole('menuitem', { name: 'Download', exact: true });

    let unexpected = false;
    page.once('download', () => {
        unexpected = true;
    });
    const [read] = await Promise.all([
        page.waitForResponse((r) => matches(r, '/api/workspaceFiles/readBytes')),
        menu.click(),
    ]);
    await page
        .getByText('Could not save. Check the source and destination, then retry.', { exact: true })
        .waitFor();
    assert.equal(unexpected, false);
    console.log(JSON.stringify({ downloadRejected: 'over.bin', bytes: 33554433, rpcStatus: read.status() }));

    // Exercise the same upload and fresh-session read used by both BEN-08 Providers.
    const original = Buffer.from('native-download:notes.txt');
    const { sessionId } = await readWorkspaceFile(page, origin, {
        path: '/workspace/notes.txt', bytes: original.length, sha256: digest(original),
    }, 15000, assert.ok);
    const attachment = await uploadWorkspaceAttachment(page, origin, sessionId);
    await readWorkspaceFile(page, origin, attachment, 15000, assert.ok);
    console.log(JSON.stringify({ attachmentReadback: attachment.sha256 }));
}

export async function readWorkspaceFile(page, origin, source, timeout, check) {
    const sessionId = 'session-' + randomUUID();
    const response = await page.evaluate(async ({ origin, path, sessionId, timeout }) => {
        if (location.origin !== origin) throw new Error('Unexpected DSH origin');
        const signal = AbortSignal.timeout(timeout);
        async function rpc(method, args) {
            const rpcId = crypto.randomUUID();
            const response = await fetch('/api/' + method, {
                method: 'POST', headers: { 'Content-Type': 'application/json' }, redirect: 'error', signal,
                body: JSON.stringify({ type: 'client-request', rpcId, method, payload: { args } }),
            });
            if (!response.ok) throw new Error('DSH RPC returned HTTP ' + response.status);
            const parts = response.headers.get('content-type')?.startsWith('multipart/form-data')
                ? await response.formData() : null;
            const envelope = parts ? JSON.parse(parts.get('metadata')) : await response.json();
            if (envelope.rpcId !== rpcId || !envelope.result?.ok) throw new Error('Invalid DSH RPC response');
            return { envelope, value: envelope.result.value, parts };
        }
        const created = await rpc('session/create', { request: { cwd: '/workspace', sessionId } });
        if (created.value.sessionId !== sessionId) throw new Error('DSH did not create the requested session');
        const { envelope, value, parts } = await rpc('workspaceFiles/readBytes', {
            workspaceFileScopeId: sessionId, path, options: {},
        });
        const attachment = envelope.attachments?.find(item =>
            item.codec === 'bytes' && item.path?.length === 1 && item.path[0] === 'data');
        const blob = attachment && parts?.get(attachment.part);
        if (!(blob instanceof Blob) || blob.size > 64 * 1024) throw new Error('Invalid DSH binary attachment');
        return { path: value.absolutePath, offset: value.offset, eof: value.eof, bytes: [...new Uint8Array(await blob.arrayBuffer())] };
    }, { origin, path: source.path, sessionId, timeout });
    check(response.path === source.path && response.offset === 0 && response.eof === true &&
        response.bytes.length === source.bytes && digest(Buffer.from(response.bytes)) === source.sha256,
        'DSH session read back different file bytes');
    return { sessionId, path: source.path, bytes: source.bytes, sha256: source.sha256 };
}

// Both local Providers mount DSH_HOME under /workspace. Check the actual
// attachment file independently of the volatile session upload receipt.
export async function uploadWorkspaceAttachment(page, origin, sessionId) {
    const name = 'ben08-' + randomUUID() + '.txt';
    const bytes = Buffer.from('Bento persistence ' + randomUUID());
    const sha256 = digest(bytes);
    const receipt = await page.evaluate(async ({ origin, sessionId, name, bytes }) => {
        if (location.origin !== origin) throw new Error('Unexpected DSH origin');
        const query = new URLSearchParams({ sessionId, name });
        const response = await fetch('/api/session/uploadFileBinary?' + query, {
            method: 'POST',
            redirect: 'error',
            signal: AbortSignal.timeout(15000),
            headers: { 'Content-Type': 'application/octet-stream' },
            body: new Uint8Array(bytes),
        });
        if (!response.ok) throw new Error('DSH upload HTTP ' + response.status);
        return response.json();
    }, { origin, sessionId, name, bytes: [...bytes] });
    assert.equal(receipt.ok, true);
    assert.ok(receipt.value.receiptId);
    const file = receipt.value.file;
    assert.equal(file.attachmentId, 'sha256:' + sha256);
    assert.equal(file.name, name);
    assert.equal(file.bytes, bytes.length);
    const path = '/workspace/.dsh/attachments/v1/files/' + sha256.slice(0, 2) + '/' + sha256 + '/' + name;
    return { path, bytes: bytes.length, sha256 };
}
