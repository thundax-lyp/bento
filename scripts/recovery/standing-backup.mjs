// Dedicated B acceptance storage only. Never publish a restored database or mount an archived volume.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash, createHmac, randomBytes, randomUUID } from 'node:crypto';
import { closeSync, statSync, createReadStream, mkdirSync, openSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { retentionMedia } from './retention.mjs';
import { replayStanding, replayRecord } from './destruction-replay.mjs';

process.umask(0o077);
const worker = 'bento-l3-standing-1001';
const root = join(process.cwd(), 'archives');
const evidence = join(process.cwd(), 'authority');
const keyPath = join(evidence, 'key');
const [action, argument] = process.argv.slice(2);
const run = (args, options = {}) => execFileSync('docker', args, { encoding: 'utf8', ...options })?.trim();
const db = (...args) => ['exec', '-i', worker + '-db', ...args];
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
const replayDestruction = (row, records) => replayStanding(row, records, rows);
const media = retentionMedia({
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
        writeSigned(join(directory, 'manifest.json'), {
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
else if (action === 'tick') await tick(Number(argument));
else if (action === 'drill') await drill(argument);
else throw new Error('Expected init, tick <seconds> or drill <version>');
