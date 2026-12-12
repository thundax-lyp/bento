// BEN-11-02 acceptance utility for the registered isolated recovery fixtures.
import { spawn, execFileSync } from 'node:child_process';
import { createHash, createHmac, timingSafeEqual } from 'node:crypto';
import { createReadStream, createWriteStream, lstatSync, mkdirSync, openSync, readFileSync, readSync, closeSync, realpathSync, statSync, writeFileSync } from 'node:fs';
import { createInterface } from 'node:readline';
import { dirname, join, resolve } from 'node:path';
import { captureCommitted, freezeExternalRecord, hasExternalInventoryAnchor, initializeLedger,
    promoteRecoveryPoint, reconcileTransactions } from './external-record.mjs';
import { recoveryDockerContext, recoveryFixture } from './fixtures.mjs';
import { retentionMedia } from './retention.mjs';
import { pipeline } from 'node:stream/promises';

const fixtureConfig = recoveryFixture();
const { name: worker, subnet, sandboxNode, managedMedia, sourceLoss, port } = fixtureConfig;
const sourceDb = 'bento';
const fencedDb = 'bento_recovery_source';
const targetDb = 'bento_recovery';
const ns = 'bento-sandbox';
const [action, suppliedDirectory, suppliedKey, argument] = process.argv.slice(2);
const docker = ['--context', recoveryDockerContext(fixtureConfig)];
const volumes = '/var/lib/csi-hostpath-data';
const sqlFile = name => readFileSync(new URL(name, import.meta.url), 'utf8');
const sha = value => createHash('sha256').update(value).digest('hex');
const literal = value => "'" + String(value).replaceAll("'", "''") + "'";
const assert = (valid, message) => {
    if (!valid) throw new Error(message);
};

function run(args, input) {
    return execFileSync('docker', [...docker, ...args], {
        input, encoding: 'utf8', timeout: 120_000, maxBuffer: 32 * 1024 * 1024,
    }).trim();
}

async function stream(args, input, output) {
    const child = spawn('docker', [...docker, ...args], {
        stdio: [input ? 'pipe' : 'ignore', output ? 'pipe' : 'inherit', 'inherit'],
    });
    const status = new Promise((done, fail) => {
        child.once('error', fail);
        child.once('close', code => code === 0 ? done() : fail(new Error(`Docker stream exited ${code}`)));
    });
    try {
        await Promise.all([
            status,
            input && pipeline(createReadStream(input), child.stdin),
            output && pipeline(child.stdout, createWriteStream(output, { flags: 'wx', mode: 0o600 })),
        ]);
    } finally {
        child.kill();
    }
}

function postgres(db, sql, vars = []) {
    return run(['exec', '-i', worker + '-db', 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1',
        ...vars, '-U', 'bento', '-d', db], sql);
}

function externalLedger() {
    const name = worker + '-recovery-ledger';
    const state = JSON.parse(run(['inspect', name]))[0];
    assert(state.State.Running && state.Config.Labels['bento.run'] === worker &&
        state.Config.Labels['bento.recovery'] === 'external-ledger' &&
        Object.keys(state.NetworkSettings.Networks).join() === worker, 'Unexpected independent ledger fixture');
    checkMountedVolume(state, 'recovery-ledger', 6, '/var/lib/postgresql/data', 'ledger');
    return sql => run(['exec', '-i', '-u', 'postgres', name, 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1',
        '-U', 'postgres', '-d', 'postgres'], sql);
}

function kube(cluster, ...args) {
    return run(['exec', worker + '-' + cluster, 'kubectl', ...args]);
}

function resources(cluster, ...args) {
    return JSON.parse(kube(cluster, 'get', ...args, '-o', 'json'));
}

function checkMountedVolume(state, role, address, destination, volume) {
    assert(state.NetworkSettings.Networks[worker].IPAddress === subnet + '.' + address &&
        state.Mounts.some(mount => mount.Type === 'volume' && mount.Destination === destination &&
            mount.Name === worker + '-' + volume), `Unexpected ${role} endpoint or data volume`);
}

function fixture() {
    const targetSide = ['seal-external', 'restore', 'open'].includes(action);
    const roles = sourceLoss || fixtureConfig.externalMount ?
        ['db', 'sandbox', 'platform', 'keycloak'] : ['db', 'sandbox', 'platform'];
    if (sourceLoss || fixtureConfig.externalMount) {
        const network = JSON.parse(run(['network', 'inspect', worker]))[0];
        assert(network.Labels['bento.run'] === worker &&
            network.IPAM.Config.some(config => config.Subnet === subnet + '.0/28'),
        'Unexpected source-loss fixture network');
    }
    for (const role of roles) {
        const state = JSON.parse(run(['inspect', worker + '-' + role]))[0];
        assert(state.State.Running && state.Config.Labels['bento.run'] === worker &&
            Object.keys(state.NetworkSettings.Networks).join() === worker, `Unexpected recovery fixture ${role}`);
        if (fixtureConfig.externalMount) {
            const address = { db: 4, sandbox: 3, platform: 2, keycloak: 5 }[role];
            assert(state.NetworkSettings.Networks[worker].IPAddress === subnet + '.' + address,
                'Unexpected external retention fixture endpoint');
        }
        if (!sourceLoss) continue;
        if (role === 'db') {
            const targetMounted = state.Mounts.some(mount => mount.Name === worker + '-target');
            const volume = targetSide || (action === 'reconcile' && targetMounted) ? 'target' : 'source';
            checkMountedVolume(state, role, 4, '/var/lib/postgresql/data', volume);
        } else if (role === 'keycloak') {
            checkMountedVolume(state, role, 5, '/opt/keycloak/data/h2', 'keycloak');
        } else {
            const address = role === 'platform' ? 2 : 3;
            checkMountedVolume(state, role, address, '/var/lib/rancher/k3s', role);
            checkMountedVolume(state, role, address, '/var/lib/kubelet', role + '-kubelet');
            if (role === 'platform') {
                const ingress = state.HostConfig.PortBindings['30443/tcp'] ?? [];
                assert(ingress.length === 1 && ingress[0].HostIp === '127.0.0.1' &&
                    ingress[0].HostPort === String(port), 'Unexpected source-loss fixture ingress');
            }
        }
    }
}

function platformOffline() {
    const deployment = resources('platform', 'deployment', 'bento-server', '-n', 'bento-platform');
    const pods = resources('platform', 'pods', '-A', '-l', 'app.kubernetes.io/name=bento-server');
    assert(deployment.spec.replicas === 0 && pods.items.length === 0, 'Bento Server is not offline');
}

function authority() {
    const config = resources('platform', 'configmap', 'bento-server-config', '-n', 'bento-platform');
    const directory = resources('platform', 'secret', 'bento-admission', '-n', 'bento-platform');
    return {
        platform: resources('platform', 'namespace', 'kube-system').metadata.uid,
        sandbox: resources('sandbox', 'namespace', 'kube-system').metadata.uid,
        config: sha(JSON.stringify(config.data)),
        admission: sha(JSON.stringify(directory.data)),
    };
}

function verifyAuthority(manifest) {
    assert(JSON.stringify(authority()) === JSON.stringify(manifest.authority),
        'Cluster, OIDC or admission configuration differs from the backup');
}

function noWriters() {
    const pods = resources('sandbox', 'pods', '-A').items;
    const attachments = resources('sandbox', 'volumeattachments').items;
    const sandboxes = resources('sandbox', 'sandboxes.agents.x-k8s.io', '-A').items;
    const running = sandboxes.filter(sandbox => sandbox.spec.operatingMode !== 'Suspended');
    const usesWorkspace = spec => spec.volumes?.some(volume =>
        volume.persistentVolumeClaim?.claimName.startsWith('workspace-'));
    const claims = pods.filter(pod => pod.metadata.namespace === ns && usesWorkspace(pod.spec));
    const jobs = resources('sandbox', 'jobs', '-n', ns).items.filter(job => usesWorkspace(job.spec.template.spec));
    const mounts = run(['exec', worker + '-sandbox', 'sh', '-ec', 'cat /proc/1/mountinfo'])
        .split('\n').filter(line => line.includes('/volumes/kubernetes.io~csi/') ||
            line.includes('/volumeDevices/kubernetes.io~csi/'));
    const writers = { sandboxes: running.length, pvcConsumers: claims.length, retrievalJobs: jobs.length,
        attachments: attachments.length, csiMounts: mounts.length };
    assert(Object.values(writers).every(count => count === 0), 'Storage is not quiescent: ' + JSON.stringify(writers));
}

function photograph(db) {
    const pending = JSON.parse(postgres(db, sqlFile('pending.sql')));
    assert(Object.values(pending).every(count => count === 0), 'Unresolved operations: ' + JSON.stringify(pending));
    return JSON.parse(postgres(db, sqlFile('bindings.sql')));
}

function volumeIdentity(row) {
    const claim = 'workspace-' + sha(row.workspace_id).slice(0, 32);
    const name = 'dsh-' + sha(row.allocation_key).slice(0, 32);
    const owner = sha([row.member_id, row.workspace_id, row.allocation_key, row.template].join('\0')).slice(0, 56);
    const pvc = resources('sandbox', 'pvc', claim, '-n', ns);
    const pv = resources('sandbox', 'pv', pvc.spec.volumeName);
    const sandbox = resources('sandbox', 'sandboxes.agents.x-k8s.io', name, '-n', ns);
    const { driver, volumeHandle } = pv.spec.csi;
    const { uid: pvcUID } = pvc.metadata;
    const { uid: pvUID } = pv.metadata;
    const annotations = sandbox.metadata.annotations;
    const stopped = JSON.parse(annotations['bento.so/stop']);
    const version = [sandbox.metadata.uid, annotations['bento.so/reopen']].filter(Boolean).join('/');
    const node = resources('sandbox', 'node', sandboxNode);
    assert(row.released && !row.closing && !row.binding_mismatch_at && row.release_operation &&
        [pvc, pv, sandbox, node].every(resource => !resource.metadata.deletionTimestamp) &&
        pvc.status.phase === 'Bound' && pv.status.phase === 'Bound' &&
        pvc.spec.accessModes.includes('ReadWriteOncePod') &&
        pvc.metadata.labels['bento-owner'] === owner && pv.spec.claimRef.uid === pvcUID &&
        pv.spec.claimRef.name === claim && pv.spec.claimRef.namespace === ns &&
        row.volume === pvcUID + '/' + pvUID && row.version === version &&
        sandbox.metadata.labels['bento-owner'] === owner &&
        sandbox.metadata.labels['bento-pvc'] === pvcUID && sandbox.metadata.labels['bento-pv'] === pvUID &&
        sandbox.spec.operatingMode === 'Suspended' && !annotations['bento.so/destruction'] &&
        driver === 'hostpath.csi.k8s.io' && /^[0-9a-f-]{36}$/.test(volumeHandle) &&
        node.metadata.uid === stopped.NodeUID && stopped.Driver === driver && stopped.VolumeHandle === volumeHandle &&
        stopped.Instance === row.instance && stopped.Operation === row.release_operation &&
        annotations['bento.so/released'] === sha(annotations['bento.so/stop']),
    `Unverified original volume or write release for ${row.workspace_id}`);
    return { pvcUID, pvUID, handle: volumeHandle, nodeUID: node.metadata.uid, version, owner };
}

async function hashFile(path) {
    const hash = createHash('sha256');
    for await (const chunk of createReadStream(path)) hash.update(chunk);
    return hash.digest('hex');
}

function sign(body, key) {
    return createHmac('sha256', key).update(JSON.stringify(body)).digest('hex');
}

function writeSigned(filename, body, key) {
    writeFileSync(filename, JSON.stringify({ body, signature: sign(body, key) }) + '\n', {
        flag: 'wx', mode: 0o600,
    });
}

function readSigned(filename, key) {
    const { body, signature } = JSON.parse(readFileSync(filename));
    assert(/^[0-9a-f]{64}$/.test(signature) &&
        timingSafeEqual(Buffer.from(sign(body, key), 'hex'), Buffer.from(signature, 'hex')),
    'Recovery file authentication failed');
    return body;
}

function cursor(db) {
    assert(postgres(db, `SELECT count(*) FROM pg_trigger
      WHERE tgrelid IN ('bento_member_revocations'::regclass, 'bento_member_admissions'::regclass,
        'bento_member_roles'::regclass, 'workspace_member_exit'::regclass, 'workspace_destruction_operation'::regclass)
      AND tgenabled = 'A' AND ((tgname = 'recovery_record' AND tgfoid = 'bento_recovery.record()'::regprocedure)
        OR (tgname = 'recovery_no_truncate' AND tgfoid = 'bento_recovery.reject_truncate()'::regprocedure))`) === '10',
    'Capture triggers are missing or disabled');
    return JSON.parse(postgres(db, `SELECT to_jsonb(c) || jsonb_build_object(
      'position', position::text, 'time', clock_timestamp()) FROM bento_recovery.cursor c`));
}

const dump = ['exec', worker + '-db', 'pg_dump', '-U', 'bento', '-Fc', '--no-owner',
    '--exclude-schema=bento_recovery', ...(managedMedia ? ['--exclude-table-data=workspace_destruction_backup'] : []), sourceDb];

async function dumpWithoutStaging(directory) {
    const client = spawn('docker', [...docker, 'exec', '-i', worker + '-db', 'psql',
        '-XqAt', '-v', 'ON_ERROR_STOP=1', '-U', 'bento', '-d', sourceDb], { stdio: ['pipe', 'pipe', 'inherit'] });
    const exit = new Promise((resolve, reject) => {
        client.once('error', reject);
        client.once('close', code => code === 0 ? resolve() : reject(new Error('Backup snapshot connection failed')));
    });
    // The snapshot's lifetime is bounded by the dump, even when the export fails.
    exit.catch(() => {});
    const lines = createInterface({ input: client.stdout });
    try {
        client.stdin.write(`BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
          SELECT pg_export_snapshot() WHERE NOT EXISTS (
            SELECT FROM workspace_retrieval_operation WHERE staging_bytes IS NOT NULL);
          SELECT 'end';
        `);
        const first = await lines[Symbol.asyncIterator]().next();
        assert(/^[0-9A-F]{8}-[0-9A-F]{8}-[0-9]+$/.test(first.value ?? ''), 'Backup refused: retrieval staging is present or unverified');
        await stream([...dump, '--snapshot=' + first.value], null, join(directory, 'platform.dump'));
    } finally {
        client.stdin.end('ROLLBACK;\n');
        lines.close();
        await exit;
    }
}
const clearSessions = `
DELETE FROM gateway_connection_slot;
DELETE FROM gateway_grant;
DELETE FROM bento_login_attempts;
DELETE FROM bento_login_sessions;
UPDATE workspace_allocation_admission SET enabled = false;
UPDATE workspace_retrieval_operation SET staging_bytes = NULL, staging_sha256 = NULL, staging_size = NULL
 WHERE staging_bytes IS NOT NULL;`;

async function backup(directory, key) {
    platformOffline();
    noWriters();
    freezeOldDatabase();
    const start = cursor(sourceDb);
    const environment = authority();
    const bindings = photograph(sourceDb);
    const archives = [];
    if (managedMedia) await dumpWithoutStaging(directory);
    else await stream(dump, null, join(directory, 'platform.dump'));
    for (const row of bindings) {
        if (row.destroyed) continue;
        const identity = volumeIdentity(row);
        const file = join(directory, identity.handle + '.tar');
        await stream(['exec', worker + '-sandbox', 'tar', '-C', volumes + '/' + identity.handle, '-cf', '-', '.'], null, file);
        archives.push({ row, identity, sha256: await hashFile(file), tree: volumeTree(identity.handle), bytes: statSync(file).size });
    }
    noWriters();
    platformOffline();
    freezeOldDatabase();
    assert(cursor(sourceDb).position === start.position, 'Authorization changed during backup');
    const manifest = { worker, start, authority: environment, archives, database: await hashFile(join(directory, 'platform.dump')) };
    verifyAuthority(manifest);
    writeSigned(join(directory, 'manifest.json'), manifest, key);
    console.log(JSON.stringify({ recoveryPoint: start, archives: archives.length }));
}

function coverage(manifest, db) {
    const head = cursor(db);
    assert(head.id === manifest.start.id && BigInt(head.position) >= BigInt(manifest.start.position),
        'Source journal identity or coverage changed');
    const events = JSON.parse(postgres(db, `SELECT coalesce(jsonb_agg(
      to_jsonb(e) || jsonb_build_object('position', e.position::text) ORDER BY position), '[]')
      FROM bento_recovery.event e WHERE position > ${BigInt(manifest.start.position)} AND position <= ${BigInt(head.position)}`));
    return { head, events };
}

function verifyCoverage(manifest, { head, events }) {
    assert(head.id === manifest.start.id && Date.parse(head.time) >= Date.parse(manifest.start.time),
        'Trusted cutover does not follow this backup');
    let position = BigInt(manifest.start.position);
    for (const event of events) {
        assert(BigInt(event.position) === ++position, 'Source journal contains a gap');
    }
    assert(position === BigInt(head.position), 'Source journal does not reach the cutover');
}

function destruction(db, workspace) {
    return JSON.parse(postgres(db, `SELECT jsonb_build_object(
      'operation', to_jsonb(d), 'confirmation', to_jsonb(c), 'request', to_jsonb(r))
      FROM workspace_destruction_operation d JOIN workspace_destruction_confirmation c USING (confirmation_id)
      JOIN workspace_destruction_request r USING (request_id) WHERE d.workspace_id = ${literal(workspace)}`));
}

function replayRecord(table, record) {
    const payload = literal(JSON.stringify(record)) + '::jsonb';
    return `INSERT INTO ${table} SELECT * FROM jsonb_populate_record(NULL::${table}, ${payload})
     ON CONFLICT DO NOTHING;
     SELECT 1 / (EXISTS (SELECT 1 FROM ${table} t WHERE to_jsonb(t) = ${payload}))::integer;`;
}

function replayDestruction(row, records) {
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

function restrictAuthorization(manifest, sealed) {
    const blocked = new Set(manifest.archives.filter(({ row }) => row.revoked).map(({ row }) => row.member_id));
    const destroyed = new Set();
    const latestExit = new Map();
    const revocations = new Map();
    for (const event of sealed.events) {
        const { relation, prior, current } = event;
        if (relation === 'workspace_destruction_operation') {
            assert(current?.workspace_id, 'Destruction record was removed');
            destroyed.add(current.workspace_id);
            continue;
        }
        assert(['bento_member_revocations', 'bento_member_admissions', 'bento_member_roles',
            'workspace_member_exit'].includes(relation), 'Unknown trusted event');
        for (const entry of [prior, current]) {
            if (entry) blocked.add(entry.member_id);
        }
        if (relation === 'workspace_member_exit' && current?.workspace_id) {
            latestExit.set(current.workspace_id, current);
        }
        if (relation === 'bento_member_revocations' && (current ?? prior)) {
            const record = current ?? prior;
            revocations.set(record.member_id, record);
        }
    }
    return { blocked, destroyed, latestExit, revocations };
}

function freezeOldDatabase() {
    // The original remains available for local administrative reads. Refuse any
    // existing application connections before using its journal as cutover evidence.
    const clients = postgres(sourceDb, `SELECT
      (SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
        AND pid <> pg_backend_pid() AND backend_type = 'client backend')
      + (SELECT count(*) FROM pg_prepared_xacts WHERE database = current_database())`);
    assert(clients === '0', 'Old platform still has database connections');
}

async function loadDatabase(dumpPath) {
    const temp = run(['exec', worker + '-db', 'mktemp', '-d']);
    const command = ['exec', worker + '-db', 'pg_restore'];
    try {
        await stream(['exec', '-i', worker + '-db', 'sh', '-ec', 'cat > "$1/dump"', '--', temp], dumpPath);
        const list = run([...command, '-l', temp + '/dump']).split('\n');
        const triggers = list.filter(line => / TRIGGER public \S+ recovery_(record|no_truncate) /.test(line));
        assert(triggers.length === 10, 'Unexpected journal triggers in the backup');
        run(['exec', '-i', worker + '-db', 'sh', '-ec', 'cat > "$1/list"', '--', temp],
            list.filter(line => !triggers.includes(line)).join('\n') + '\n');
        postgres('postgres', `CREATE DATABASE ${targetDb} TEMPLATE template0`);
        run([...command, '-U', 'bento', '-d', targetDb, '--single-transaction', '--exit-on-error',
            '--no-owner', '-L', temp + '/list', temp + '/dump']);
    } finally {
        run(['exec', worker + '-db', 'rm', '-r', '--', temp]);
    }
}

// BusyBox tar restores regular-file mtimes. Recover directory and symlink
// mtimes from its authenticated GNU tar headers before verifying the tree.
function archivedEntryTimes(path) {
    const archive = openSync(path, 'r');
    const header = Buffer.alloc(512);
    const rows = [];
    let longName;
    function field(buffer) {
        const end = buffer.indexOf(0);
        return end === -1 ? buffer : buffer.subarray(0, end);
    }
    function octal(buffer) {
        const value = field(buffer).toString('ascii').trim();
        assert(/^[0-7]+$/.test(value), 'Unexpected tar numeric field');
        return Number.parseInt(value, 8);
    }
    try {
        for (let offset = 0; ; ) {
            assert(readSync(archive, header, 0, 512, offset) === 512, 'Incomplete tar header');
            if (header.every(byte => byte === 0)) break;
            assert(header.toString('ascii', 257, 263) === 'ustar ', 'Unexpected backup tar format');
            const size = octal(header.subarray(124, 136));
            const kind = String.fromCharCode(header[156]);
            if (kind === 'L') {
                assert(size > 0 && size <= 4096, 'Unexpected tar path length');
                const data = Buffer.alloc(size);
                assert(readSync(archive, data, 0, size, offset + 512) === size, 'Incomplete tar path');
                longName = field(data);
            } else if (kind !== 'K') {
                if (kind === '5' || kind === '2') {
                    const name = longName ?? field(header.subarray(0, 100));
                    const entry = name.toString('utf8');
                    assert(entry.startsWith('./') && !entry.split('/').includes('..'), 'Unsafe tar entry path');
                    rows.push(kind + ' ' + octal(header.subarray(136, 148)) + ' ' + name.toString('base64'));
                }
                longName = undefined;
            }
            offset += 512 + Math.ceil(size / 512) * 512;
        }
    } finally {
        closeSync(archive);
    }
    return rows.join('\n') + '\n';
}

function volumeTree(handle) {
    const live = volumes + '/' + handle;
    return run(['exec', worker + '-sandbox', 'sh', '-ec', `set -o pipefail
      test -d "$1" && test ! -L "$1"
      cd "$1"
      find . -exec sh -ec '
        for item do
          path=$(printf %s "$item" | base64 | tr -d "\n")
          meta=$(stat -c "%f %u %g %Y" "$item")
          if test -L "$item"; then
            content=$(readlink "$item" | sha256sum)
          elif test -f "$item"; then
            content=$(sha256sum < "$item")
          else
            test -d "$item" || exit 1
            content=directory
          fi
          printf "%s %s %s\n" "$path" "$meta" "$content"
        done
      ' -- {} + | LC_ALL=C sort | sha256sum
    `, '--', live]).split(' ')[0];
}

// Preserve the planned-cutover evidence filename used by existing backups.
const cutoverName = 'worker-b-cutover.json';

function seal(directory, key, sealPath) {
    platformOffline();
    noWriters();
    const alreadyFenced = managedMedia && hasDatabase(fencedDb);
    if (alreadyFenced) requireFencedSource();
    else freezeOldDatabase();
    const manifest = readSigned(join(directory, 'manifest.json'), key);
    assert(manifest.worker === worker, 'Wrong source for the backup');
    verifyAuthority(manifest);
    const db = alreadyFenced ? fencedDb : sourceDb;
    photograph(db);
    verifyCoverage(manifest, coverage(manifest, db));
    // Renaming is an exclusive PostgreSQL operation. The application's source
    // DSN stops connecting before the final committed journal head is read.
    if (!alreadyFenced) postgres('postgres', `ALTER DATABASE ${sourceDb} RENAME TO ${fencedDb}`);
    const sealed = coverage(manifest, fencedDb);
    verifyCoverage(manifest, sealed);
    const { destroyed } = restrictAuthorization(manifest, sealed);
    const destructionRecords = manifest.archives.filter(({ row }) => destroyed.has(row.workspace_id))
        .map(({ row }) => [row.workspace_id, destruction(fencedDb, row.workspace_id)]);
    const body = { manifest: sign(manifest, key), ...sealed, destructionRecords };
    writeSigned(sealPath, body, key);
    console.log(JSON.stringify({ coverageThrough: sealed.head, eventCount: sealed.events.length }));
}

async function externalCutover(directory, key, sealPath, media) {
    const ledger = externalLedger();
    const manifest = readSigned(join(directory, 'manifest.json'), key);
    assert(manifest.worker === worker, 'Wrong source for the backup');
    verifyAuthority(manifest);
    if (action === 'arm-external') {
        platformOffline();
        noWriters();
        freezeOldDatabase();
        initializeLedger(ledger, manifest, key, media.sourceAnchor(directory));
        postgres(sourceDb, sqlFile('external-capture.sql'),
            ['-v', 'stream_id=' + manifest.start.id, '-v', 'start_position=' + manifest.start.position]);
    }
    const source = sql => postgres(sourceDb, sql);
    if (action === 'promote-external') {
        assert(argument, 'Supply the previous active recovery point directory');
        platformOffline();
        noWriters();
        freezeOldDatabase();
        const previousDirectory = realpathSync(argument);
        media.sourceAnchor(previousDirectory);
        const previous = readSigned(join(previousDirectory, 'manifest.json'), key);
        const disposed = await media.verifyRestore(directory, manifest);
        assert(disposed.size === 0 && await hashFile(join(directory, 'platform.dump')) === manifest.database,
            'Candidate recovery point has incomplete paired media');
        for (const { row, identity, tree } of manifest.archives) {
            assert(JSON.stringify(volumeIdentity(row)) === JSON.stringify(identity) && volumeTree(identity.handle) === tree,
                'Candidate recovery point volume has changed');
        }
        platformOffline();
        noWriters();
        freezeOldDatabase();
        promoteRecoveryPoint(source, ledger, previous, manifest, key, media.sourceAnchor(directory));
        console.log(JSON.stringify({ recoveryPoint: manifest.start }));
        return;
    }
    if (action === 'capture-external') {
        console.log(JSON.stringify(reconcileTransactions(source, ledger, manifest, key)));
        return;
    }
    if (action === 'arm-external') {
        captureCommitted(source, ledger, manifest, key);
        return;
    }
    platformOffline();
    noWriters();
    requireFencedSource();
    assert(!hasDatabase(fencedDb), 'Planned-cutover source is still present');
    const sealed = freezeExternalRecord(ledger, manifest, key);
    verifyCoverage(manifest, sealed);
    try {
        writeSigned(sealPath, sealed, key);
    } catch (error) {
        if (error.code !== 'EEXIST') throw error;
        assert(sign(readSigned(sealPath, key), key) === sign(sealed, key),
            'Existing cutover evidence differs from the sealed ledger');
    }
    console.log(JSON.stringify({ coverageThrough: sealed.head, eventCount: sealed.events.length }));
}

function hasDatabase(db) {
    return postgres('postgres', `SELECT EXISTS (SELECT FROM pg_database WHERE datname = ${literal(db)})`) === 't';
}

function requireFencedSource() {
    assert(postgres('postgres', `SELECT count(*) FROM pg_database WHERE datname = '${sourceDb}'`) === '0',
        'The original platform database alias still accepts connections');
    if (sourceLoss) {
        assert(run(['ps', '-q', '--filter', 'volume=' + worker + '-source']) === '',
            'The original source data volume still has a running consumer');
    }
}

async function verifyManagedDisposals(media, directory, manifest, destroyed, records) {
    if (!media) return;
    const disposed = await media.verifyRestore(directory, manifest);
    for (const { row, identity } of manifest.archives) {
        const receipt = disposed.get(identity.handle);
        if (!receipt) continue;
        const evidence = records.get(row.workspace_id);
        assert(destroyed.has(row.workspace_id) && evidence?.operation.operation_id === receipt.operation,
            'Archive disposal does not match the sealed destruction');
        replayDestruction(row, evidence);
    }
}

async function restore(directory, key, sealPath, media) {
    platformOffline();
    noWriters();
    requireFencedSource();
    const manifest = readSigned(join(directory, 'manifest.json'), key);
    verifyAuthority(manifest);
    const dumpPath = join(directory, 'platform.dump');
    assert(manifest.worker === worker && await hashFile(dumpPath) === manifest.database, 'Database backup digest mismatch');
    const sealed = readSigned(sealPath, key);
    assert(sealed.manifest === sign(manifest, key), 'Trusted cutover belongs to another backup');
    verifyCoverage(manifest, sealed);
    const destructionRecords = new Map(sealed.destructionRecords);
    const { blocked, destroyed, latestExit, revocations } = restrictAuthorization(manifest, sealed);
    await verifyManagedDisposals(media, directory, manifest, destroyed, destructionRecords);
    const opened = [];
    const replay = [];
    for (const archive of manifest.archives) {
        const { row, identity, sha256 } = archive;
        assert(/^[0-9a-f-]{36}$/.test(identity.handle), 'Invalid archive handle');
        const path = join(directory, identity.handle + '.tar');
        if (!media) assert(await hashFile(path) === sha256, 'Workspace archive digest mismatch');
        const exit = latestExit.get(row.workspace_id);
        if (exit?.member_id === row.member_id && exit.close_operation_id === row.release_operation &&
            !exit.restored_at && !exit.resumed_at) {
            replay.push(replayRecord('workspace_member_exit', exit));
        }
        if (destroyed.has(row.workspace_id)) {
            blocked.add(row.member_id);
            replay.push(...replayDestruction(row, destructionRecords.get(row.workspace_id)));
        } else if (!blocked.has(row.member_id)) {
            assert(JSON.stringify(volumeIdentity(row)) === JSON.stringify(identity), 'Volume binding changed');
            opened.push({ archive, path });
        }
    }

    assert(postgres('postgres', `SELECT count(*) FROM pg_database WHERE datname = '${targetDb}'`) === '0',
        'Recovery target must be a fresh isolated database');
    await loadDatabase(dumpPath);
    const restored = photograph(targetDb);
    for (const { row } of manifest.archives) {
        const candidate = restored.find(record => record.workspace_id === row.workspace_id);
        assert(candidate && Object.keys(row).every(field => row[field] === candidate[field]),
            'Restored database binding differs from backup manifest');
    }

    postgres(targetDb, `BEGIN;
      ${clearSessions}
      ${sqlFile('replay-guard.sql')}
      ${opened.map(({ archive }) => `INSERT INTO bento_recovery_gate.allowed_member VALUES
         (${literal(archive.row.member_id)});`).join('\n')}
      ${[...blocked].map(member => `INSERT INTO bento_member_revocations(member_id, revoked_at)
         VALUES (${literal(member)}, ${revocations.has(member) ?
            literal(revocations.get(member).revoked_at) + '::timestamptz' : 'clock_timestamp()'})
         ON CONFLICT (member_id) DO NOTHING;`).join('\n')}
      ${replay.join('\n')}
      COMMIT;`);

    for (const { archive, path } of opened) {
        noWriters();
        const live = volumes + '/' + archive.identity.handle;
        const args = ['exec', '-i', worker + '-sandbox', 'sh', '-ec'];
        // Read back from the freshly populated original volume. Keep the prior
        // contents outside the CSI volume for diagnostics until manual cleanup.
        const stage = run(['exec', worker + '-sandbox', 'mktemp', '-d', volumes + '/.bento-recovery.XXXXXX']);
        await stream(['exec', '-i', worker + '-sandbox', 'tar', '-xpf', '-', '-C', stage], path);
        run([...args, `set -o pipefail
          live=$1
          stage=$2
          test -d "$live" && test ! -L "$live"
          cd "$stage"
          while read -r kind modified encoded; do
            name=$(printf %s "$encoded" | base64 -d; printf .)
            name=\${name%.}
            if test "$kind" = 2; then
              test -L "$name"
            else
              test -d "$name" && test ! -L "$name"
            fi
            touch -h -m -d "@$modified" -- "$name"
          done
          cd ..
          mv "$live" "$stage.prior"
          mv "$stage" "$live"
        `, '--', live, stage], archivedEntryTimes(path));
        assert(volumeTree(archive.identity.handle) === archive.tree, 'Restored Workspace tree differs from backup');
    }
    noWriters();
    platformOffline();
    requireFencedSource();
    const report = {
        worker, recoveryPoint: manifest.start, coverageThrough: sealed.head,
        events: sealed.events.map(({ position, relation }) => ({ position, relation })),
        blocked: [...blocked], destroyed: [...destroyed],
        eligible: opened.map(({ archive }) => archive.row.workspace_id),
        targetDb,
    };
    writeSigned(join(directory, 'release.json'), { ...report, manifest: sign(manifest, key),
        cutover: sign(sealed, key) }, key);
    console.log(JSON.stringify(report));
}

async function open(directory, key, sealPath, media) {
    platformOffline();
    noWriters();
    requireFencedSource();
    const manifest = readSigned(join(directory, 'manifest.json'), key);
    const sealed = readSigned(sealPath, key);
    const report = readSigned(join(directory, 'release.json'), key);
    verifyAuthority(manifest);
    assert(report.targetDb === targetDb && report.manifest === sign(manifest, key) && report.cutover === sign(sealed, key),
        'Recovery release evidence is missing or out of date');
    verifyCoverage(manifest, sealed);
    const { destroyed } = restrictAuthorization(manifest, sealed);
    await verifyManagedDisposals(media, directory, manifest, destroyed, new Map(sealed.destructionRecords));
    const allowed = JSON.parse(postgres(targetDb, `SELECT coalesce(jsonb_agg(member_id ORDER BY member_id), '[]')
      FROM bento_recovery_gate.allowed_member`));
    const restored = photograph(targetDb);
    const candidates = manifest.archives.filter(({ row }) => report.eligible.includes(row.workspace_id));
    assert(JSON.stringify(candidates.map(({ row }) => row.member_id).sort()) === JSON.stringify(allowed),
        'Restored login allowlist differs from verified bindings');
    for (const { row, identity, tree } of candidates) {
        const candidate = restored.find(record => record.workspace_id === row.workspace_id);
        assert(candidate && !candidate.revoked && !candidate.destroyed &&
            JSON.stringify(volumeIdentity(candidate)) === JSON.stringify(identity) && volumeTree(identity.handle) === tree,
        'Verified Workspace changed before opening');
    }
    const secret = resources('platform', 'secret', 'bento-server-secrets', '-n', 'bento-platform');
    const connection = new URL(Buffer.from(secret.data.BENTO_DATABASE_URL, 'base64').toString('utf8'));
    assert(connection.hostname === subnet + '.4' && ['/bento', '/bento_recovery'].includes(connection.pathname),
        'Unexpected recovery database endpoint');
    connection.pathname = '/' + targetDb;
    secret.data.BENTO_DATABASE_URL = Buffer.from(connection.toString()).toString('base64');
    run(['exec', '-i', worker + '-platform', 'kubectl', 'replace', '-f', '-', '-o', 'name'], JSON.stringify(secret));
    kube('platform', '-n', 'bento-platform', 'scale', 'deployment/bento-server', '--current-replicas=0', '--replicas=1');
    console.log(JSON.stringify({ openedWorkspaces: report.eligible, targetDb }));
}

try {
    const externalActions = ['arm-external', 'capture-external', 'promote-external', 'seal-external'];
    const actions = ['init', 'backup', 'restore', 'open', ...(sourceLoss ? externalActions : ['seal'])];
    if (managedMedia) actions.push('reconcile');
    assert(suppliedDirectory && suppliedKey && actions.includes(action),
        'Usage: node scripts/recovery/paired-recovery.mjs init|backup|seal|restore|open|reconcile|arm-external|capture-external|promote-external|seal-external DIRECTORY TRUSTED_KEY_FILE [RETENTION_SECONDS|OPERATION_ID|PREVIOUS_POINT]');
    const path = resolve(suppliedDirectory);
    const directory = action === 'backup' ? join(realpathSync(dirname(path)), path.split('/').at(-1)) :
        action === 'reconcile' ? path : realpathSync(path);
    assert(lstatSync(suppliedKey).isFile(), 'Use a regular trusted key file');
    const keyPath = realpathSync(suppliedKey);
    assert(!keyPath.startsWith(directory + '/') && (statSync(keyPath).mode & 0o077) === 0,
        'Use a private trusted key outside the backup');
    const key = readFileSync(keyPath);
    assert(key.length >= 32, 'Trusted key must contain at least 32 bytes');
    fixture();
    const mount = process.env.BENTO_RECOVERY_MOUNT;
    assert(!fixtureConfig.externalMount || mount, 'Set BENTO_RECOVERY_MOUNT to the external Linux mount point');
    const media = managedMedia ? retentionMedia({
        key, evidence: dirname(keyPath), worker, sign, readSigned, writeSigned, hashFile, assert, literal,
        mount,
        postgres, sourceDb, fencedDb, targetDb, hasDatabase, authority, verifyAuthority, replayDestruction,
        externalInventoryAnchor: sourceLoss ? expected => hasExternalInventoryAnchor(externalLedger(), expected) : undefined,
    }) : undefined;
    const sealPath = managedMedia ? (['seal', 'seal-external', 'restore', 'open'].includes(action) ? media.sealPath(directory) : undefined) :
        join(dirname(keyPath), cutoverName);
    if (action === 'init') {
        platformOffline();
        if (media) media.checkEnrollment(directory);
        postgres(sourceDb, sqlFile('journal.sql'));
        if (media) media.init(directory);
    } else if (action === 'backup') {
        if (media) {
            platformOffline();
            noWriters();
            freezeOldDatabase();
            await media.capture(directory, argument, () => backup(directory, key));
        } else {
            mkdirSync(directory, { mode: 0o700 });
            await backup(directory, key);
        }
    } else if (externalActions.includes(action)) {
        await externalCutover(directory, key, sealPath, media);
    } else if (action === 'seal') {
        seal(directory, key, sealPath);
    } else if (action === 'restore') {
        await restore(directory, key, sealPath, media);
    } else if (action === 'reconcile') {
        await media.reconcile(directory, argument);
    } else {
        await open(directory, key, sealPath, media);
    }
} catch (error) {
    console.error(error.message);
    process.exitCode = 1;
}
