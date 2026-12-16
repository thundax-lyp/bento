// Dedicated acceptance storage only. Never publish a restored database or mount an archived volume.
import { generateKeyPairSync, sign as signReceipt } from 'node:crypto';
import { existsSync, renameSync } from 'node:fs';
import { receiptBody, verifyReceipt } from './replica-receipt.mjs';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash, createHmac, randomBytes, randomUUID } from 'node:crypto';
import { closeSync, statSync, createReadStream, mkdirSync, openSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { retentionMedia } from './retention.mjs';
import { replayStanding, replayRecord, replayReplica } from './destruction-replay.mjs';

process.umask(0o077);
const local = process.env.BENTO_BACKUP_REPLICA === 'true';
const worker = local ? process.env.BENTO_BACKUP_CONTAINER : process.env.BENTO_BACKUP_SOURCE;
assert.match(worker, local ? /^bento-test-[a-z0-9]{1,16}-replica$/ : /^bento-test-[a-z0-9]{1,16}-standing$/);
const context = process.env.BENTO_BACKUP_SOURCE_CONTEXT;
if (!local) assert.match(context, /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/);
const root = join(process.cwd(), 'archives');
const evidence = join(process.cwd(), 'authority');
const keyPath = join(evidence, 'key');
const [action, argument] = process.argv.slice(2);
const run = (args, options = {}) => execFileSync(local ? args[0] : 'docker', local ? args.slice(1) : ['--context', context, ...args], { encoding: 'utf8', ...options })?.trim();
const db = (...args) => local ? args : ['exec', '-i', worker + '-db', ...args];
const postgres = (database, input) => run(db('psql', '-XqAt', '-v', 'ON_ERROR_STOP=1', '-U', 'postgres', database), { input });
const query = sql => postgres('bento', sql);
const literal = value => "'" + String(value).replaceAll("'", "''") + "'";
const authority = () => query('SELECT system_identifier FROM pg_control_system()');
if (action === 'init') {
    assert.equal(query("SELECT to_regclass('bento_recovery.retention_anchor') IS NULL"), 't');
    mkdirSync(root);
    mkdirSync(evidence);
    writeFileSync(keyPath, randomBytes(32), { flag: 'wx' });
    query('CREATE SCHEMA IF NOT EXISTS bento_recovery');
    if (local) {
        const { publicKey, privateKey } = generateKeyPairSync('ed25519');
        writeFileSync(join(evidence, 'private.pem'), privateKey.export({ type: 'pkcs8', format: 'pem' }), { flag: 'wx' });
        writeFileSync(join(evidence, 'public.pem'), publicKey.export({ type: 'spki', format: 'pem' }), { flag: 'wx' });
    }
}
const key = readFileSync(keyPath);
assert.equal(key.length, 32);
const sign = value => createHmac('sha256', key).update(JSON.stringify(value)).digest('hex');
const writeSigned = (path, value) => writeFileSync(path, JSON.stringify({ value, mac: sign(value) }), { flag: 'wx' });
function readSigned(path) {
    const { value, mac } = JSON.parse(readFileSync(path));
    assert.equal(mac, sign(value));
    return value;
}
async function hashFile(path) {
    const hash = createHash('sha256');
    for await (const chunk of createReadStream(path)) hash.update(chunk);
    return hash.digest('hex');
}
function proofPath(row) {
    assert.match(row.close_id, /^[a-f0-9-]{36}$/);
    return join(evidence, 'reopen-' + row.close_id + '.json');
}
function replayDestruction(row, records) {
    if (!local) return replayStanding(row, records, rows);
    const path = proofPath(row);
    return replayReplica(row, records, existsSync(path) ? readSigned(path) : undefined);
}
const peerPath = name => join(evidence, 'receipt-' + name + '.json');
const media = retentionMedia({
    replicaDisposal: (peer, binding, operation, now) =>
        verifyReceipt(peer, binding, operation, readSigned(peerPath(binding.version)), now),
    worker, evidence, key, sign, readSigned, writeSigned, hashFile, assert, literal, postgres,
    sourceDb: 'bento', hasDatabase: () => false, authority, replayDestruction,
    verifyAuthority: manifest => assert.equal(manifest.authority, authority()),
});
function save(args, path) {
    const fd = openSync(path, 'wx');
    try { run(args, { stdio: ['ignore', fd, 'pipe'] }); } finally { closeSync(fd); }
}
const eligible = `SELECT to_jsonb(w) || jsonb_build_object('close_id', c.operation_id)
    FROM default_workspace w JOIN workspace_member_exit e USING (workspace_id, member_id)
    JOIN workspace_close_operation c ON c.operation_id=e.close_operation_id
    WHERE w.released AND NOT w.closing AND NOT w.archived AND w.binding_mismatch_at IS NULL
    AND e.resumed_at IS NULL AND c.status='succeeded' AND c.write_release_confirmed_at IS NOT NULL
    AND (c.workspace_id,c.volume,c.binding_version,c.instance,c.member_id,c.template,c.allocation_key)
      = (w.workspace_id,w.volume,w.version,w.instance,w.member_id,w.template,w.allocation_key)
    AND NOT EXISTS (SELECT FROM workspace_destruction_operation d WHERE d.workspace_id=w.workspace_id)`;
const rows = sql => query(sql).split('\n').filter(Boolean).map(line => JSON.parse(line));
function handleFor(row) {
    const pvs = JSON.parse(run(['exec', worker + '-sandbox', 'kubectl', 'get', 'pv', '-o', 'json'])).items;
    const pv = pvs.find(p => p.spec.claimRef?.uid + '/' + p.metadata.uid === row.volume);
    assert.equal(pv?.spec.claimRef.namespace, 'bento-sandbox');
    assert.equal(pv.spec.csi.driver, 'hostpath.csi.k8s.io');
    assert.equal(pv.status.phase, 'Bound');
    assert.match(pv.spec.csi.volumeHandle, /^[a-f0-9-]{36}$/);
    return pv.spec.csi.volumeHandle;
}
async function capture(row, seconds) {
    assert.match(row.close_id, /^[a-f0-9-]{36}$/);
    const directory = join(root, row.close_id);
    const handle = handleFor(row);
    await media.capture(directory, seconds, async () => {
        const start = { time: query('SELECT clock_timestamp()') };
        const dump = join(directory, 'platform.dump');
        // Restore only the scoped binding and destruction metadata. Never copy sessions or staged retrieval bytes.
        save(db('pg_dump', '-U', 'postgres', '-Fc', '--schema-only', '--schema=public', 'bento'), dump);
        const path = join(directory, handle + '.tar');
        save(['exec', worker + '-sandbox', 'tar', 'cf', '-', '-C', '/var/lib/csi-hostpath-data/' + handle, '.'], path);
        assert.deepEqual(rows(eligible + ' AND c.operation_id=' + literal(row.close_id)), [row]);
        assert.equal(handleFor(row), handle);
        const archive = { row, identity: { handle }, bytes: statSync(path).size, sha256: await hashFile(path) };
        const peerFile = join(evidence, 'replica.json');
        const config = existsSync(peerFile) ? JSON.parse(readFileSync(peerFile)) : undefined;
        const peer = config?.member === row.member_id ? { source: authority(), publicKey: config.publicKey } : undefined;
        writeSigned(join(directory, 'manifest.json'), { peer,
            worker, schema: 'public', authority: authority(), start, database: await hashFile(dump), archives: [archive],
        });
    }, row.workspace_id);
    console.log('captured', row.workspace_id, row.close_id, seconds);
}

async function tick(seconds) {
    assert(Number.isSafeInteger(seconds) && seconds > 0 && seconds <= 30 * 86400);
    const state = await media.recoverStanding(root);
    const due = rows(`SELECT jsonb_build_object('id',d.operation_id,'workspace',d.workspace_id)
        FROM workspace_destruction_operation d LEFT JOIN workspace_destruction_backup b USING(operation_id)
        WHERE d.online_deleted_at IS NOT NULL AND b.disposed_at IS NULL
        AND (b.next_due IS NULL OR b.next_due <= statement_timestamp())`);
    // An uncovered operation remains pending without starving independent work.
    async function attempt(id, work) {
        try {
            await work();
        } catch (error) {
            console.error('Backup pending', id, error.code ?? error.name);
            process.exitCode = 1;
        }
    }
    for (const item of due) {
        if (!state.prior.includes(item.workspace)) await attempt(item.id, () => media.reconcile(root, item.id));
    }
    for (const row of rows(eligible)) {
        if (!state.prior.includes(row.workspace_id) && !state.versions[row.close_id]?.digest) {
            // Bound disk usage after repeated partial writes. Never silently purge quarantine.
            if (state.interrupted?.[row.workspace_id]?.length >= 2) {
                console.error('Repeated interrupted captures require media reconciliation', row.workspace_id);
                process.exitCode = 1;
                continue;
            }
            await attempt(row.workspace_id, () => capture(row, seconds));
        }
    }
}

async function drill(name) {
    assert.match(name, /^[a-f0-9-]{36}$/);
    const directory = join(root, name);
    const manifest = readSigned(join(directory, 'manifest.json'));
    const dump = join(directory, 'platform.dump');
    assert.equal(await hashFile(dump), manifest.database);
    const receipts = await media.verifyRestore(directory, manifest);
    assert.equal(manifest.archives.length, 1);
    const { row, identity } = manifest.archives[0];
    const records = JSON.parse(query(`SELECT jsonb_build_object('operation',d,'confirmation',c,'request',r)
        FROM workspace_destruction_operation d JOIN workspace_destruction_confirmation c USING(confirmation_id)
        JOIN workspace_destruction_request r USING(request_id) WHERE d.workspace_id=${literal(row.workspace_id)}`));
    const replay = replayDestruction(row, records);
    const receipt = receipts.get(identity.handle);
    if (receipt) assert.equal(receipt.operation, records.operation.operation_id);
    const target = 'b_backup_' + randomUUID().replaceAll('-', '');
    run(db('createdb', '-U', 'postgres', target));
    try {
        const restore = section => run(db('pg_restore', '-U', 'postgres', '-e', '-d', target,
            '--section=' + section), { input: readFileSync(dump) });
        if (manifest.schema === 'public') postgres(target, 'DROP SCHEMA public RESTRICT');
        restore('pre-data');
        // The first scoped schema dump predates inclusion of trigger functions.
        if (!manifest.schema) {
            postgres(target, query("SELECT pg_get_functiondef('public.require_workspace_allocation_admission()'::regprocedure)"));
        }
        const { close_id, ...binding } = row;
        assert.equal(close_id, name);
        postgres(target, readFileSync(new URL('./replay-guard.sql', import.meta.url), 'utf8'));
        postgres(target, replayRecord('default_workspace', binding));
        restore('post-data');
        const allowed = `SELECT count(*) FROM default_workspace w WHERE NOT EXISTS
            (SELECT FROM workspace_destruction_operation d WHERE d.workspace_id=w.workspace_id)`;
        assert.equal(postgres(target, allowed), '1');
        postgres(target, 'BEGIN;\n' + replay.join('\n') + '\nCOMMIT;');
        assert.equal(postgres(target, allowed), '0');
        assert.equal(postgres(target, 'SELECT operation_id FROM workspace_destruction_operation'), records.operation.operation_id);
        postgres(target, `DO $$ BEGIN
            INSERT INTO bento_login_sessions (session_id, member_id, expires_at)
                VALUES ('recovery-drill', ${literal(binding.member_id)}, now() + interval '1 minute');
            RAISE EXCEPTION 'Unexpected login after destruction';
        EXCEPTION WHEN raise_exception THEN
            IF SQLERRM <> 'member authentication is quarantined after recovery' THEN RAISE; END IF;
        END $$;`);
        assert.equal(postgres(target, 'SELECT count(*) FROM bento_login_sessions'), '0');
        console.log(JSON.stringify({ operation: records.operation.operation_id, disposed: Boolean(receipt), loginBlocked: true,
            restoredBindings: 1, eligibleVolumes: 0, archive: identity.handle }));
    } finally {
        run(db('dropdb', '-U', 'postgres', target));
    }
}

if (action === 'init') media.init(root);
else if (action === 'tick' && !local) await tick(Number(argument));
else if (action === 'replica' && local) await replica(argument);
else if (action === 'exchange' && !local) await exchange(argument);
else if (action === 'drill') await drill(argument);
else throw new Error('Expected init, tick <seconds> or drill <version>');

// Only the authenticated B host link exchanges scoped synthetic archives. No database keys leave either machine.
async function exchange(name) {
    const state = await media.recoverStanding(root);
    if (name === 'list') {
        console.log(JSON.stringify(Object.keys(state.versions).filter(v => {
            const manifest = readSigned(join(root, v, 'manifest.json'));
            return manifest.peer && !existsSync(peerPath(v));
        })));
        return;
    }
    assert.match(name, /^[a-f0-9-]{36}$/);
    const dir = join(root, name);
    const m = readSigned(join(dir, 'manifest.json'));
    assert(m.peer && m.peer.source === authority());
    const missing = await media.verifyRestore(dir, m);
    const [{ row, identity, sha256 }] = m.archives;
    const until = state.versions[name].retainUntil;
    const records = rows(`SELECT jsonb_build_object('operation',d,'confirmation',c,'request',r)
        FROM workspace_destruction_operation d JOIN workspace_destruction_confirmation c USING(confirmation_id)
        JOIN workspace_destruction_request r USING(request_id)
        WHERE d.workspace_id=${literal(row.workspace_id)} AND d.online_deleted_at IS NOT NULL`)[0];
    const request = JSON.parse(readFileSync(0, 'utf8'));
    if (request.receipt) {
        assert.equal(missing.get(identity.handle)?.operation, records?.operation.operation_id);
        const binding = missing.get(identity.handle).binding;
        verifyReceipt(m.peer, binding, records.operation.operation_id, request.receipt,
            new Date(query('SELECT clock_timestamp()')).toISOString());
        const path = peerPath(name);
        if (!existsSync(path)) {
            const tmp = path + '.' + randomUUID();
            writeSigned(tmp, request.receipt);
            renameSync(tmp, path);
        }
        console.log(JSON.stringify({ acknowledged: name }));
        return;
    }
    const packet = { m, until, records };
    if (records) replayStanding(row, records, sql => {
        const selected = rows(sql);
        packet.reopen = selected[0];
        return selected;
    });
    if (!request.present && missing.size === 0) {
        const tar = join(dir, identity.handle + '.tar');
        assert(statSync(tar).size <= 16 * 1024 ** 2, 'Dedicated B replica supports small archives only');
        assert.equal(await hashFile(tar), sha256);
        packet.tar = readFileSync(tar).toString('base64');
        packet.dump = readFileSync(join(dir, 'platform.dump')).toString('base64');
    }
    console.log(JSON.stringify(packet));
}

async function replica(name) {
    if (name === 'list') {
        const state = await media.recoverStanding(root);
        console.log(JSON.stringify(Object.keys(state.versions)));
        return;
    }
    assert.match(name, /^[a-f0-9-]{36}$/);
    const packet = JSON.parse(readFileSync(0, 'utf8'));
    const directory = join(root, name);
    const state = await media.recoverStanding(root);
    if (!packet.m && !state.versions[name]) {
        console.log(JSON.stringify({ present: false }));
        return;
    }
    if (packet.m) {
        const { m, until, tar, dump } = packet;
        assert.equal(m.peer.publicKey, readFileSync(join(evidence, 'public.pem'), 'utf8'));
        assert.equal(m.peer.source, m.authority);
        assert.equal(m.archives.length, 1);
        const [{ row, identity, sha256, bytes }] = m.archives;
        assert.equal(row.close_id, name);
        assert.match(identity.handle, /^[a-f0-9-]{36}$/);
        const duration = (Date.parse(until) - Date.parse(m.start.time)) / 1000;
        assert.equal(duration, 180);
        const { peer, ...manifest } = m;
        const scoped = { ...manifest, worker, authority: authority(), origin: peer.source };
        if (!state.versions[name]) {
            const blob = Buffer.from(tar, 'base64');
            const schema = Buffer.from(dump, 'base64');
            assert.equal(blob.length, bytes);
            assert.equal(createHash('sha256').update(blob).digest('hex'), sha256);
            assert.equal(createHash('sha256').update(schema).digest('hex'), m.database);
            assert(Date.now() < Date.parse(until), 'Do not import an expired copy');
            await media.capture(directory, duration, async () => {
                writeFileSync(join(directory, 'platform.dump'), schema, { flag: 'wx' });
                writeFileSync(join(directory, identity.handle + '.tar'), blob, { flag: 'wx' });
                writeSigned(join(directory, 'manifest.json'), scoped);
            }, row.workspace_id);
        }
        assert.equal(sign(readSigned(join(directory, 'manifest.json'))), sign(scoped));
        if (packet.records) {
            const r = packet.records;
            assert.equal(r.confirmation.confirmation_id, r.operation.confirmation_id);
            assert.notEqual(r.confirmation.actor_id, r.operation.actor_id);
            const replay = replayReplica(row, r, packet.reopen);
            if (packet.reopen) {
                const path = proofPath(row);
                if (!existsSync(path)) {
                    const tmp = path + '.' + randomUUID();
                    writeSigned(tmp, packet.reopen);
                    renameSync(tmp, path);
                }
                assert.deepEqual(readSigned(path), packet.reopen);
            }
            const existing = query('SELECT operation_id FROM workspace_destruction_operation WHERE workspace_id=' + literal(row.workspace_id));
            if (existing) assert.equal(existing, r.operation.operation_id);
            else {
                const { close_id, ...binding } = row;
                query('BEGIN;\n' + replayRecord('default_workspace', binding) + '\n' +
                    replay.join('\n') + '\nCOMMIT;');
            }
        }
    }
    const manifest = readSigned(join(directory, 'manifest.json'));
    const [{ row, identity }] = manifest.archives;
    const operation = query('SELECT operation_id FROM workspace_destruction_operation WHERE workspace_id=' + literal(row.workspace_id));
    // A sibling archive may still need its reopen proof. Never block the next exchange on it.
    if (!packet.probe && operation && query(`SELECT NOT EXISTS(SELECT FROM workspace_destruction_backup WHERE operation_id=${literal(operation)}
        AND (disposed_at IS NOT NULL OR next_due>clock_timestamp()))`) === 't') {
        const print = console.log;
        try {
            console.log = console.error;
            await media.reconcile(root, operation);
        } finally { console.log = print; }
    }
    const disposed = (await media.verifyRestore(directory, manifest)).get(identity.handle);
    const result = { present: true, operation };
    if (disposed) {
        assert.equal(disposed.operation, operation);
        const body = receiptBody(manifest.origin, disposed.binding, operation, disposed.disposedAt);
        result.receipt = { disposedAt: disposed.disposedAt, signature: signReceipt(null, Buffer.from(body),
            readFileSync(join(evidence, 'private.pem'))).toString('base64') };
    }
    console.log(JSON.stringify(result));
}
