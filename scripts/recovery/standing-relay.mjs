// Run on the acceptance workstation. The recovery container itself has no network.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { setTimeout as delay } from 'node:timers/promises';

const { BENTO_BACKUP_SSH_HOST: host, BENTO_BACKUP_SSH_CONFIG: config,
    BENTO_BACKUP_SOURCE_DIR: directory, BENTO_BACKUP_CONTAINER: container } = process.env;
assert.match(host, /^[a-zA-Z0-9][a-zA-Z0-9.-]*$/);
assert.match(container, /^bento-test-[a-z0-9]{1,16}-replica$/);
const context = process.env.BENTO_BACKUP_DOCKER_CONTEXT;
assert.match(context, /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/);
assert.equal(context, process.env.DOCKER_CONTEXT, 'Unexpected backup Docker context');
assert.match(directory, /^[a-zA-Z0-9_/-]+$/);
const source = process.env.BENTO_BACKUP_SOURCE;
const sourceContext = process.env.BENTO_BACKUP_SOURCE_CONTEXT;
assert.match(source, /^bento-test-[a-z0-9]{1,16}-standing$/);
assert.match(sourceContext, /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/);
const now = () => new Date().toISOString();
function invoke(cmd, args, data) {
    const result = spawnSync(cmd, args, {
        input: JSON.stringify(data), encoding: 'utf8', maxBuffer: 28 * 1024 ** 2, timeout: 20000,
    });
    if (result.status !== 0) throw new Error(cmd + ' failed: ' + (result.error?.code ?? result.status));
    return JSON.parse(result.stdout);
}
function exchange(name, data) {
    if (name !== 'list') assert.match(name, /^[a-f0-9-]{36}$/);
    return invoke('ssh', [...(config ? ['-F', config] : []), '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=5',
        host, 'cd ' + directory + ' && BENTO_BACKUP_SOURCE=' + source + ' BENTO_BACKUP_SOURCE_CONTEXT=' + sourceContext +
        ' node standing-backup.mjs exchange ' + name], data);
}
function local(name, data) {
    return invoke('docker', ['--context', context, 'exec', '-i', '-u', 'postgres', '-w', '/dual',
        '-e', 'BENTO_BACKUP_REPLICA=true', '-e', 'BENTO_BACKUP_CONTAINER=' + container, container, 'node', 'standing-backup.mjs', 'replica', name], data);
}

async function cycle() {
    let versions;
    let reachable = true;
    try {
        versions = exchange('list', {});
    } catch {
        reachable = false;
        versions = local('list', {});
        console.error(now(), 'source unavailable, local retention continues');
    }
    let ok = reachable;
    for (const name of versions) {
        try {
            let state = local(name, { probe: reachable });
            if (reachable) {
                let packet;
                try {
                    packet = exchange(name, state);
                } catch (error) {
                    // The source may disappear after listing. Continue independent local expiry.
                    local(name, {});
                    throw error;
                }
                if (packet.acknowledged) {
                    assert.equal(packet.acknowledged, name);
                    console.log(now(), name, 'acknowledged');
                    continue;
                }
                state = local(name, packet);
            }
            console.log(now(), name, state.receipt ? 'disposed' : state.operation ? 'sealed' : 'copied');
        } catch (error) {
            ok = false;
            console.error(now(), name, 'retry', error.code ?? error.name);
        }
    }
    return ok;
}
do {
    let ok = false;
    try { ok = await cycle(); } catch { console.error(now(), 'replica unavailable'); }
    if (process.argv.includes('--once')) { process.exitCode = ok ? 0 : 1; break; }
    await delay(5000);
} while (true);
