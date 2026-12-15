import assert from 'node:assert/strict';
const literal = value => "'" + String(value).replaceAll("'", "''") + "'";

export function replayRecord(table, record) {
    const payload = literal(JSON.stringify(record)) + '::jsonb';
    return `INSERT INTO ${table} SELECT * FROM jsonb_populate_record(NULL::${table}, ${payload})
     ON CONFLICT DO NOTHING;
     SELECT 1 / (EXISTS (SELECT 1 FROM ${table} t WHERE to_jsonb(t) = ${payload}))::integer;`;
}

export function replayDestruction(row, records) {
    const { operation, confirmation, request } = records;
    assert(operation.workspace_id === row.workspace_id && operation.online_deleted_at &&
        confirmation.workspace_id === row.workspace_id && request.workspace_id === row.workspace_id &&
        confirmation.request_id === request.request_id && confirmation.member_id === row.member_id &&
        confirmation.allocation_key === row.allocation_key && confirmation.template === row.template &&
        confirmation.instance === row.instance && confirmation.binding_version === row.version &&
        confirmation.volume === row.volume, 'Destruction evidence does not match the original binding');
    return [
        replayRecord('workspace_destruction_request', request),
        replayRecord('workspace_destruction_confirmation', confirmation),
        replayRecord('workspace_destruction_operation', operation),
    ];
}

// A successful reopen consumes the exact closed binding and preserves the allocation and volume.
// Require both ends from the live source, never infer lineage from an archive's workspace ID alone.
export function replayStanding(row, records, rows) {
    const final = records.confirmation;
    if (row.instance === final.instance && row.version === final.binding_version) return replayDestruction(row, records);
    assert.match(row.close_id, /^[a-f0-9-]{36}$/);
    const proof = rows(`SELECT jsonb_build_object('instance', w.instance, 'version', w.version,
            'close', old.operation_id, 'previousInstance', old.instance, 'previousVersion', old.binding_version,
            'released', old.write_release_confirmed_at, 'resumed', e.resumed_at,
            'reopened', r.accepted_at, 'operation', d.operation_id, 'workspace', w.workspace_id,
            'volume', w.volume, 'member', w.member_id, 'status', r.status)
        FROM workspace_close_operation old
        JOIN workspace_reopen_operation r ON r.close_operation_id=old.operation_id AND r.workspace_id=old.workspace_id
        JOIN workspace_member_exit e ON e.close_operation_id=old.operation_id AND e.workspace_id=old.workspace_id
        JOIN default_workspace w ON w.workspace_id=old.workspace_id
        JOIN workspace_destruction_operation d ON d.workspace_id=w.workspace_id
        JOIN workspace_destruction_confirmation c ON c.confirmation_id=d.confirmation_id
        WHERE old.operation_id=${literal(row.close_id)} AND old.status='succeeded'
        AND old.write_release_confirmed_at IS NOT NULL AND r.status='succeeded'
        AND e.resumed_at IS NOT NULL AND e.member_id=w.member_id
        AND r.accepted_at <= d.accepted_at AND d.operation_id=${literal(records.operation.operation_id)}
        AND d.online_deleted_at IS NOT NULL AND w.released AND w.binding_mismatch_at IS NULL
        AND old.instance=${literal(row.instance)} AND old.binding_version=${literal(row.version)}
        AND (old.member_id,old.allocation_key,old.template,old.volume)=(w.member_id,w.allocation_key,w.template,w.volume)
        AND (w.instance,w.version,w.volume)=(c.instance,c.binding_version,c.volume)`);
    assert.equal(proof.length, 1, 'Missing trusted reopen for archived binding');
    return replayDestruction({ ...row, instance: proof[0].instance, version: proof[0].version }, records);
}

// Only accept a projection obtained over the trusted source link or from the sealed local ledger.
export function replayReplica(row, records, proof) {
    return replayStanding(row, records, () => {
        assert(proof && proof.close === row.close_id && proof.previousInstance === row.instance &&
            proof.previousVersion === row.version && proof.workspace === row.workspace_id &&
            proof.member === row.member_id && proof.volume === row.volume &&
            proof.operation === records.operation.operation_id && proof.status === 'succeeded' &&
            Date.parse(proof.released) <= Date.parse(proof.reopened) &&
            Date.parse(proof.reopened) <= Date.parse(records.operation.accepted_at) &&
            Date.parse(proof.resumed) <= Date.parse(records.operation.accepted_at),
        'Missing trusted reopen for replica binding');
        return [proof];
    });
}
