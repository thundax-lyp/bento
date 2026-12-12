import assert from 'node:assert/strict';
import { execFile, spawnSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const [configPath, mode, ...args] = process.argv.slice(2);
const id = /^[A-Za-z0-9_-]{1,128}$/;
const proofName = /^bento-a03-[a-f0-9-]{36}\.pdf$/;

async function run(command, args, options = {}) {
    const { stdout } = await exec(command, args, { timeout: 15_000, maxBuffer: 2 ** 20, ...options });
    return stdout;
}

async function readExitAudit(config, exitOperationId, workspaceId, instanceId, pvcUid, pvUid, includeResult = true) {
    assert([exitOperationId, workspaceId, instanceId, pvcUid, pvUid].every(value => id.test(value ?? '')));
    const dsn = process.env[config.databaseEnv];
    assert(dsn, 'Missing isolated read-only database DSN');
    // All interpolated parameters are validated identifiers. The join follows the
    // persisted association between the exit and its separate close operation.
    const sql = `SELECT json_build_object(
        'OperationID', c.operation_id, 'WorkspaceID', c.workspace_id, 'MemberID', c.member_id,
        'Key', c.allocation_key, 'Template', c.template, 'Instance', c.instance,
        'BindingVersion', c.binding_version, 'Volume', c.volume${includeResult ?
        ", 'ActorID', e.actor_id, 'Status', c.status, 'ConfirmedAt', c.write_release_confirmed_at" : ''})
        FROM workspace_member_exit e JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id
        WHERE e.operation_id = '${exitOperationId}' AND e.workspace_id = '${workspaceId}'
          AND c.workspace_id = e.workspace_id AND c.instance = '${instanceId}'
          AND c.volume = '${pvcUid}/${pvUid}' AND c.idempotency_key = 'exit:${exitOperationId}'`;
    const row = (await run('psql', ['-XAtw', '-d', dsn, '-v', 'ON_ERROR_STOP=1', '-c', sql], {
        env: { ...process.env, PGOPTIONS: '-c default_transaction_read_only=on' },
    })).trim();
    return row && JSON.parse(row);
}

async function confirmFence(config, ...binding) {
    const [exitOperationId, workspaceId, instanceId, pvcUid, pvUid] = binding;
    const target = await readExitAudit(config, ...binding, false);
    const closeOperationId = target?.OperationID;
    assert(typeof closeOperationId === 'string' && id.test(closeOperationId), 'No exact persisted close operation for this exit binding');
    const script = new URL('./ben-a02-kubernetes.mjs', import.meta.url);
    const publish = config.isolatedObserverCommand;
    if (publish) {
        assert(Array.isArray(publish) && publish.length > 0 && publish.every(value => typeof value === 'string' && value),
            'Invalid isolated observer command');
    }
    const deadline = Date.now() + 90_000;
    while (Date.now() < deadline) {
        try {
            const receipt = JSON.parse(await run(process.execPath, [
                fileURLToPath(script), config.bindingConfig, 'fence', workspaceId, closeOperationId, instanceId, pvcUid, pvUid,
            ]));
            return { ...receipt, exitOperationId };
        } catch (error) {
            if (Date.now() >= deadline) throw error;
            if (publish) spawnSync(publish[0], publish.slice(1), {
                input: JSON.stringify(target), timeout: 25_000, stdio: ['pipe', 'ignore', 'ignore'],
            });
            await delay(750);
        }
    }
    throw Error('Trusted runtime and CSI receipt never arrived');
}

async function readRetainedFile(config, workspaceId, instanceId, pvcUid, pvUid, name, ...dshArgs) {
    assert([workspaceId, instanceId, pvcUid, pvUid].every(value => id.test(value ?? '')));
    assert(proofName.test(name ?? ''), 'Expected a generated acceptance PDF name');
    const [marker, sessionId, filename, attachmentHash] = dshArgs;
    if (dshArgs.length) {
        assert(dshArgs.length === 4 && /^ben1001-[a-f0-9-]{36}$/.test(marker) &&
            /^session-[a-f0-9-]{36}$/.test(sessionId) && filename === marker + '.txt' &&
            /^[a-f0-9]{64}$/.test(attachmentHash), 'Invalid native DSH fixture identifiers');
    }
    const { kubeconfig, context, namespace, readerImage } = config;
    assert([kubeconfig, context, namespace, readerImage].every(value => typeof value === 'string' && value),
        'Configure an explicit kubeconfig, context, namespace and fixture reader image');

    const kube = (...args) => run('kubectl', [
        '--kubeconfig', kubeconfig, '--context', context, '--namespace', namespace, '--request-timeout=12s', ...args,
    ]);
    const get = async (...args) => JSON.parse(await kube('get', ...args, '-o', 'json'));
    const claimName = 'workspace-' + createHash('sha256').update(workspaceId).digest('hex').slice(0, 32);
    const verifyBinding = async () => {
        const claim = await get('pvc', claimName);
        assert(claim.metadata.uid === pvcUid && !claim.metadata.deletionTimestamp && claim.status.phase === 'Bound' &&
            claim.spec.accessModes.includes('ReadWriteOncePod'), 'Original bound Workspace PVC changed');
        const pv = await get('pv', claim.spec.volumeName);
        assert(pv.metadata.uid === pvUid && !pv.metadata.deletionTimestamp && pv.status.phase === 'Bound' &&
            pv.spec.claimRef.uid === pvcUid && pv.spec.claimRef.name === claimName &&
            pv.spec.claimRef.namespace === namespace && pv.spec.csi?.volumeHandle,
            'Original bound Workspace CSI PV changed');
        const pods = await get('pods');
        assert(!pods.items.some(pod => pod.metadata.uid === instanceId ||
            pod.spec.volumes?.some(volume => volume.persistentVolumeClaim?.claimName === claimName &&
                !volume.persistentVolumeClaim.readOnly)), 'An old or write-capable Pod still references the retained volume');
    };
    await verifyBinding();

    const podName = 'ben-a03-read-' + randomUUID();
    const script = `
        set -eu
        awk '$5 == "/proof" && $6 ~ /(^|,)ro(,|$)/ { found=1 } END { exit !found }' /proc/self/mountinfo
        file="/proof/$1"
        test -f "$file" && test ! -L "$file"
        bytes=$(wc -c < "$file")
        test "$bytes" -le 65536
        printf '%s\\n' "$bytes"
        sha256sum "$file" | awk '{print $1}'
        if [ "$#" -gt 1 ]; then
            root=/proof/.dsh
            set -- "$2" "$3" "$4" "$5"
            history="$root/sessions/--workspace--/$2/session.v4.jsonl.zstd"
            prefix=$(printf '%s' "$4" | cut -c 1-2)
            attachment="$root/attachments/v1/files/$prefix/$4/$3"
            config="$root/profiles/web/cordis.patch.yml"
            for artifact in "$history" "$attachment" "$config"; do
                test -s "$artifact" && test ! -L "$artifact"
                test "$(wc -c < "$artifact")" -le 131072
                sha256sum "$artifact" | awk '{print $1}'
            done
            grep -Fq -- "$1" "$config"
            base64 "$history" | tr -d '\\n'
            printf '\\n'
        fi
    `;
    const pod = {
        apiVersion: 'v1', kind: 'Pod',
        metadata: { name: podName, namespace, labels: { 'bento.so/acceptance': 'ben-a03' } },
        spec: {
            restartPolicy: 'Never', activeDeadlineSeconds: 80, automountServiceAccountToken: false,
            securityContext: { runAsUser: 0, seccompProfile: { type: 'RuntimeDefault' } },
            containers: [{
                name: 'reader', image: readerImage, imagePullPolicy: 'IfNotPresent',
                command: ['sh', '-c', script, 'proof', name, ...dshArgs],
                securityContext: { allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: { drop: ['ALL'] } },
                volumeMounts: [{ name: 'retained', mountPath: '/proof', readOnly: true }],
            }],
            volumes: [{ name: 'retained', persistentVolumeClaim: { claimName, readOnly: true } }],
        },
    };
    // Pass the manifest on stdin without a shell pipeline or a local artifact.
    let created = false;
    try {
        const create = spawnSync('kubectl', [
            '--kubeconfig', kubeconfig, '--context', context, '--namespace', namespace, '--request-timeout=12s',
            'create', '-f', '-',
        ], { input: JSON.stringify(pod), encoding: 'utf8', timeout: 15_000 });
        assert.equal(create.status, 0, 'Unable to create the isolated retained-file reader Pod');
        created = true;
        const deadline = Date.now() + 90_000;
        let succeeded = false;
        while (!succeeded && Date.now() < deadline) {
            const { status } = await get('pod', podName);
            assert(status.phase !== 'Failed', 'Read-only file probe failed in the isolated cluster');
            succeeded = status.phase === 'Succeeded';
            if (!succeeded) await delay(500);
        }
        assert(succeeded, 'Timed out waiting for the read-only file probe');
        const [size, sha256, history, attachment, patch, historyBody] = (await kube('logs', podName)).trim().split(/\s+/);
        assert(/^\d+$/.test(size) && /^[a-f0-9]{64}$/.test(sha256), 'Invalid read-only file proof');
        let dsh;
        if (dshArgs.length) {
            assert(attachment === attachmentHash && [history, patch].every(value => /^[a-f0-9]{64}$/.test(value ?? '')),
                'Original volume did not contain the expected DSH attachment, history and config');
            const raw = Buffer.from(historyBody, 'base64');
            assert.equal(createHash('sha256').update(raw).digest('hex'), history, 'DSH history checksum mismatch');
            const decoded = spawnSync('zstd', ['-dc'], { input: raw, timeout: 5000, maxBuffer: 2 ** 20 });
            assert(decoded.status === 0 && decoded.stdout.includes(marker) && decoded.stdout.includes(attachmentHash),
                'Original session log does not contain the prompt and attachment reference');
            dsh = { history, attachment, config: patch };
        }
        await verifyBinding();
        return { workspaceId, instanceId, pvcUid, pvUid, bytes: Number(size), sha256, readOnly: true, dsh };
    } finally {
        if (created) await kube('delete', 'pod', podName, '--wait=true', '--timeout=10s');
    }
}

async function readDestructionAudit(config, workspaceId, instanceId, pvcUid, pvUid, volumeHandle,
    exitId, closeId, requestId, confirmationId, operationId, memberId) {
    assert([workspaceId, instanceId, pvcUid, pvUid, volumeHandle, exitId, closeId,
        requestId, confirmationId, operationId, memberId].every(value => id.test(value ?? '')),
        'Invalid destruction audit identifiers');
    const dsn = process.env[config.databaseEnv];
    assert(dsn, 'Missing isolated read-only database DSN');
    const sql = `SELECT json_build_object(
        'operationId', o.operation_id, 'operatorId', o.actor_id, 'memberId', d.member_id,
        'workspaceId', o.workspace_id, 'exitId', e.operation_id, 'closeId', e.close_operation_id,
        'requestId', r.request_id, 'confirmationId', d.confirmation_id, 'pvName', o.target->>'PVName',
        'requestedAt', r.created_at, 'confirmedAt', d.created_at, 'lockedAt', o.accepted_at,
        'writeReleaseConfirmedAt', c.write_release_confirmed_at,
        'onlineDeletedAt', o.online_deleted_at, 'csi', o.storage_receipt, 'capacity', o.capacity_receipt,
        'capacityCreditCount', (SELECT count(*) FROM workspace_destruction_operation credit
            WHERE credit.capacity_receipt->>'Key' = o.capacity_receipt->>'Key'))
        FROM workspace_destruction_operation o
        JOIN workspace_destruction_confirmation d ON d.confirmation_id = o.confirmation_id
        JOIN workspace_destruction_request r ON r.request_id = d.request_id
        JOIN workspace_member_exit e ON e.workspace_id = o.workspace_id AND e.member_id = d.member_id
        JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id AND c.workspace_id = o.workspace_id
        WHERE o.operation_id = '${operationId}' AND o.workspace_id = '${workspaceId}'
          AND r.request_id = '${requestId}' AND r.applicant_id = '${memberId}' AND r.workspace_id = o.workspace_id
          AND d.confirmation_id = '${confirmationId}' AND d.workspace_id = o.workspace_id
          AND d.member_id = r.applicant_id AND d.actor_id = o.actor_id AND o.actor_id <> d.member_id
          AND d.scope = 'workspace_and_dsh' AND d.backup_policy = 'retain_separately'
          AND e.operation_id = '${exitId}' AND e.close_operation_id = '${closeId}'
          AND c.status = 'succeeded' AND c.write_release_confirmed_at <= o.online_deleted_at
          AND d.instance = '${instanceId}' AND d.volume = '${pvcUid}/${pvUid}'
          AND o.target->>'OperationID' = o.operation_id AND o.target->>'VolumeHandle' = '${volumeHandle}'
          AND o.target#>>'{Released,OperationID}' = e.close_operation_id
          AND o.target#>>'{Released,Instance}' = d.instance AND o.target#>>'{Released,Volume}' = d.volume
          AND o.online_deleted_at IS NOT NULL AND o.storage_receipt->>'OperationID' = o.operation_id
          AND o.storage_receipt->>'PVUID' = '${pvUid}' AND o.storage_receipt->>'VolumeHandle' = '${volumeHandle}'`;
    const row = (await run('psql', ['-XAtw', '-d', dsn, '-v', 'ON_ERROR_STOP=1', '-c', sql], {
        env: { ...process.env, PGOPTIONS: '-c default_transaction_read_only=on' },
    })).trim();
    assert(row, 'Audit did not link destruction, member request, operator confirmation, exit and original storage');
    const proof = JSON.parse(row);
    assert(id.test(proof.pvName ?? '') && proof.csi?.EventID && proof.csi?.CompletedAt, 'Missing original CSI deletion receipt');
    assert(proof.capacityCreditCount === 1 &&
        proof.capacity?.Key === createHash('sha256').update(pvUid).digest('hex') &&
        proof.capacity.Basis === 'hostpath_allocation_released' &&
        proof.capacity.CSIEventID === proof.capacity.CSI?.EventID &&
        proof.capacity.CSI.OperationID === operationId && proof.capacity.CSI.PVUID === pvUid &&
        proof.capacity.CSI.VolumeHandle === volumeHandle &&
        Date.parse(proof.capacity.ObservedAt) >= Date.parse(proof.capacity.CSI.CompletedAt),
        'Missing allocation release observation for the original volume and operation');
    const claim = 'workspace-' + createHash('sha256').update(workspaceId).digest('hex').slice(0, 32);
    for (const resource of [['pvc', claim], ['pv', proof.pvName]]) {
        const result = await run('kubectl', ['--kubeconfig', config.kubeconfig, '--context', config.context,
            '--namespace', config.namespace, 'get', ...resource, '--ignore-not-found', '-o', 'name']);
        assert(!result.trim(), 'Original ' + resource[0] + ' remains after confirmed CSI deletion');
    }
    return { ...proof, pvcUid, pvUid, instanceId, pvcAbsent: true, pvAbsent: true };
}

async function readRetrievalAudit(config, workspaceId) {
    assert(id.test(workspaceId ?? ''), 'Invalid Workspace identifier');
    const dsn = process.env[config.databaseEnv];
    assert(dsn, 'Missing isolated read-only database DSN');
    const sql = `SELECT coalesce(json_agg(row_to_json(audit)), '[]'::json) FROM (
        SELECT r.operation_id, r.exit_operation_id, r.close_operation_id, r.volume, r.actor_id,
            r.ticket_id, r.claimant_verification_ref, r.relative_path, r.reason, r.accepted_at,
            r.job_uid, r.cleanup_status, r.finished_at, r.staging_size, r.staging_sha256, e.actor_id AS exit_actor_id,
            c.instance, c.volume AS close_volume, c.write_release_confirmed_at,
            coalesce((SELECT json_agg(json_build_object(
                'claim_id', q.claim_id, 'actor_id', q.actor_id, 'outcome', q.outcome,
                'authorized_at', q.authorized_at, 'finished_at', q.finished_at))
                FROM workspace_retrieval_claim q WHERE q.operation_id = r.operation_id), '[]'::json) AS claims
        FROM workspace_retrieval_operation r
        LEFT JOIN workspace_member_exit e ON e.operation_id = r.exit_operation_id AND e.workspace_id = r.workspace_id
        LEFT JOIN workspace_close_operation c ON c.operation_id = r.close_operation_id
            AND c.operation_id = e.close_operation_id AND c.workspace_id = r.workspace_id
        WHERE r.workspace_id = '${workspaceId}'
    ) audit`;
    return JSON.parse(await run('psql', ['-XAtw', '-d', dsn, '-v', 'ON_ERROR_STOP=1', '-c', sql], {
        env: { ...process.env, PGOPTIONS: '-c default_transaction_read_only=on' },
    }));
}

try {
    const observers = {
        fence: confirmFence, 'retained-file': readRetainedFile,
        'exit-audit': readExitAudit, 'retrieval-audit': readRetrievalAudit, 'destruction-audit': readDestructionAudit,
    };
    assert(configPath && Object.hasOwn(observers, mode),
        'Use <config.json> fence|retained-file|exit-audit|retrieval-audit|destruction-audit <identifiers>');
    const config = JSON.parse(await readFile(configPath, 'utf8'));
    const proof = await observers[mode](config, ...args);
    process.stdout.write(JSON.stringify(proof) + '\n');
} catch (error) {
    process.stderr.write((error.code === 'ERR_ASSERTION' ? error.message : 'BEN-A03 Kubernetes observation failed') + '\n');
    process.exitCode = 1;
}
