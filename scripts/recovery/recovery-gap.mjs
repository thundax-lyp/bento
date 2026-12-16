// The independent journal covers authorization events, not file writes.
// Preserve database timestamp precision. Never infer zero loss from an empty journal.
export function recoveryGap(start, head, workspaces) {
    if (!start.id || start.id !== head.id || !(Date.parse(start.time) <= Date.parse(head.time)) ||
        BigInt(start.position) > BigInt(head.position)) {
        throw new Error('Inconsistent recovery interval');
    }
    return {
        afterRecoveryPoint: start.time,
        throughFence: head.time,
        workspaces,
        scope: ['workspace_files', 'dsh_persistent_data', 'platform_changes_outside_replay'],
        exactChanges: 'unknown',
    };
}
