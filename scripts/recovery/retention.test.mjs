import assert from 'node:assert/strict';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, unlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { recoveryGap } from './recovery-gap.mjs';
import { retentionMedia } from './retention.mjs';
import { receiptBody, verifyReceipt } from './replica-receipt.mjs';

test('retry purges a recorded disposal and rejects an unexplained missing archive', async t => {
    const base = realpathSync(mkdtempSync(join(tmpdir(), 'bento-retention-')));
    t.after(() => rmSync(base, { recursive: true, force: true }));
    const root = join(base, 'media');
    const evidence = join(base, 'evidence');
    for (const directory of [root, evidence]) mkdirSync(directory, { mode: 0o700 });

    let now = '2026-12-12T00:00:10.000Z';
    const handle = 'aabbccdd-aaaa-bbbb-cccc-001122334455';
    const row = { workspace_id: 'workspace', volume: 'volume', version: 1 };
    const digest = value => createHash('sha256').update(value).digest('hex');
    const sign = value => digest(JSON.stringify(value));
    const hashFile = path => digest(readFileSync(path));
    let failAfterMove = false;
    const writeSigned = (path, body) => {
        if (failAfterMove && path.includes('.moved.json.')) throw new Error('interrupted after rename');
        writeFileSync(path, JSON.stringify({ body, signature: sign(body) }), { mode: 0o600, flag: 'wx' });
    };
    const readSigned = path => {
        const { body, signature } = JSON.parse(readFileSync(path));
        assert.equal(signature, sign(body));
        return body;
    };
    let anchor;
    let clockReads = 0;
    let failAfterUnlink = false;
    let projection;
    let destroyed = row.workspace_id;
    const postgres = (db, sql) => {
        if (sql.includes('INSERT INTO bento_recovery.retention_anchor')) {
            anchor = sql.match(/VALUES \('([^']+)', '([^']+)'\)/).slice(1);
        } else if (sql.includes('UPDATE bento_recovery.retention_anchor')) {
            anchor[1] = sql.match(/SET head = '([^']+)'/)[1];
            return anchor[0];
        } else if (sql.startsWith('SELECT id')) {
            return anchor.join('/');
        } else if (sql.includes('jsonb_agg(workspace_id)')) {
            return '[]';
        } else if (sql.includes('SELECT jsonb_build_object')) {
            return JSON.stringify({ operation: { workspace_id: destroyed } });
        } else if (sql.includes('clock_timestamp')) {
            if (failAfterUnlink && ++clockReads === 2) throw new Error('database disconnected after unlink');
            return now;
        } else if (sql.startsWith('DELETE')) {
            projection = undefined;
        } else if (sql.startsWith('INSERT INTO workspace_destruction_backup')) {
            projection = sql;
        } else {
            assert.fail(sql);
        }
    };

    const config = {
        evidence, worker: 'test', sign, readSigned, writeSigned, hashFile, assert,
        literal: value => "'" + value + "'", postgres, sourceDb: 'source',
        hasDatabase: () => false, authority: () => ({}), verifyAuthority: () => {}, replayDestruction: () => {},
    };
    const prior = join(evidence, 'worker-legacy-retention.lock');
    writeFileSync(prior, 'held');
    assert.throws(() => retentionMedia(config), /Legacy recovery records/);
    assert.equal(readFileSync(prior, 'utf8'), 'held');
    unlinkSync(prior);
    const media = retentionMedia(config);
    await assert.rejects(retentionMedia({ ...config, mount: root }).capture(join(root, 'out-of-range'),
        300_000_000_000, () => assert.fail('Out-of-range backup must not start')), /valid retention duration/);
    media.init(root);
    const capture = async (name, seconds) => {
        const directory = join(root, name);
        await media.capture(directory, seconds, async () => {
            writeFileSync(join(directory, 'platform.dump'), 'database', { mode: 0o600 });
            writeFileSync(join(directory, handle + '.tar'), 'volume', { mode: 0o600 });
            writeSigned(join(directory, 'manifest.json'), {
                worker: 'test', database: digest('database'), start: { time: '2026-12-12T00:00:00.000Z' },
                archives: [{ identity: { handle }, row, sha256: digest('volume'), bytes: 6 }],
            });
        });
        return join(directory, handle + '.tar');
    };
    const retry = join(root, 'expired');
    await assert.rejects(media.capture(retry, 1, () => {
        writeFileSync(join(retry, 'platform.dump'), 'partial', { mode: 0o600 });
        throw new Error('interrupted dump');
    }, handle), /interrupted dump/);
    const recovered = await media.recoverStanding(root);
    assert.equal(Object.hasOwn(recovered.versions, 'expired'), false);
    const partial = readdirSync(join(evidence, 'retention')).find(name => name.startsWith('partial-' + handle));
    assert.equal(readFileSync(join(evidence, 'retention', partial, 'platform.dump'), 'utf8'), 'partial');
    assert.deepEqual(recovered.interrupted[handle], [partial]);
    destroyed = handle;
    await assert.rejects(media.reconcile(root, 'operation'), /Interrupted Workspace archive/);
    destroyed = row.workspace_id;
    const expired = await capture('expired', 1);
    const retained = await capture('retained', 60);
    const expiredDirectory = join(root, 'expired');
    const manifest = readSigned(join(expiredDirectory, 'manifest.json'));

    failAfterMove = true;
    await assert.rejects(media.reconcile(root, 'operation'), /interrupted after rename/);
    assert.equal(existsSync(expired), false);
    assert.equal(readFileSync(expired + '.disposing', 'utf8'), 'volume');
    assert.equal(projection, undefined);
    await assert.rejects(media.verifyRestore(expiredDirectory, manifest), /disposal is incomplete/);

    failAfterMove = false;
    failAfterUnlink = true;
    await assert.rejects(media.reconcile(root, 'operation'), /disconnected after unlink/);
    assert.equal(existsSync(expired + '.disposing'), false);
    assert.equal(projection, undefined);

    failAfterUnlink = false;
    await media.reconcile(root, 'operation');
    assert.equal(readFileSync(retained, 'utf8'), 'volume');
    assert.match(projection, /2026-12-12T00:01:00.000Z/);
    const receipt = join(evidence, 'retention', 'expired.' + handle + '.disposed.json');
    const originalReceipt = readFileSync(receipt);
    const disposed = await media.verifyRestore(expiredDirectory, manifest);
    assert.equal(disposed.get(handle).operation, 'operation');
    await media.reconcile(root, 'operation');
    assert.deepEqual(readFileSync(receipt), originalReceipt);

    unlinkSync(receipt);
    await assert.rejects(media.reconcile(root, 'operation'), /Final disposal receipt is missing/);
    assert.equal(projection, undefined);
    await assert.rejects(media.verifyRestore(expiredDirectory, manifest), /Final disposal receipt is missing/);
    writeFileSync(receipt, originalReceipt, { mode: 0o600 });

    unlinkSync(retained);
    await assert.rejects(media.reconcile(root, 'operation'), /Archive is missing/);
    assert.equal(projection, undefined);

    writeFileSync(retained, 'volume', { mode: 0o600 });
    await media.reconcile(root, 'operation');
    assert.match(projection, /2026-12-12T00:01:00.000Z/);
    now = '2026-12-12T00:01:01.000Z';
    await media.reconcile(root, 'operation');
    assert.equal(existsSync(retained), false);
    const finalProjection = projection;
    assert.ok(finalProjection.includes(`VALUES ('operation', NULL, NULL, '${now}'::timestamptz)`));
    const lastReceipt = join(evidence, 'retention', 'retained.' + handle + '.disposed.json');
    const bytes = readFileSync(lastReceipt);
    now = '2026-12-12T00:01:02.000Z';
    await media.reconcile(root, 'operation');
    assert.equal(projection, finalProjection);
    assert.deepEqual(readFileSync(lastReceipt), bytes);
    assert.deepEqual(readFileSync(receipt), originalReceipt);
});

test('historical backup requires a successful reopen of the same binding and original volume', async () => {
    const { replayStanding, replayReplica } = await import('./destruction-replay.mjs');
    const row = { workspace_id: 'w', member_id: 'm', instance: 'old', version: 'v1', volume: 'pv',
        allocation_key: 'key', template: 'dsh', close_id: 'aabbccdd-aaaa-bbbb-cccc-001122334455' };
    const records = {
        operation: { workspace_id: 'w', online_deleted_at: '2026-12-15', operation_id: 'op' },
        confirmation: { ...row, instance: 'new', binding_version: 'v2', request_id: 'req' },
        request: { workspace_id: 'w', request_id: 'req' },
    };
    const final = { instance: 'new', version: 'v2' };
    assert.throws(() => replayStanding(row, records, () => []), /Missing trusted reopen/);
    assert.throws(() => replayStanding(row, records, () => [final, final]), /Missing trusted reopen/);
    assert.throws(() => replayStanding(row, records, () => [row]), /original binding/);
    for (const field of ['workspace_id', 'member_id', 'volume', 'template', 'allocation_key']) {
        assert.throws(() => replayStanding({ ...row, [field]: 'other' }, records, () => [final]), /original binding/);
    }
    assert.equal(replayStanding(row, records, () => [final]).length, 3);
    records.operation.accepted_at = '2026-12-14';
    const proof = { ...final, status: 'succeeded', close: row.close_id, previousInstance: 'old',
        previousVersion: 'v1', workspace: 'w', member: 'm', volume: 'pv', operation: 'op',
        released: '2026-12-11', reopened: '2026-12-12', resumed: '2026-12-13' };
    assert.equal(replayReplica(row, records, proof).length, 3);
    assert.throws(() => replayReplica(row, records));
    for (const key of Object.keys(proof)) {
        assert.throws(() => replayReplica(row, records, { ...proof, [key]: 'other' }));
    }
});

test('replica disposal requires a timely signature for the exact source, operation and archive', () => {
    const { publicKey, privateKey } = generateKeyPairSync('ed25519');
    const peer = { source: 'primary', publicKey: publicKey.export({ type: 'spki', format: 'pem' }) };
    const binding = { workspace: 'w', volume: 'v', bindingVersion: '1', version: 'copy', handle: 'h',
        sha256: 'a'.repeat(64), retainUntil: new Date(1000).toISOString() };
    const now = new Date(2000).toISOString();
    function receipt(ms) {
        const disposedAt = new Date(ms).toISOString();
        const body = receiptBody(peer.source, binding, 'op', disposedAt);
        return { disposedAt, signature: sign(null, Buffer.from(body), privateKey).toString('base64') };
    }
    const valid = receipt(1500);
    assert.equal(verifyReceipt(peer, binding, 'op', valid, now), valid.disposedAt);
    for (const bad of [undefined, receipt(999), receipt(2001), { ...valid, signature: '' }]) {
        assert.throws(() => verifyReceipt(peer, binding, 'op', bad, now));
    }
    for (const key of Object.keys(binding)) {
        assert.throws(() => verifyReceipt(peer, { ...binding, [key]: 'changed' }, 'op', valid, now));
    }
    assert.throws(() => verifyReceipt(peer, binding, 'other', valid, now));
    assert.throws(() => verifyReceipt({ ...peer, source: 'other' }, binding, 'op', valid, now));
});

test('report the potential data gap even without a journal change', () => {
    const start = {id: 'ledger', time: '2026-12-16T07:24:47.874595Z', position: '0'};
    const end = {...start, time: '2026-12-16T07:25:47Z'};
    const gap = recoveryGap(start, end, ['restored']);
    assert.equal(gap.afterRecoveryPoint, start.time);
    assert.equal(gap.throughFence, end.time);
    assert.equal(gap.exactChanges, 'unknown');
    assert.deepEqual(gap.workspaces, ['restored']);
    assert.throws(() => recoveryGap(end, start, []));
    assert.throws(() => recoveryGap(start, {...end, id: 'other'}, []));
});
