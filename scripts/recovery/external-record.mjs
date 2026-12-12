import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHmac, timingSafeEqual } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const sql = value => "'" + String(value).replaceAll("'", "''") + "'";
const identifier = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const mac = (body, key) => createHmac('sha256', key).update(JSON.stringify(body)).digest('hex');

export function readAuthenticated(path, key) {
    const { body, signature } = JSON.parse(readFileSync(path, 'utf8'));
    assert(typeof signature === 'string' && /^[a-f0-9]{64}$/.test(signature) &&
        timingSafeEqual(Buffer.from(signature, 'hex'), Buffer.from(mac(body, key), 'hex')),
    'Recovery record authentication failed');
    return body;
}

function startOf(manifest) {
    const start = manifest.start;
    assert(identifier.test(start.id) && typeof start.position === 'string' &&
        /^\d+$/.test(start.position) && Number.isFinite(Date.parse(start.time)), 'Invalid recovery point');
    return start;
}

export function initializeLedger(ledger, manifest, key, inventoryAnchor = null) {
    const start = startOf(manifest);
    const initialized = ledger(`INSERT INTO bento_external.stream (id, manifest, start_position, inventory_anchor)
        VALUES (${sql(start.id)}, ${sql(mac(manifest, key))}, ${BigInt(start.position)},
            ${inventoryAnchor === null ? 'NULL' : sql(inventoryAnchor)})
        ON CONFLICT (id) DO UPDATE SET id = EXCLUDED.id
        WHERE stream.manifest = EXCLUDED.manifest AND stream.start_position = EXCLUDED.start_position
          AND stream.inventory_anchor IS NOT DISTINCT FROM EXCLUDED.inventory_anchor AND stream.frozen_at IS NULL
        RETURNING id;`);
    assert(initialized === start.id, 'Stream already belongs to another recovery point or is frozen');
}

export function hasExternalInventoryAnchor(ledger, expected) {
    return ledger(`SELECT EXISTS (SELECT FROM bento_external.stream
        WHERE inventory_anchor = ${sql(expected)} AND armed);`) === 't';
}

export function captureCommitted(source, ledger, manifest, key) {
    const start = startOf(manifest);
    const captureIdentity = source(`SELECT identity FROM public.dblink('service=bento-recovery-ledger',
        ${sql(`SELECT bento_external.identity(${sql(start.id)})`)}) AS r(identity uuid);`);
    assert(identifier.test(captureIdentity), 'Source capture endpoint has no matching stream');
    // Keep bigint positions as PostgreSQL values. Only the exact admitted payload
    // from a committed source row can clear an outstanding ticket.
    const committed = source(`
        SELECT CASE WHEN (SELECT id FROM bento_recovery.cursor) = ${sql(start.id)}::uuid
            AND (SELECT count(*) FROM pg_trigger WHERE tgenabled = 'A' AND (
                (tgrelid = 'bento_recovery.event'::regclass AND tgname = 'admit_external'
                    AND tgfoid = 'bento_recovery.admit_external()'::regprocedure)
                OR (tgrelid IN ('bento_member_revocations'::regclass, 'bento_member_admissions'::regclass,
                    'bento_member_roles'::regclass, 'workspace_member_exit'::regclass,
                    'workspace_destruction_operation'::regclass)
                    AND ((tgname = 'recovery_record' AND tgfoid = 'bento_recovery.record()'::regprocedure)
                        OR (tgname = 'recovery_no_truncate'
                            AND tgfoid = 'bento_recovery.reject_truncate()'::regprocedure))))) = 11
            THEN coalesce(jsonb_agg(CASE WHEN to_jsonb(e)->>'source_xid' IS NULL
                THEN to_jsonb(e) - 'source_xid' ELSE to_jsonb(e) END ORDER BY e.position), '[]'::jsonb) END
        FROM bento_recovery.event e WHERE position > ${BigInt(start.position)};
    `);
    assert(committed.startsWith('['), 'Source journal identity or capture triggers changed');
    ledger(`BEGIN;
        SET LOCAL synchronous_commit = on;
        SELECT 1 / (EXISTS (SELECT 1 FROM bento_external.stream
            WHERE id = ${sql(start.id)} AND manifest = ${sql(mac(manifest, key))}
              AND capture_identity = ${sql(captureIdentity)} AND frozen_at IS NULL FOR UPDATE))::integer;
        WITH committed AS (SELECT value FROM jsonb_array_elements(${sql(committed)}::jsonb)),
        confirmed AS (
            UPDATE bento_external.event e SET confirmed = true FROM committed c
            WHERE e.stream_id = ${sql(start.id)} AND e.payload = c.value
              AND NOT e.aborted AND e.position = (c.value->>'position')::bigint
              AND e.ticket = (c.value->>'external_ticket')::uuid RETURNING e.ticket
        )
        SELECT 1 / ((SELECT count(*) FROM confirmed) = (SELECT count(*) FROM committed))::integer;
        UPDATE bento_external.stream SET armed = true WHERE id = ${sql(start.id)};
        COMMIT;`);
}

// Aborted top-level transactions are provable even while the source is live.
// In-progress, aged-out and committed transactions without an exact journal
// match remain unresolved, including ambiguous savepoint rollbacks.
export function reconcileTransactions(source, ledger, manifest, key) {
    captureCommitted(source, ledger, manifest, key);
    const { id } = startOf(manifest);
    const pending = ledger(`SELECT coalesce(jsonb_agg(jsonb_build_object(
        'ticket', ticket, 'xid', payload->>'source_xid')), '[]'::jsonb)
        FROM bento_external.event WHERE stream_id = ${sql(id)} AND NOT confirmed AND NOT aborted;`);
    const outcomes = source(`SELECT coalesce(jsonb_agg(value->>'ticket'), '[]'::jsonb)
        FROM jsonb_array_elements(${sql(pending)}::jsonb)
        WHERE pg_xact_status((value->>'xid')::xid8) = 'aborted';`);
    return JSON.parse(ledger(`BEGIN;
        SET LOCAL synchronous_commit = on;
        SELECT 1 / (EXISTS (SELECT FROM bento_external.stream WHERE id = ${sql(id)}
            AND manifest = ${sql(mac(manifest, key))} AND frozen_at IS NULL FOR UPDATE))::integer;
        UPDATE bento_external.event SET aborted = true
        WHERE stream_id = ${sql(id)} AND NOT confirmed
          AND ticket IN (SELECT value::uuid FROM jsonb_array_elements_text(${sql(outcomes)}::jsonb));
        SELECT jsonb_build_object('committed', count(*) FILTER (WHERE confirmed),
            'rolledBack', count(*) FILTER (WHERE aborted),
            'unknown', count(*) FILTER (WHERE NOT confirmed AND NOT aborted))
        FROM bento_external.event WHERE stream_id = ${sql(id)};
        COMMIT;`).split('\n').at(-1));
}

export function promoteRecoveryPoint(source, ledger, previous, next, key, inventoryAnchor) {
    const prior = startOf(previous);
    const point = startOf(next);
    const binding = mac(next, key);
    assert(point.id === prior.id && BigInt(point.position) >= BigInt(prior.position) &&
        Date.parse(point.time) > Date.parse(prior.time), 'Recovery point does not follow its predecessor');
    assert(source('SELECT position FROM bento_recovery.cursor') === point.position,
        'Source journal has advanced beyond the candidate recovery point');
    const active = ledger(`SELECT manifest FROM bento_external.stream WHERE id = ${sql(point.id)}
        AND armed AND frozen_at IS NULL;`);
    const isRetry = active === binding;
    const report = reconcileTransactions(source, ledger, isRetry ? next : previous, key);
    assert(report.unknown === 0, 'Unresolved source transactions block promotion');
    ledger(`BEGIN;
        SET LOCAL synchronous_commit = on;
        SELECT 1 / (EXISTS (SELECT FROM bento_external.stream WHERE id = ${sql(point.id)}
            AND armed AND frozen_at IS NULL AND manifest = ${sql(isRetry ? binding : mac(previous, key))}
            AND (${!isRetry} OR EXISTS (SELECT FROM bento_external.recovery_point
                WHERE stream_id = ${sql(point.id)} AND manifest = ${sql(mac(previous, key))}))
            AND admitted_count = (SELECT count(*) FROM bento_external.event WHERE stream_id = ${sql(point.id)})
            FOR UPDATE))::integer;
        SELECT 1 / (NOT EXISTS (SELECT FROM bento_external.event
            WHERE stream_id = ${sql(point.id)} AND (
                (NOT confirmed AND NOT aborted) OR position > ${BigInt(point.position)} AND NOT aborted)))::integer;
        SELECT 1 / ((SELECT count(*) FROM bento_external.event WHERE stream_id = ${sql(point.id)}
            AND confirmed AND position > ${BigInt(prior.position)} AND position <= ${BigInt(point.position)})
            = ${BigInt(point.position) - BigInt(prior.position)})::integer;
        INSERT INTO bento_external.recovery_point (stream_id, manifest, position, inventory_anchor)
        SELECT id, manifest, start_position, inventory_anchor FROM bento_external.stream
        WHERE id = ${sql(point.id)} AND NOT ${isRetry} ON CONFLICT (stream_id, manifest) DO NOTHING;
        UPDATE bento_external.stream SET manifest = ${sql(binding)}, start_position = ${BigInt(point.position)},
            inventory_anchor = ${sql(inventoryAnchor)}
        WHERE id = ${sql(point.id)} AND (manifest <> ${sql(binding)} OR inventory_anchor = ${sql(inventoryAnchor)});
        SELECT 1 / (EXISTS (SELECT FROM bento_external.stream WHERE id = ${sql(point.id)}
            AND inventory_anchor = ${sql(inventoryAnchor)} AND manifest = ${sql(binding)}))::integer;
        COMMIT;`);
}

export function verifyExternalRecord(manifest, record, key) {
    const start = startOf(manifest);
    assert(record?.manifest === mac(manifest, key) && record.head.id === start.id &&
        Date.parse(record.head.time) >= Date.parse(start.time), 'External record binding mismatch');
    let position = BigInt(start.position);
    const destruction = new Map();
    for (const event of record.events) {
        assert(event.position === String(++position) && identifier.test(event.external_ticket),
            'External record has a coverage gap');
        if (event.relation === 'workspace_destruction_operation') {
            const details = event.destruction;
            assert(event.current?.workspace_id && details?.operation?.workspace_id === event.current?.workspace_id &&
                details?.confirmation?.workspace_id === event.current?.workspace_id &&
                details?.request?.workspace_id === event.current?.workspace_id,
            'External destruction record is incomplete');
            destruction.set(event.current.workspace_id, details);
        }
    }
    assert(record.head.position === String(position), 'External record does not reach the frozen position');
    return { manifest: record.manifest, head: record.head, events: record.events,
        destructionRecords: [...destruction] };
}

export function freezeExternalRecord(ledger, manifest, key) {
    const start = startOf(manifest);
    const binding = mac(manifest, key);
    // This commits even if subsequent verification rejects the record. Neither
    // source admission nor collector confirmation can pass the frozen row.
    ledger(`BEGIN;
        SET LOCAL synchronous_commit = on;
        UPDATE bento_external.stream SET frozen_at = coalesce(frozen_at, clock_timestamp())
        WHERE id = ${sql(start.id)} AND manifest = ${sql(binding)};
        COMMIT;`);
    const evidence = ledger(`
        SELECT jsonb_build_object('manifest', s.manifest,
            'head', jsonb_build_object('id', s.id, 'time', s.frozen_at,
                'position', coalesce(max(e.position), s.start_position)::text),
            'events', coalesce(jsonb_agg(e.payload || jsonb_build_object('position', e.position::text)
                ORDER BY e.position) FILTER (WHERE e.position IS NOT NULL), '[]'::jsonb))
        FROM bento_external.stream s LEFT JOIN bento_external.event e ON e.stream_id = s.id
            AND e.confirmed AND e.position > s.start_position
        WHERE s.id = ${sql(start.id)} AND s.manifest = ${sql(binding)} AND s.frozen_at IS NOT NULL AND s.armed
          AND s.admitted_count = (SELECT count(*) FROM bento_external.event a WHERE a.stream_id = s.id)
          AND NOT EXISTS (SELECT FROM bento_external.event a WHERE a.stream_id = s.id
            AND NOT a.confirmed AND NOT a.aborted)
        GROUP BY s.id;`);
    assert(evidence, 'External record is missing, mismatched or has unresolved tickets');
    return verifyExternalRecord(manifest, JSON.parse(evidence), key);
}

function postgres(service) {
    return input => execFileSync('psql', ['-XqAt', '-w', '-v', 'ON_ERROR_STOP=1',
        '-d', 'service=' + service], { input: 'SET standard_conforming_strings = on;\n' + input,
        encoding: 'utf8', timeout: 120_000, maxBuffer: 32 * 1024 * 1024,
        stdio: ['pipe', 'pipe', 'pipe'] }).trim();
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
    const [action, manifestPath, keyPath, output] = process.argv.slice(2);
    try {
        assert(['init', 'capture', 'reconcile', 'freeze'].includes(action) && manifestPath && keyPath &&
            (action !== 'freeze' || output),
        'Usage: external-record.mjs init|capture|reconcile|freeze MANIFEST KEY [CUTOVER_OUTPUT]');
        const key = readFileSync(keyPath);
        assert(key.length >= 32, 'Recovery signing key must contain at least 32 bytes');
        const manifest = readAuthenticated(manifestPath, key);
        const ledger = postgres('bento-recovery-operator');
        if (action === 'init') initializeLedger(ledger, manifest, key);
        if (action === 'capture') captureCommitted(postgres('bento-recovery-source'), ledger, manifest, key);
        if (action === 'reconcile') console.log(JSON.stringify(
            reconcileTransactions(postgres('bento-recovery-source'), ledger, manifest, key)));
        if (action === 'freeze') {
            const body = freezeExternalRecord(ledger, manifest, key);
            try {
                writeFileSync(output, JSON.stringify({ body, signature: mac(body, key) }) + '\n',
                    { flag: 'wx', mode: 0o600 });
            } catch (error) {
                if (error.code !== 'EEXIST') throw error;
                assert.deepEqual(readAuthenticated(output, key), body, 'Existing cutover evidence differs from the sealed ledger');
            }
        }
    } catch (error) {
        console.error(error instanceof assert.AssertionError ? error.message : 'External recovery record unavailable');
        process.exitCode = 1;
    }
}
