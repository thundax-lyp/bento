import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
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
}
