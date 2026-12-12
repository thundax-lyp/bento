import { createHash, randomUUID } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';

export async function writeWorkspacePdf(account, origin, source, input, status, check, timeout) {
    const query = new URLSearchParams({ name: source.name, sha256: source.sha256 });
    const upload = () => account.context.request.post(origin + '/api/bento/workspace-pdf?' + query, {
        headers: { Origin: origin, 'Content-Type': 'application/pdf' }, data: input, maxRedirects: 0, timeout,
    });
    let response = await upload();
    const ambiguous = response.status() === 502;
    if (ambiguous) {
        // The normal import endpoint recognizes a replay of the same bytes and name.
        await response.dispose();
        await delay(250);
        response = await upload();
    }
    status(response.status(), ambiguous ? [200, 201] : [201]);
    const saved = await response.json();
    check(saved.path === source.path && saved.bytes === source.bytes && saved.sha256 === source.sha256,
        'Authenticated DSH PDF import receipt differs from source');
}

async function nativeRpc(account, origin, method, args, status, check, timeout) {
    const rpcId = randomUUID();
    const response = await account.context.request.post(origin + '/api/' + method, {
        headers: { Origin: origin },
        data: { type: 'client-request', rpcId, method, payload: { args } },
        maxRedirects: 0, timeout,
    });
    status(response.status(), [200]);
    const contentType = response.headers()['content-type'];
    const parts = contentType?.startsWith('multipart/form-data')
        ? await new Response(await response.body(), { headers: { 'Content-Type': contentType } }).formData() : null;
    const envelope = parts ? JSON.parse(parts.get('metadata')) : await response.json();
    check(envelope.rpcId === rpcId && envelope.result?.ok, 'Native DSH ' + method + ' failed');
    return { value: envelope.result.value, attachments: envelope.attachments, parts };
}

export async function readWorkspacePdf(account, origin, source, status, check, timeout) {
    const sessionId = 'session-' + randomUUID();
    const created = await nativeRpc(account, origin, 'session/create', {
        request: { cwd: '/workspace', sessionId },
    }, status, check, timeout);
    check(created.value.sessionId === sessionId, 'Native DSH did not create the requested file reader session');
    const { value, attachments, parts } = await nativeRpc(account, origin, 'workspaceFiles/readBytes', {
        workspaceFileScopeId: sessionId, path: source.path, options: {},
    }, status, check, timeout);
    const attachment = attachments?.find(item => item.codec === 'bytes' && item.path?.length === 1 && item.path[0] === 'data');
    const blob = attachment && parts?.get(attachment.part);
    check(blob instanceof Blob && blob.size === source.bytes && value.absolutePath === source.path &&
        value.offset === 0 && value.eof === true, 'Native DSH returned different PDF metadata');
    const sha256 = createHash('sha256').update(Buffer.from(await blob.arrayBuffer())).digest('hex');
    check(sha256 === source.sha256, 'Native DSH read back different PDF bytes');
    return { bytes: blob.size, sha256 };
}

export function destructionFlow({ portal, status, check, timeout }) {
    const reason = 'BEN-10-01 isolated online destruction';
    let requestId;
    async function post(session, path, data, expected, key) {
        const headers = { Origin: portal };
        if (key) headers['Idempotency-Key'] = key;
        const response = await session.request.post(portal + path, { headers, data });
        status(response.status(), [expected]);
        return response;
    }
    async function read(session, path) {
        const response = await session.request.get(portal + path);
        status(response.status(), [200]);
        return response.json();
    }
    return {
        async createDshData(account, origin) {
            const marker = 'ben1001-' + randomUUID();
            const filename = marker + '.txt';
            const attachment = Buffer.from('DSH attachment ' + marker);
            const sha256 = createHash('sha256').update(attachment).digest('hex');
            const rpc = async (method, args) => (await nativeRpc(account, origin, method, args, status, check, timeout)).value;
            const { sessionId } = await rpc('session/create', { request: {} });
            check(/^session-[a-f0-9-]{36}$/.test(sessionId), 'Native DSH did not create a session');
            const { receiptId, file } = await rpc('fileUploads/upload', {
                agentId: sessionId, request: { name: filename, data: attachment.toString('base64') },
            });
            check(receiptId && file?.attachmentId === 'sha256:' + sha256 && file.name === filename &&
                file.bytes === attachment.length, 'Native DSH did not store the attachment');
            const prompt = await rpc('session/prompt', {
                request: { sessionId, requestId: randomUUID(), mode: 'queue',
                    content: [{ type: 'text', text: marker }, { type: 'file', receiptId }] },
            });
            check(prompt.accepted, 'Native DSH did not accept the prompt and attachment');
            const { namespaces } = await rpc('settings/describe', {});
            const settings = namespaces.find(item => item.ns === 'ui-theme');
            check(settings && Number.isInteger(settings.revision), 'Native DSH theme settings unavailable');
            const updated = await rpc('settings/update', {
                ns: 'ui-theme', patch: { textFontFamily: marker }, expectedRevision: settings.revision,
            });
            check(updated.user?.textFontFamily === marker, 'Native DSH did not save the config marker');
            const deadline = Date.now() + timeout;
            while (Date.now() < deadline) {
                const history = await rpc('session/events', { request: { address: { kind: 'session', sessionId } } });
                const events = JSON.stringify(history);
                if (events.includes(marker) && events.includes(file.attachmentId)) {
                    return { marker, sessionId, filename, sha256 };
                }
                await delay(250);
            }
            check(false, 'Native DSH history did not contain the prompt and attachment');
        },
        async request(member, workspaceId) {
            const path = '/api/v1/workspaces/' + workspaceId + '/destruction-requests';
            const response = await post(member, path, { reason }, 201, randomUUID());
            const result = await response.json();
            requestId = result.requestId;
            check(requestId && result.workspaceId === workspaceId && result.status === 'submitted' &&
                response.headers().location === path + '/' + requestId, 'Unexpected destruction request receipt');
            const stored = await read(member, response.headers().location);
            check(stored.requestId === requestId && stored.workspaceId === workspaceId && stored.reason === reason,
                'Destruction request readback did not match');
            await post(member, '/api/v1/ops/workspaces/' + workspaceId + '/destroy',
                { confirmationId: randomUUID(), reason }, 403, randomUUID());
            return { requestId, workspaceId, directDestructionStatus: 403 };
        },
        async destroy(operator, workspaceId, memberId, onLocked) {
            const path = '/api/v1/ops/workspaces/' + workspaceId;
            const approval = await post(operator, path + '/destruction-confirmations', {
                requestId, memberId, scope: 'workspace_and_dsh', backupPolicy: 'retain_separately',
            }, 201);
            const { confirmationId } = await approval.json();
            check(confirmationId, 'Destruction confirmation did not return an ID');
            const key = randomUUID();
            const response = await post(operator, path + '/destroy', { confirmationId, reason }, 202, key);
            const { operationId, workspaceState, onlineDeletion } = await response.json();
            const operationPath = '/api/v1/operations/' + operationId;
            check(operationId && response.headers().location === operationPath &&
                workspaceState === 'destruction_locked' && onlineDeletion === 'pending_confirmation',
                'Destruction did not persist the initial lock');
            const lockChecks = onLocked ? await onLocked(operationPath) : undefined;
            let result;
            const deadline = Date.now() + timeout;
            do {
                result = await read(operator, operationPath);
                check(result.operationId === operationId && result.kind === 'destroy' &&
                    result.backupState === 'pending_confirmation',
                    'Destruction changed operation or backup status');
                if (result.onlineDeletion === 'confirmed' && result.storageReclamation === 'confirmed' &&
                    result.capacityRecovery === 'confirmed') break;
                await delay(500);
            } while (Date.now() < deadline);
            check(result.onlineDeletion === 'confirmed' && result.storageReclamation === 'confirmed' &&
                result.capacityRecovery === 'confirmed' && result.capacityRecoveryBasis === 'hostpath_allocation_released' &&
                Number.isFinite(Date.parse(result.capacityRecoveredAt)),
                'Online deletion, CSI reclamation and original HostPath allocation release were not confirmed');
            check(result.status === 'succeeded' && result.workspaceState === 'destroyed', 'Unexpected destruction terminal state');
            const replay = await post(operator, path + '/destroy', { confirmationId, reason }, 202, key);
            const replayResult = await replay.json();
            const stored = await read(operator, operationPath);
            check(replay.headers().location === operationPath && replayResult.operationId === operationId &&
                stored.capacityRecovery === 'confirmed' && stored.capacityRecoveryBasis === result.capacityRecoveryBasis &&
                stored.capacityRecoveredAt === result.capacityRecoveredAt, 'Replay changed the original operation or capacity credit');
            return { requestId, confirmationId, ...result, replayOperationId: replayResult.operationId, lockChecks };
        },
        async verifyDisposition(operator, audit, retrieval, lockChecks) {
            const path = '/api/v1/ops/workspaces/' + audit.workspaceId + '/disposition';
            const result = await read(operator, path);
            const { destruction, lastObservedAt } = result;
            check(result.workspaceId === audit.workspaceId && result.memberId === audit.memberId &&
                result.workspaceState === 'destroyed' && result.binding?.volume === audit.pvcUid + '/' + audit.pvUid &&
                result.exit?.operationId === audit.exitId && result.exit.writeReleased === true &&
                destruction?.operationId === audit.operationId && destruction.onlineDeletion === 'confirmed' &&
                destruction.storageReclamation === 'confirmed' && destruction.capacityRecovery === 'confirmed' &&
                destruction.capacityRecoveryBasis === audit.capacity.Basis &&
                Date.parse(destruction.capacityRecoveredAt) === Date.parse(audit.capacity.ObservedAt) &&
                destruction.backupState === 'pending_confirmation' &&
                result.operations.some(item => item.kind === 'destroy' && item.operationId === audit.operationId &&
                    item.actorId === audit.operatorId), 'Disposition does not match the original destruction audit');
            if (retrieval) {
                const copy = result.operations.find(item => item.operationId === retrieval.operationId);
                check(copy?.kind === 'retrieval' && copy.actorId === audit.operatorId && copy.exitOperationId === audit.exitId &&
                    copy.claims?.some(item => item.claimId === retrieval.claimId && item.outcome === 'server_write_completed') &&
                    copy.claims.some(item => item.claimId === lockChecks.deniedClaimId && item.outcome === 'eligibility_denied'),
                'Disposition does not preserve both retrieval claims on the original exit');
            }
            const newest = Math.max(...[audit.writeReleaseConfirmedAt, audit.onlineDeletedAt, audit.csi.CompletedAt, audit.capacity.ObservedAt].map(Date.parse));
            check(Date.parse(lastObservedAt) === newest, 'Disposition timestamp does not match the latest durable observation');
            return lastObservedAt;
        },
    };
}
