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
