// Controlled retention for the isolated recovery fixtures.
// The trusted directory and signing key belong to the isolated fixture operator.
import { randomUUID } from 'node:crypto';
import {
    closeSync, fsyncSync, lstatSync, mkdirSync, openSync, readdirSync, readFileSync, realpathSync, renameSync, rmdirSync, unlinkSync,
} from 'node:fs';
import { dirname, join } from 'node:path';

const exists = path => lstatSync(path, { throwIfNoEntry: false });
const date = value => new Date(value).toISOString();
const endOfRFC3339 = Date.UTC(10_000, 0, 1);

function flush(path) {
    const fd = openSync(path, 'r');
    try {
        fsyncSync(fd);
    } finally {
        closeSync(fd);
    }
}

// Never open a second inventory or lock alongside a previous layout.
export function checkEvidenceLayout(evidence) {
    if (readdirSync(evidence).some(name => /^worker-.+-(retention(\.lock)?|cutover\.json)$/.test(name))) {
        throw new Error('Legacy recovery records found. Use the archived runner or a fresh evidence directory.');
    }
}

export function retentionMedia({
    key, evidence, worker, sign, readSigned, writeSigned, hashFile, assert, literal, mount,
    postgres, sourceDb, fencedDb, targetDb, hasDatabase, authority, verifyAuthority, replayDestruction, externalInventoryAnchor, replicaDisposal,
}) {
    checkEvidenceLayout(evidence);
    const control = join(evidence, 'retention');
    const inventory = join(control, 'inventory.json');
    const stagedInventory = join(control, 'inventory.next.json');
    const lock = join(evidence, 'retention.lock');
    const liveSource = () => hasDatabase(fencedDb) ? fencedDb : sourceDb;
    const read = path => {
        const stat = exists(path);
        assert(stat?.isFile() && stat.nlink === 1 && (stat.mode & 0o077) === 0, 'Untrusted evidence file');
        return readSigned(path, key);
    };
    const write = (path, value) => {
        const tmp = path + '.' + randomUUID();
        writeSigned(tmp, value, key);
        flush(tmp);
        renameSync(tmp, path);
        flush(dirname(path));
    };
    const folder = path => {
        const stat = exists(path);
        assert(stat?.isDirectory() && realpathSync(path) === path && (stat.mode & 0o077) === 0,
            'Expected a private canonical media directory');
        return [stat.dev, stat.ino].join('/');
    };
    function mountedMedium(root) {
        if (!mount) return undefined;
        assert(process.platform === 'linux' && mount !== '/' && realpathSync(mount) === mount &&
            root.startsWith(mount + '/') && !evidence.startsWith(mount + '/') && evidence !== mount,
        'Use a separate Linux mount point and an enrolled child directory');
        const mounted = readFileSync('/proc/self/mountinfo', 'utf8').split('\n').map(line => {
            const [fields, filesystem] = line.split(' - ');
            const path = fields.split(' ')[4]?.replace(/\\([0-7]{3})/g, (_, code) => String.fromCharCode(parseInt(code, 8)));
            return path === mount ? filesystem?.split(' ')[0] : undefined;
        }).filter(Boolean);
        const disk = lstatSync(mount);
        assert(mounted.length === 1 && ['ext4', 'xfs'].includes(mounted[0]) &&
            disk.dev === lstatSync(root).dev && disk.dev !== lstatSync(evidence).dev,
        'Expected an independent ext4 or XFS mount backed by a different device');
        return { mount, filesystem: mounted[0], device: disk.dev, inode: disk.ino };
    }
    function verifyMedium(state) {
        assert(state.medium === folder(state.root) &&
            JSON.stringify(state.mount) === JSON.stringify(mountedMedium(state.root)), 'Backup medium identity changed');
    }
    async function exclusive(work) {
        folder(evidence);
        mkdirSync(lock, { mode: 0o700 });
        try {
            return await work();
        } finally {
            rmdirSync(lock);
        }
    }
    function catalog(repair = false) {
        folder(control);
        let state = read(inventory);
        const anchor = value => value.id + '/' + sign(value, key);
        const sourceLost = externalInventoryAnchor && !hasDatabase(sourceDb) && !hasDatabase(fencedDb);
        const liveAnchor = sourceLost ? undefined :
            postgres(liveSource(), "SELECT id || '/' || head FROM bento_recovery.retention_anchor");
        if (!sourceLost && anchor(state) !== liveAnchor && exists(stagedInventory)) {
            const staged = read(stagedInventory);
            if (anchor(staged) === liveAnchor) {
                if (repair) {
                    renameSync(stagedInventory, inventory);
                    flush(control);
                }
                state = staged;
            }
        }
        const anchored = sourceLost ? externalInventoryAnchor(anchor(state)) : liveAnchor === anchor(state);
        assert(anchored && state.worker === worker &&
            JSON.stringify(state.authority) === JSON.stringify(authority()), 'Media, source or fixture does not match inventory');
        verifyMedium(state);
        return state;
    }
    function checkEnrollment(root) {
        folder(evidence);
        assert(!exists(control) && root !== evidence &&
            !root.startsWith(evidence + '/') && !evidence.startsWith(root + '/') &&
            readdirSync(root).length === 0, 'Inventory requires an empty medium separate from trusted evidence');
        return { medium: folder(root), mount: mountedMedium(root) };
    }
    function init(root) {
        const medium = checkEnrollment(root);
        mkdirSync(control, { mode: 0o700 });
        const id = randomUUID();
        const prior = JSON.parse(postgres(sourceDb, "SELECT coalesce(jsonb_agg(workspace_id), '[]') FROM default_workspace"));
        const state = { worker, id, root, ...medium, authority: authority(), prior, versions: {} };
        postgres(sourceDb, `BEGIN;
          CREATE TABLE bento_recovery.retention_anchor (id text PRIMARY KEY, head text NOT NULL);
          INSERT INTO bento_recovery.retention_anchor VALUES (${literal(id)}, ${literal(sign(state, key))});
          COMMIT;`);
        write(inventory, state);
    }
    function advanceCatalog(state) {
        write(stagedInventory, state);
        const updated = postgres(sourceDb, `SET synchronous_commit = on;
          UPDATE bento_recovery.retention_anchor SET head = ${literal(sign(state, key))}
          WHERE id = ${literal(state.id)} RETURNING id`);
        assert(updated === state.id, 'Inventory anchor update did not reach the source');
        renameSync(stagedInventory, inventory);
        flush(control);
    }
    function versionName(state, directory) {
        const name = directory.slice(state.root.length + 1);
        assert(directory === join(state.root, name) && /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/.test(name),
            'Backup must be a named child of the enrolled medium');
        return name;
    }
    function version(state, directory) {
        const name = versionName(state, directory);
        const entry = state.versions[name];
        assert(Object.hasOwn(state.versions, name) && entry?.digest, 'Unknown or incomplete backup version');
        folder(directory);
        const manifest = read(join(directory, 'manifest.json'));
        assert(manifest.worker === worker && sign(manifest, key) === entry.digest, 'Backup manifest differs from inventory');
        verifyAuthority(manifest);
        const allowed = new Set(['manifest.json', 'platform.dump', 'release.json',
            ...manifest.archives.flatMap(({ identity }) => [
                identity.handle + '.tar', identity.handle + '.tar.disposing',
            ])]);
        assert(readdirSync(directory).every(file => allowed.has(file)), 'Backup contains an unregistered file');
        return { name, entry, manifest, directory };
    }
    function sourceAnchor(directory) {
        const state = catalog();
        verifyDirectory(state);
        version(state, directory);
        return state.id + '/' + sign(state, key);
    }
    function sealPath(directory) {
        const state = catalog();
        const pair = version(state, directory);
        return join(control, 'seal-' + pair.name + '.json');
    }
    function verifyDirectory(state, retryName) {
        const versions = Object.entries(state.versions).filter(([name]) => name !== retryName);
        const files = readdirSync(state.root).filter(name => name !== retryName).sort();
        assert(JSON.stringify(files) === JSON.stringify(versions.map(([name]) => name).sort()) &&
            versions.every(([, entry]) => entry.digest), 'Inventory coverage is incomplete or contains unknown versions');
    }
    function interruptedCaptures(state) {
        return state.mount ? join(state.mount.mount, '.bento-interrupted-' + state.id) : control;
    }
    // Standing, single-volume captures register the owner before writing any bytes.
    // Quarantine an interrupted attempt even if its source has since been destroyed.
    async function recoverStanding(root) {
        return exclusive(async () => {
            const state = catalog(true);
            assert(!state.mount && state.root === root, 'Wrong standing medium');
            for (const [name, entry] of Object.entries(state.versions)) {
                if (entry.digest) continue;
                const directory = join(root, name);
                versionName(state, directory);
                verifyDirectory(state, name);
                const owner = entry.owner;
                assert(/^[a-f0-9-]{36}$/.test(owner), 'Unknown interrupted capture owner');
                const prefix = 'partial-' + owner + '-' + name + '-';
                if (exists(directory)) {
                    folder(directory);
                    if (readdirSync(directory).length) {
                        renameSync(directory, join(control, prefix + randomUUID()));
                        flush(control);
                    } else {
                        rmdirSync(directory);
                    }
                    flush(root);
                }
                const partial = readdirSync(control).filter(file => file.startsWith(prefix));
                if (partial.length) {
                    state.interrupted ??= {};
                    state.interrupted[owner] = [...new Set([...(state.interrupted[owner] ?? []), ...partial])];
                }
                delete state.versions[name];
                advanceCatalog(state);
                console.warn('Recovered interrupted capture', name);
            }
            return state;
        });
    }
    async function capture(directory, seconds, backup, owner) {
        await exclusive(async () => {
            const duration = Number(seconds);
            assert(Number.isSafeInteger(duration) && duration > 0 && (mount || duration <= 30 * 86400) &&
                Date.now() + duration * 1000 < endOfRFC3339, 'Supply a valid retention duration in seconds');
            const state = catalog(true);
            const name = versionName(state, directory);
            const registered = Object.hasOwn(state.versions, name);
            assert(!registered || !state.versions[name].digest, 'Backup version already registered');
            verifyDirectory(state, registered ? name : undefined);
            // A retry preserves any partially written bytes outside the enrolled medium.
            if (registered && exists(directory)) {
                folder(directory);
                const quarantine = interruptedCaptures(state);
                if (!exists(quarantine)) mkdirSync(quarantine, { mode: 0o700 });
                folder(quarantine);
                renameSync(directory, join(quarantine, 'interrupted-' + name + '-' + randomUUID()));
                flush(quarantine);
                flush(state.root);
            }
            if (!registered) {
                Object.defineProperty(state.versions, name, { value: owner === undefined ? {} : { owner }, writable: true, enumerable: true });
                advanceCatalog(state);
            }
            mkdirSync(directory, { mode: 0o700 });
            await backup();
            const manifest = read(join(directory, 'manifest.json'));
            for (const file of readdirSync(directory)) flush(join(directory, file));
            flush(directory);
            flush(state.root);
            verifyMedium(state);
            const expiration = Date.parse(manifest.start.time) + duration * 1000;
            assert(expiration < endOfRFC3339, 'Retention expiration is outside the supported timestamp range');
            const retainUntil = date(expiration);
            state.versions[name] = { digest: sign(manifest, key), retainUntil };
            advanceCatalog(state);
        });
    }
    function archiveBinding(state, pair, archive) {
        const { identity, row, sha256 } = archive;
        assert(/^[0-9a-f-]{36}$/.test(identity.handle), 'Invalid archive handle');
        return {
            inventory: state.id, version: pair.name, manifest: pair.entry.digest, workspace: row.workspace_id,
            volume: row.volume, bindingVersion: row.version, handle: identity.handle, sha256,
            retainUntil: pair.entry.retainUntil,
        };
    }
    async function verifyArchive(path, archive) {
        const file = exists(path);
        assert(file?.isFile() && file.nlink === 1 && file.size === archive.bytes &&
            await hashFile(path) === archive.sha256, 'Archive is missing or its binding differs');
    }
    async function inspectArchive(state, pair, archive, operation) {
        const binding = archiveBinding(state, pair, archive);
        const path = join(pair.directory, binding.handle + '.tar');
        const disposing = path + '.disposing';
        const receiptPath = join(control, pair.name + '.' + binding.handle + '.disposed.json');
        const intent = join(control, pair.name + '.' + binding.handle + '.intent.json');
        const movedPath = join(control, pair.name + '.' + binding.handle + '.moved.json');
        const donePath = join(control, pair.name + '.' + binding.handle + '.done.json');
        if (exists(receiptPath)) {
            const receipt = read(receiptPath);
            assert(!exists(path) && !exists(disposing) && sign(receipt.binding, key) === sign(binding, key) &&
                Date.parse(receipt.disposedAt) >= Date.parse(binding.retainUntil), 'Conflicting archive disposal receipt');
            for (const record of [movedPath, donePath]) {
                if (exists(record)) assert(sign(read(record), key) === sign({ operation: receipt.operation, binding }, key),
                    'Archive disposal record differs from its receipt');
            }
            return { receipt, binding, movedPath, donePath };
        }
        assert(!exists(donePath), 'Final disposal receipt is missing');
        const expected = { operation, binding };
        const hasDisposing = exists(disposing);
        const moved = exists(movedPath);
        if (hasDisposing || moved) {
            assert(operation && !exists(path) && exists(intent) &&
                sign(read(intent), key) === sign(expected, key), 'Archive disposal is incomplete or conflicts with its intent');
            if (moved) {
                assert(sign(read(movedPath), key) === sign(expected, key), 'Archive move record differs from its intent');
            }
            if (hasDisposing) await verifyArchive(disposing, archive);
        } else {
            await verifyArchive(path, archive);
        }
        return { path, disposing, receiptPath, intent, movedPath, donePath, binding };
    }
    async function verifyRestore(directory, manifest) {
        return exclusive(async () => {
            const state = catalog();
            verifyDirectory(state);
            const pair = version(state, directory);
            assert(pair.entry.digest === sign(manifest, key), 'Wrong inventory backup');
            const missing = new Map();
            for (const archive of manifest.archives) {
                const record = await inspectArchive(state, pair, archive);
                if (record.receipt) missing.set(record.binding.handle, record.receipt);
            }
            return missing;
        });
    }
    function destruction(db, operation) {
        const raw = postgres(db, `SELECT jsonb_build_object(
          'operation', to_jsonb(d), 'confirmation', to_jsonb(c), 'request', to_jsonb(r))
          FROM workspace_destruction_operation d JOIN workspace_destruction_confirmation c USING (confirmation_id)
          JOIN workspace_destruction_request r USING (request_id)
          WHERE d.operation_id = ${literal(operation)} AND d.online_deleted_at IS NOT NULL`);
        assert(raw, 'No verified online deletion for this operation');
        return JSON.parse(raw);
    }
    async function reconcile(root, operation) {
        assert(operation, 'Supply original destruction operation ID');
        await exclusive(async () => {
            const db = hasDatabase(targetDb) ? targetDb : liveSource();
            postgres(db, `DELETE FROM workspace_destruction_backup WHERE operation_id = ${literal(operation)}`);
            const state = catalog();
            assert(state.root === root, 'Wrong retention medium');
            verifyDirectory(state);
            if (!state.mount) {
                assert(!readdirSync(control).some(name => name.startsWith('interrupted-')),
                    'Interrupted backup data awaits media reconciliation');
            }
            if (state.mount) {
                const quarantine = interruptedCaptures(state);
                if (exists(quarantine)) {
                    folder(quarantine);
                    assert(readdirSync(quarantine).length === 0, 'Interrupted backup data awaits media reconciliation');
                }
            }
            const records = destruction(db, operation);
            const workspace = records.operation.workspace_id;
            if (!state.mount) {
                assert(!state.interrupted?.[workspace]?.length &&
                    !readdirSync(control).some(name => name.startsWith('partial-' + workspace + '-')),
                    'Interrupted Workspace archive requires media reconciliation');
            }
            assert(!state.prior.includes(workspace), 'Workspace predates the controlled inventory');
            const target = [];
            for (const name of Object.keys(state.versions)) {
                const pair = version(state, join(root, name));
                assert(await hashFile(join(pair.directory, 'platform.dump')) === pair.manifest.database,
                    'Paired platform dump differs from inventory');
                const archives = pair.manifest.archives.filter(({ row }) => row.workspace_id === workspace);
                assert(archives.length <= 1, 'Conflicting Workspace archive entries');
                if (archives.length === 0) continue;
                const [archive] = archives;
                replayDestruction(archive.row, records);
                target.push({ ...await inspectArchive(state, pair, archive, operation), peer: pair.manifest.peer });
            }
            assert(target.length > 0, 'No matching managed archive is known');
            for (const item of target) {
                if (item.receipt) {
                    assert(item.receipt.operation === operation, 'Archive already bound to another destruction');
                } else if (exists(item.intent)) {
                    assert(sign(read(item.intent), key) === sign({ operation, binding: item.binding }, key),
                        'Conflicting disposal intent');
                }
            }
            const now = date(postgres(db, 'SELECT clock_timestamp()'));
            for (const item of target) {
                if (item.receipt) {
                    finalizeDisposal(item);
                    continue;
                }
                if (item.binding.retainUntil > now) {
                    assert(exists(item.path), 'Disposal is in progress before the retention clock permits confirmation');
                    continue;
                }
                const intent = { operation, binding: item.binding };
                verifyMedium(state);
                if (!exists(item.intent)) write(item.intent, intent);
                // Retain the original bytes until the move is durable and recorded.
                // This keeps an unexplained missing archive distinct from a completed purge.
                if (exists(item.path)) renameSync(item.path, item.disposing);
                if (!exists(item.movedPath)) {
                    flush(dirname(item.path));
                    write(item.movedPath, intent);
                }
                if (exists(item.disposing)) unlinkSync(item.disposing);
                flush(dirname(item.path));
                assert(!exists(item.path) && !exists(item.disposing), 'Archive disposal could not be read back');
                verifyMedium(state);
                item.receipt = { ...intent, disposedAt: date(postgres(db, 'SELECT clock_timestamp()')) };
                write(item.receiptPath, item.receipt);
                item.receipt = read(item.receiptPath);
                finalizeDisposal(item);
            }
            const remaining = target.filter(item => !item.receipt);
            const retainUntil = remaining.map(item => item.binding.retainUntil).sort().at(-1);
            const nextDue = remaining.map(item => item.binding.retainUntil).sort()[0];
            const completed = [];
            for (const item of target) {
                if (!item.receipt) continue;
                completed.push(item.receipt.disposedAt);
                if (item.peer) {
                    assert(replicaDisposal, 'Replica receipt verifier unavailable');
                    completed.push(replicaDisposal(item.peer, item.binding, operation, now));
                }
            }
            const disposedAt = retainUntil ? undefined : completed.sort().at(-1);
            verifyMedium(state);
            const sqlDate = value => value ? literal(value) + '::timestamptz' : 'NULL';
            postgres(db, `INSERT INTO workspace_destruction_backup (operation_id, retain_until, next_due, disposed_at)
              VALUES (${literal(operation)}, ${sqlDate(retainUntil)}, ${sqlDate(nextDue)}, ${sqlDate(disposedAt)})`);
            console.log(JSON.stringify({ operation, retainUntil, disposedAt, disposedArchives: target.length - remaining.length }));
        });
    }
    function finalizeDisposal({ movedPath, donePath }) {
        if (!exists(movedPath)) return;
        assert(!exists(donePath), 'Conflicting final disposal record');
        renameSync(movedPath, donePath);
        flush(control);
    }
    return { checkEnrollment, init, capture, recoverStanding, sourceAnchor, sealPath, verifyRestore, reconcile };
}
