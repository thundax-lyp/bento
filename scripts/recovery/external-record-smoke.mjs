import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash, createHmac, randomBytes, randomUUID } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { captureCommitted, freezeExternalRecord, hasExternalInventoryAnchor, initializeLedger, readAuthenticated,
    promoteRecoveryPoint, reconcileTransactions, verifyExternalRecord } from './external-record.mjs';
import { recoveryDockerContext } from './fixtures.mjs';

const run = 'bento-recovery-' + randomUUID().slice(0, 8);
const sourceHost = run + '-source';
const ledgerHost = run + '-ledger';
const targetHost = run + '-target';
const context = recoveryDockerContext();
const directory = mkdtempSync(join(tmpdir(), run));
const docker = (args, input) => execFileSync('docker', ['--context', context, ...args],
    { input, encoding: 'utf8', timeout: 30_000, stdio: ['pipe', 'pipe', 'pipe'] }).trim();
const file = name => readFileSync(new URL(name, import.meta.url), 'utf8');
const pg = (host, database = 'postgres', vars = []) => input => docker(
    ['exec', '-i', '-u', 'postgres', host, 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1', ...vars, '-d', database], input);
const ledger = pg(ledgerHost);
const source = pg(sourceHost);
const target = pg(targetHost);
const key = randomBytes(32);
const digest = value => createHash('sha256').update(value).digest('hex');
const pause = () => new Promise(resolve => setTimeout(resolve, 250));

const containers = new Set();
let network;
const errors = [];
try {
    network = docker(['network', 'create', '--internal', run]);
    for (const host of [sourceHost, ledgerHost, targetHost]) {
        const id = docker(['run', '-d', '--pull', 'never', '--name', host, '--network', run, '-e', 'POSTGRES_HOST_AUTH_METHOD=trust',
            '-e', 'PGSERVICEFILE=/tmp/recovery-pg-service.conf', 'postgres:17']);
        containers.add(id);
        for (let attempt = 0; ; attempt++) {
            try {
                docker(['exec', host, 'pg_isready', '-h', '127.0.0.1']);
                break;
            } catch (error) {
                if (attempt >= 60) throw error;
                await pause();
            }
        }
    }
    ledger(file('external-ledger.sql'));
    ledger(`CREATE ROLE capture_only LOGIN;
        GRANT USAGE ON SCHEMA bento_external TO capture_only;
        GRANT EXECUTE ON FUNCTION bento_external.admit(uuid,bigint,uuid,jsonb) TO capture_only;
        GRANT EXECUTE ON FUNCTION bento_external.identity(uuid) TO capture_only;`);
    docker(['exec', '-i', '-u', 'postgres', sourceHost, 'sh', '-c', 'umask 077; cat > "$PGSERVICEFILE"'],
        `[bento-recovery-ledger]\nhost=${ledgerHost}\ndbname=postgres\nuser=capture_only\nconnect_timeout=3\n`);
    const schema = `
        CREATE TABLE bento_member_revocations (member_id text PRIMARY KEY);
        CREATE TABLE bento_member_admissions (member_id text PRIMARY KEY);
        CREATE TABLE bento_member_roles (member_id text PRIMARY KEY);
        CREATE TABLE workspace_member_exit (member_id text PRIMARY KEY);
        CREATE TABLE workspace_destruction_request (request_id text PRIMARY KEY, workspace_id text);
        CREATE TABLE workspace_destruction_confirmation (
            confirmation_id text PRIMARY KEY, request_id text, workspace_id text, volume text
        );
        CREATE TABLE workspace_destruction_operation (
            workspace_id text PRIMARY KEY, confirmation_id text, online_deleted_at timestamptz
        );
        CREATE TABLE bento_login_sessions (member_id text, session text);
        CREATE TABLE workspace_binding (workspace_id text, member_id text, volume text);
        INSERT INTO bento_login_sessions VALUES ('revoked','old'), ('control','old'), ('destroyed','old');
        INSERT INTO workspace_binding VALUES
            ('w-control','control','v-control'), ('w-destroyed','destroyed','v-destroyed'),
            ('w-revoked','revoked','v-revoked');
    `;
    const prepare = (name, bindings, arm = true) => {
        source(`CREATE DATABASE ${name}`);
        const db = pg(sourceHost, name);
        db(schema);
        db(file('journal.sql'));
        const start = JSON.parse(db(`SELECT jsonb_build_object('id',id,'position',position::text,
            'time',clock_timestamp()) FROM bento_recovery.cursor;`));
        const dump = docker(['exec', '-u', 'postgres', sourceHost, 'pg_dump', '--no-owner',
            '--exclude-schema=bento_recovery', name]);
        const manifest = { start, database: digest(dump), archives: bindings };
        const inventoryAnchor = randomUUID() + '/' + digest(dump);
        initializeLedger(ledger, manifest, key, inventoryAnchor);
        assert.equal(hasExternalInventoryAnchor(ledger, inventoryAnchor), false);
        pg(sourceHost, name, ['-v', 'stream_id=' + start.id, '-v', 'start_position=' + start.position])(
            file('external-capture.sql'));
        if (arm) captureCommitted(db, ledger, manifest, key);
        return { db, manifest, dump, inventoryAnchor };
    };
    const controlPath = join(directory, 'original-v-control');
    const controlData = Buffer.from('persistent control workspace\n');
    writeFileSync(controlPath, controlData);
    const bindings = [{ workspace_id: 'w-control', member_id: 'control', volume: 'v-control',
        digest: digest(readFileSync(controlPath)) }];
    const positive = prepare('covered', bindings);
    const negative = prepare('uncovered', bindings);
    const missingTail = prepare('missing_tail', bindings);
    missingTail.db("INSERT INTO bento_member_revocations VALUES ('missing-tail');");
    captureCommitted(missingTail.db, ledger, missingTail.manifest, key);
    ledger(`DELETE FROM bento_external.event WHERE stream_id = '${missingTail.manifest.start.id}';`);
    const uncommitted = prepare('uncommitted', bindings);
    const rolling = prepare('rolling', bindings);
    const candidate = (prior, position) => ({
        ...prior, start: { ...prior.start, position, time: new Date(Date.parse(prior.start.time) + 1000).toISOString() },
    });
    const second = candidate(rolling.manifest, '1');
    const third = candidate(second, '2');
    const secondAnchor = randomUUID() + '/' + digest('second');
    const thirdAnchor = randomUUID() + '/' + digest('third');
    rolling.db("BEGIN; INSERT INTO bento_member_revocations VALUES ('aborted'); ROLLBACK;");
    rolling.db("INSERT INTO bento_member_revocations VALUES ('second');");
    assert.deepEqual(reconcileTransactions(rolling.db, ledger, rolling.manifest, key),
        { committed: 1, rolledBack: 1, unknown: 0 });
    // Simulate losing the promotion response after its transaction commits.
    assert.throws(() => promoteRecoveryPoint(rolling.db, input => {
        const response = ledger(input);
        if (input.includes('INSERT INTO bento_external.recovery_point')) throw new Error('connection interrupted');
        return response;
    }, rolling.manifest, second, key, secondAnchor), /connection interrupted/);
    promoteRecoveryPoint(rolling.db, ledger, rolling.manifest, second, key, secondAnchor);
    assert.equal(hasExternalInventoryAnchor(ledger, rolling.inventoryAnchor), false);
    assert.equal(hasExternalInventoryAnchor(ledger, secondAnchor), true);
    rolling.db("INSERT INTO bento_member_revocations VALUES ('third');");
    promoteRecoveryPoint(rolling.db, ledger, second, third, key, thirdAnchor);
    assert.equal(hasExternalInventoryAnchor(ledger, secondAnchor), false);
    assert.equal(hasExternalInventoryAnchor(ledger, thirdAnchor), true);
    rolling.db("INSERT INTO bento_member_revocations VALUES ('after-third');");
    reconcileTransactions(rolling.db, ledger, third, key);
    const ambiguous = prepare('ambiguous', bindings);
    ambiguous.db(`BEGIN;
        SAVEPOINT rollback_event;
        INSERT INTO bento_member_revocations VALUES ('ambiguous');
        ROLLBACK TO SAVEPOINT rollback_event;
        COMMIT;`);
    assert.deepEqual(reconcileTransactions(ambiguous.db, ledger, ambiguous.manifest, key),
        { committed: 0, rolledBack: 0, unknown: 1 });
    assert.throws(() => promoteRecoveryPoint(ambiguous.db, ledger, ambiguous.manifest,
        candidate(ambiguous.manifest, '0'), key, thirdAnchor), /Unresolved source transactions/);
    const unarmed = prepare('unarmed', bindings, false);
    assert.throws(() => unarmed.db("INSERT INTO bento_member_revocations VALUES ('revoked');"));
    negative.db("INSERT INTO bento_member_revocations VALUES ('revoked');");
    uncommitted.db("BEGIN; INSERT INTO bento_member_revocations VALUES ('revoked'); ROLLBACK;");
    captureCommitted(uncommitted.db, ledger, uncommitted.manifest, key);
    positive.db(`
        INSERT INTO bento_member_revocations VALUES ('revoked');
        BEGIN;
        INSERT INTO workspace_destruction_request VALUES ('req','w-destroyed');
        INSERT INTO workspace_destruction_confirmation VALUES ('confirm','req','w-destroyed','v-destroyed');
        INSERT INTO workspace_destruction_operation VALUES ('w-destroyed','confirm',NULL);
        COMMIT;
        UPDATE workspace_destruction_operation SET online_deleted_at = clock_timestamp();
    `);
    captureCommitted(positive.db, ledger, positive.manifest, key);
    // No source read, source fence, or source-generated seal after this point.
    docker(['rm', '-fv', sourceHost]);
    assert.throws(() => positive.db('SELECT 1'));
    assert.throws(() => freezeExternalRecord(ledger, second, key), /mismatched/);
    const rolledCutover = freezeExternalRecord(ledger, third, key);
    assert.deepEqual(rolledCutover.events.map(event => [event.position, event.current.member_id]),
        [['3', 'after-third']]);
    assert.equal(hasExternalInventoryAnchor(ledger, positive.inventoryAnchor), true);
    assert.equal(hasExternalInventoryAnchor(ledger, positive.inventoryAnchor + '0'), false);
    assert.equal(hasExternalInventoryAnchor(ledger, unarmed.inventoryAnchor), false);
    assert.throws(() => freezeExternalRecord(ledger, unarmed.manifest, key), /unresolved tickets/);
    assert.throws(() => freezeExternalRecord(ledger, negative.manifest, key), /unresolved tickets/);
    assert.throws(() => freezeExternalRecord(ledger, missingTail.manifest, key), /unresolved tickets/);
    assert.throws(() => freezeExternalRecord(ledger, ambiguous.manifest, key), /unresolved tickets/);
    assert.throws(() => freezeExternalRecord(ledger, uncommitted.manifest, key), /unresolved tickets/);
    assert.throws(() => freezeExternalRecord(ledger, { ...positive.manifest, database: 'wrong' }, key),
        /mismatched/);
    const cutover = freezeExternalRecord(ledger, positive.manifest, key);
    assert.deepEqual(cutover.events.map(event => event.position), ['1', '2', '3']);
    assert.equal(cutover.destructionRecords[0][1].confirmation.volume, 'v-destroyed');
    assert.throws(() => verifyExternalRecord(positive.manifest, { ...cutover, events: cutover.events.slice(1) },
        key), /coverage gap/);
    assert.throws(() => ledger(`SELECT bento_external.admit('${cutover.head.id}', 4,
        gen_random_uuid(), '{}'::jsonb);`));
    const signature = createHmac('sha256', key).update(JSON.stringify(cutover)).digest('hex');
    const recordPath = join(directory, 'cutover.json');
    writeFileSync(recordPath, JSON.stringify({ body: cutover, signature: '0'.repeat(64) }));
    assert.throws(() => readAuthenticated(recordPath, key), /authentication failed/);
    writeFileSync(recordPath, JSON.stringify({ body: cutover, signature }));
    const recovered = verifyExternalRecord(positive.manifest, readAuthenticated(recordPath, key), key);
    writeFileSync(controlPath, 'damaged fixture');
    assert.equal(digest(positive.dump), positive.manifest.database);
    const journalTriggers = /^CREATE TRIGGER recovery_(?:record|no_truncate) .*;$/gm;
    assert.equal([...positive.dump.matchAll(journalTriggers)].length, 10);
    target('BEGIN;\n' + positive.dump.replace(journalTriggers, '')
        .replace(/^ALTER TABLE .* ENABLE ALWAYS TRIGGER recovery_(?:record|no_truncate);$/gm, '') + '\nCOMMIT;');
    const { operation, confirmation, request } = recovered.destructionRecords[0][1];
    const sqlJson = value => "'" + JSON.stringify(value).replaceAll("'", "''") + "'::jsonb";
    const revocation = recovered.events.find(event => event.relation === 'bento_member_revocations');
    target(`BEGIN;
        DELETE FROM bento_login_sessions;
        ${file('replay-guard.sql')}
        INSERT INTO bento_member_revocations SELECT * FROM
            jsonb_populate_record(NULL::bento_member_revocations, ${sqlJson(revocation.current)});
        INSERT INTO workspace_destruction_request SELECT * FROM
            jsonb_populate_record(NULL::workspace_destruction_request, ${sqlJson(request)});
        INSERT INTO workspace_destruction_confirmation SELECT * FROM
            jsonb_populate_record(NULL::workspace_destruction_confirmation, ${sqlJson(confirmation)});
        INSERT INTO workspace_destruction_operation SELECT * FROM
            jsonb_populate_record(NULL::workspace_destruction_operation, ${sqlJson(operation)});
        INSERT INTO bento_recovery_gate.allowed_member
        SELECT member_id FROM workspace_binding
        WHERE member_id NOT IN (SELECT member_id FROM bento_member_revocations)
          AND workspace_id NOT IN (SELECT workspace_id FROM workspace_destruction_operation);
        COMMIT;`);
    assert.equal(target('SELECT count(*) FROM bento_login_sessions'), '0');
    for (const member of ['revoked', 'destroyed']) {
        assert.throws(() => target(`INSERT INTO bento_login_sessions VALUES ('${member}','new');`));
    }
    target("INSERT INTO bento_login_sessions VALUES ('control','new');");
    const actual = JSON.parse(target(`SELECT to_jsonb(b) FROM workspace_binding b
        JOIN bento_login_sessions USING (member_id)`));
    const expected = positive.manifest.archives[0];
    assert.deepEqual({ ...actual, digest: digest(controlData) }, expected);
    writeFileSync(controlPath, controlData);
    assert.equal(digest(readFileSync(controlPath)), expected.digest);
    console.log('PostgreSQL 17 source removed. Verified cutover positions 1–3, session quarantine, destruction and control binding.');
    console.log('Reconciled transaction rollback, reused its position, promoted two recovery points and retried a lost promotion response.');
    console.log('Rejected unarmed stream, unconfirmed commit, rollback ambiguity, frozen admission, gap, wrong manifest and invalid signature.');
} catch (error) {
    errors.push(error);
} finally {
    function cleanup(action) {
        try { action(); } catch (error) { errors.push(error); }
    }
    for (const id of containers) {
        cleanup(() => {
            try { docker(['rm', '-fv', id]); } catch (error) {
                if (!String(error.stderr).includes('No such container')) throw error;
            }
        });
    }
    if (network) cleanup(() => docker(['network', 'rm', network]));
    cleanup(() => rmSync(directory, { recursive: true, force: true }));
}
if (errors.length === 1) throw errors[0];
if (errors.length) throw new AggregateError(errors, 'Recovery smoke test or cleanup failed');
