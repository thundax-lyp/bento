import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { promisify } from 'node:util';

const exec = promisify(execFile);

function requireEvidence(condition, reason) {
    if (!condition) throw Object.assign(new Error(reason), { evidenceReason: reason });
}

async function inspect() {
    const [configPath, mode, workspaceId, operationId, instanceId, pvcUid, pvUid] = process.argv.slice(2);
    requireEvidence(configPath && ['binding', 'fence'].includes(mode) && workspaceId,
        'Usage: ben-a02-kubernetes.mjs <config.json> binding|fence <workspaceId> [operationId instanceId pvcUid pvUid]');
    const config = JSON.parse(await readFile(configPath, 'utf8'));
    const { kubeconfig, context, namespace, fenceNamespace } = config;
    requireEvidence([kubeconfig, context, namespace].every(value => typeof value === 'string' && value),
        'Configure explicit kubeconfig, context and namespace');
    async function get(namespace, ...resource) {
        const options = ['--kubeconfig', kubeconfig, '--context', context, '--request-timeout=10s'];
        if (namespace) options.push('--namespace', namespace);
        const { stdout } = await exec('kubectl', [...options, 'get', ...resource, '-o', 'json'], {
            timeout: 12_000, maxBuffer: 2 ** 20,
        });
        return JSON.parse(stdout);
    }
    const name = 'workspace-' + createHash('sha256').update(workspaceId).digest('hex').slice(0, 32);
    const claim = await get(namespace, 'pvc', name);
    requireEvidence(claim.status?.phase === 'Bound' && claim.spec?.volumeName && claim.metadata?.uid &&
        claim.spec.accessModes?.includes('ReadWriteOncePod') && !claim.metadata.deletionTimestamp,
        'Workspace PVC is not a live bound ReadWriteOncePod claim');
    const pv = await get(null, 'pv', claim.spec.volumeName);
    const reference = pv.spec?.claimRef;
    requireEvidence(pv.status?.phase === 'Bound' && pv.metadata?.uid && !pv.metadata.deletionTimestamp &&
        reference?.uid === claim.metadata.uid && reference.name === name && reference.namespace === namespace &&
        pv.spec.csi?.driver && pv.spec.csi?.volumeHandle, 'CSI PV does not match the bound Workspace claim');
    const volume = { pvcUid: claim.metadata.uid, pvUid: pv.metadata.uid };

    const { items: namespacePods } = await get(namespace, 'pods');
    const pods = namespacePods.filter(pod => pod.spec?.volumes?.some(item =>
        item.persistentVolumeClaim?.claimName === name && !item.persistentVolumeClaim.readOnly));
    if (mode === 'binding') {
        requireEvidence(pods.length === 1, 'Expected exactly one Pod with the write-capable Workspace claim');
        const [pod] = pods;
        const dsh = pod.spec.containers?.find(container => container.name === 'dsh');
        const workspace = pod.spec.volumes.find(item => item.persistentVolumeClaim?.claimName === name);
        requireEvidence(pod.metadata?.uid && !pod.metadata.deletionTimestamp &&
            pod.status?.conditions?.some(item => item.type === 'Ready' && item.status === 'True') &&
            dsh?.volumeMounts?.some(mount => mount.name === workspace.name && mount.mountPath === '/workspace' &&
                !mount.readOnly && !mount.subPath && !mount.subPathExpr) &&
            dsh.env?.some(env => env.name === 'DSH_HOME' && env.value === '/workspace/.dsh'),
        'DSH is not ready on the original Workspace mount with persistent DSH Home');
        return {
            workspaceId, ...volume, instanceId: pod.metadata.uid,
            dshStorage: { mountPath: '/workspace', homePath: '/workspace/.dsh' },
        };
    }

    requireEvidence(pods.length === 0, 'A Pod still references the original claim for writing before reopen');
    requireEvidence(fenceNamespace && operationId && instanceId && pvcUid === volume.pvcUid && pvUid === volume.pvUid,
        'Missing close binding or original PVC/PV changed during closure');
    const { items } = await get(fenceNamespace, 'configmaps');
    const matches = items.filter(item => item.metadata?.name?.startsWith('fence-') && item.data?.evidence)
        .map(item => JSON.parse(item.data.evidence))
        .filter(item => item.Target?.OperationID === operationId && item.Target?.WorkspaceID === workspaceId);
    requireEvidence(matches.length === 1, 'Expected one trusted receipt for this close operation');
    const [receipt] = matches;
    const target = receipt.Target;
    const times = [target.RequestedAt, receipt.StorageObservedAt, receipt.ObservedAt].map(value => Date.parse(value));
    requireEvidence(receipt.RuntimeStopped === true && receipt.StorageFenced === true && receipt.Source &&
        target.Instance === instanceId && target.Volume === pvcUid + '/' + pvUid &&
        target.Driver === pv.spec.csi.driver && target.VolumeHandle === pv.spec.csi.volumeHandle && target.NodeUID &&
        times.every(Number.isFinite) && times[0] <= times[1] && times[1] <= times[2],
    'Trusted receipt does not confirm original Pod runtime stop and CSI release');
    return {
        workspaceId, operationId, instanceId, ...volume, driver: target.Driver,
        volumeHandle: target.VolumeHandle, source: receipt.Source, nodeUid: target.NodeUID,
        originalPodAbsent: !namespacePods.some(pod => pod.metadata?.uid === instanceId),
        writeCapablePods: pods.length, runtimeStopped: receipt.RuntimeStopped, storageFenced: receipt.StorageFenced,
        requestedAt: target.RequestedAt, storageObservedAt: receipt.StorageObservedAt, observedAt: receipt.ObservedAt,
    };
}

try {
    process.stdout.write(JSON.stringify(await inspect()) + '\n');
} catch (error) {
    process.stderr.write((error.evidenceReason ?? 'Kubernetes observation failed') + '\n');
    process.exitCode = 1;
}
