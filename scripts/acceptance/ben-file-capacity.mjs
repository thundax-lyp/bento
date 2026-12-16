import { fixtureName } from "./fixtures/name.mjs";
import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
import { execFileSync, spawn } from 'node:child_process';
import { mkdtempSync, unlinkSync, rmdirSync, statfsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

const [mode, binary, ...extra] = process.argv.slice(2);
const usage = `BEN-05-06 / BEN-11-01 / BEN-12-03
  node scripts/acceptance/ben-file-capacity.mjs --shared   Shared HTTPS Gateway + Chromium + persistent disks
  node scripts/acceptance/ben-file-capacity.mjs --direct   Diagnostic: DSH containers only
  node scripts/acceptance/ben-file-capacity.mjs --gateway <gateway.test>   Diagnostic: per-container proxy`;

if (extra.length || (mode === '--gateway' ? !binary : binary !== undefined)) throw new Error(usage);
switch (mode) {
    case '--help':
        console.log(usage);
        break;
    case '--shared':
        await runShared();
        console.log('BEN-05-06 / BEN-11-01 / BEN-12-03 shared capacity checks passed');
        break;
    case undefined: // Original direct diagnostic command, retained for archived evidence.
    case '--direct':
    case '--gateway':
        await runDiagnostic(binary);
        break;
    default:
        throw new Error(usage);
}

async function runShared() {
    assert.equal(process.platform, 'darwin', 'Shared sparse-image checks require macOS hdiutil and diskutil');
    assert.ok(process.env.BENTO_TEST_PLAYWRIGHT_MODULE, 'set BENTO_TEST_PLAYWRIGHT_MODULE');
    const prefix = fixtureName("cap") + "-" + randomUUID().slice(0, 8);
    const tmp = mkdtempSync(join(tmpdir(), prefix));
    const run = (cmd, ...args) =>
        execFileSync(cmd, args, {
            encoding: 'utf8',
            stdio: ['ignore', 'pipe', 'pipe'],
        }).trim();
    const disks = ['alice', 'bob'].map((member) => ({
        member,
        image: join(tmp, member + '.sparseimage'),
        name: prefix + '-' + member,
    }));
    const env = { ...process.env, BENTO_CAPACITY_PREFIX: prefix };
    let db;
    function detach(disk) {
        if (!disk.mount) return;
        run('hdiutil', 'detach', disk.mount);
        disk.mount = null;
    }
    try {
        assert.equal(run('dsh', '--version'), '0.2.2-rc.5');
        console.log(prefix, run('node', '-v'), run('dsh', '--version'));
        db = run(
            'docker',
            'run',
            '--pull=never',
            '-d',
            '--name',
            prefix + '-db',
            '-p',
            '127.0.0.1::5432',
            '--tmpfs',
            '/var/lib/postgresql/data',
            '-e',
            'POSTGRES_HOST_AUTH_METHOD=trust',
            'postgres:17',
        );
        env.BENTO_GATEWAY_TEST_DATABASE_URL =
            'postgres://postgres@' + run('docker', 'port', db, '5432/tcp') + '/postgres?sslmode=disable';
        for (let i = 0; ; i++) {
            try {
                run('docker', 'exec', db, 'pg_isready', '-h', '127.0.0.1', '-U', 'postgres');
                break;
            } catch (error) {
                if (i >= 40) throw error;
                await delay(500);
            }
        }
        console.log(run('docker', 'exec', db, 'postgres', '--version'));
        for (const phase of ['load', 'remount']) {
            for (const disk of disks) {
                if (phase === 'load')
                    run(
                        'hdiutil',
                        'create',
                        '-size',
                        '256m',
                        '-fs',
                        'Case-sensitive Journaled HFS+',
                        '-volname',
                        disk.name,
                        '-type',
                        'SPARSE',
                        '-quiet',
                        disk.image,
                    );
                const mount = join(tmp, disk.name);
                run('hdiutil', 'attach', '-nobrowse', '-mountpoint', mount, disk.image);
                disk.mount = mount;
                const uuid = run('diskutil', 'info', mount).match(/Volume UUID:\s+(\S+)/)?.[1];
                assert.ok(uuid);
                disk.uuid ??= uuid;
                assert.equal(uuid, disk.uuid);
                const { blocks, bsize, bavail } = statfsSync(mount);
                assert.ok(blocks * bsize <= 256 * 1024 ** 2);
                console.log(phase, disk.member, uuid, blocks * bsize, bavail * bsize);
                env['BENTO_DISK_' + disk.member] = mount;
            }
            assert.notEqual(disks[0].uuid, disks[1].uuid);
            execFileSync(
                'go',
                [
                    '-C',
                    'apps/bento-server',
                    'test',
                    '-count=1',
                    '-v',
                    '-run',
                    '^TestSharedCapacity$',
                    './internal/gateway',
                ],
                { stdio: 'inherit', env: { ...env, BENTO_PHASE: phase } },
            );
            await delay(500);
            for (const disk of disks) detach(disk);
        }
    } finally {
        const errors = [];
        if (db)
            try {
                run('docker', 'rm', '-fv', db);
            } catch (error) {
                errors.push(error);
            }
        for (const disk of disks) {
            try {
                detach(disk);
                try {
                    unlinkSync(disk.image);
                } catch (error) {
                    if (error.code !== 'ENOENT') throw error;
                }
            } catch (error) {
                errors.push(error);
            }
        }
        if (errors.length) throw new AggregateError(errors, 'check temporary disks in ' + tmp);
        rmdirSync(tmp);
        console.log('cleanup complete', prefix);
    }
}

async function runDiagnostic(binary) {
    const image = process.env.BENTO_TEST_DSH_IMAGE;
    if (!image) throw new Error('set BENTO_TEST_DSH_IMAGE to the pinned DSH image');

    const gateway = Boolean(binary);
    const authority = gateway ? '127.0.0.1:8766' : '127.0.0.1:8765';
    const suffix = (process.env.BENTO_CAPACITY_RUN_ID ?? randomUUID()).replace(/[^a-zA-Z0-9-]/g, '').slice(0, 20);
    if (!suffix) throw new Error('BENTO_CAPACITY_RUN_ID must contain letters or digits');
    const sizeMiB = 128;
    const readBytes = 32 * 1024 * 1024;
    const largeBytes = readBytes + 1;
    const names = ['alice', 'bob'].map((member) => `${fixtureName("files")}-${suffix}-${member}`);
    const digest = (bytes) => createHash('sha256').update(bytes).digest('hex');
    const containers = [];

    function docker(args, options = {}) {
        return execFileSync('docker', args, {
            encoding: 'utf8',
            stdio: ['ignore', 'pipe', 'pipe'],
            ...options,
        }).trim();
    }

    function start(member) {
        const name = names[member];
        docker([
            'run',
            '--pull=never',
            '--detach',
            '--name',
            name,
            '--label',
            `bento-codex-capacity-run=${suffix}`,
            '--network=none',
            '--cap-drop=ALL',
            '--security-opt=no-new-privileges:true',
            '--memory=1g',
            '--pids-limit=128',
            '--tmpfs',
            `/workspace:size=${sizeMiB}m`,
            '-e',
            'DSH_HOME=/workspace/.dsh',
            '-e',
            'BENTO_DSH_PORT=8765',
            '-e',
            `BENTO_DSH_AUTHORITY=${authority}`,
            '-e',
            'BENTO_DSH_HOST=127.0.0.1',
            image,
        ]);
        containers.push(name);
        for (let attempt = 0; attempt < 45; attempt++) {
            try {
                docker(['exec', name, 'test', '-s', '/run/bento/launch-token']);
            } catch {
                const running = docker(['inspect', '-f', '{{.State.Running}}', name]);
                if (running !== 'true') {
                    throw new Error(`DSH ${member === 0 ? 'alice' : 'bob'} exited before publishing its launch token`);
                }
                Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1000);
                continue;
            }
            if (gateway) {
                docker(['cp', binary, name + ':/tmp/gateway.test']);
                docker([
                    'exec',
                    '-d',
                    '-e',
                    'BENTO_CAPACITY_FIXTURE_MEMBER=' + (member ? 'bob' : 'alice'),
                    name,
                    '/tmp/gateway.test',
                    '-test.run=^TestFileCapacityProxy$',
                ]);
            }
            return name;
        }
        throw new Error(`DSH ${member === 0 ? 'alice' : 'bob'} did not become ready`);
    }

    function runNode(container, source) {
        const wrapped = `import { readFileSync, statfsSync } from 'node:fs';
import { createHash } from 'node:crypto';
const memory = () => Number(readFileSync('/sys/fs/cgroup/memory.current', 'utf8'));
const before = memory();
let peak = before;
const sampler = setInterval(() => { peak = Math.max(peak, memory()); }, 10).unref();
async function report(result) {
    clearInterval(sampler);
    peak = Math.max(peak, memory());
    await new Promise(resolve => setTimeout(resolve, 1000));
    console.log(JSON.stringify({ ...result, memoryBytes: { before, peak, after1s: memory() } }));
}

${source}`;
        return new Promise((resolve, reject) => {
            const child = spawn('docker', ['exec', '-i', container, 'node', '--input-type=module'], {
                stdio: ['pipe', 'pipe', 'pipe'],
            });
            let stdout = '';
            let stderr = '';
            child.stdout.setEncoding('utf8').on('data', (chunk) => {
                stdout += chunk;
            });
            child.stderr.setEncoding('utf8').on('data', (chunk) => {
                stderr += chunk;
            });
            child.once('error', reject);
            child.once('close', (code) => {
                if (code !== 0) return reject(new Error(`Docker exec failed (${code}): ${stderr.trim()}`));
                try {
                    resolve(JSON.parse(stdout.trim()));
                } catch (error) {
                    reject(new Error(`Invalid DSH test output: ${error.message}; stderr=${stderr.trim()}`));
                }
            });
            child.stdin.end(wrapped);
        });
    }

    const apiSource = `
const host = '${authority}';
const base = 'http://' + host;
const origin = 'https://' + host;
let path;
if (${gateway}) {
    const ticket = await fetch(base + '/fixture-entry', { redirect: 'manual' });
    if (ticket.status !== 302) throw new Error('missing test ticket');
    path = ticket.headers.get('location');
} else {
    path = '/?token=' + encodeURIComponent(readFileSync('/run/bento/launch-token', 'utf8').trim());
}
const entry = await fetch(base + path, { redirect: 'manual' });
if (entry.status !== 303) throw new Error('DSH launch token exchange failed');
const cookie = entry.headers.getSetCookie().map((value) => value.split(';')[0]).join('; ');
if (!cookie) throw new Error('DSH auth cookie missing');
async function rpc(method, args) {
  const rpcId = crypto.randomUUID();
  const response = await fetch(base + '/api/' + method, {
    method: 'POST', headers: { origin, cookie, 'content-type': 'application/json' },
    body: JSON.stringify({ type: 'client-request', rpcId, method, payload: { args } }),
  });
  return { response, value: await response.json() };
}
const sessionId = 'capacity-' + crypto.randomUUID();
const session = await rpc('session/create', { request: { cwd: '/workspace', sessionId } });
if (session.response.status !== 200 || session.value.result?.ok !== true) throw new Error('DSH session creation failed');
`;

    async function upload(container, name, size) {
        const source = `${apiSource}
const bytes = Buffer.alloc(${size}, 0x5a);

const available = () => statfsSync('/workspace').bavail;
let minBlocks = available();
const monitor = setInterval(() => { minBlocks = Math.min(minBlocks, available()); }, 1);
const start = Date.now();
try {
  const response = await fetch(base + '/api/session/uploadFileBinary?' + new URLSearchParams({ sessionId, name: ${JSON.stringify(name)} }), {
    method: 'POST', headers: { origin, cookie, 'content-type': 'application/octet-stream' }, body: bytes,
  });
  let value;
  try { value = await response.json(); } catch { value = {}; }
  const reason = value.error?.details?.reason;
  const noSpace = response.status === 507 || (value.ok === false && ['ENOSPC', 'EDQUOT'].includes(reason));
  await report({
    start, end: Date.now(), minBlocks, reason, code: value.error?.code, noSpace,
    status: response.status, ok: value.ok === true,
    bytes: value.value?.file?.bytes ?? null,
    sha256: value.value?.file?.attachmentId?.replace(/^sha256:/, '') ?? null,
  });
} catch (error) {
  await report({ start, end: Date.now(), minBlocks, status: 0, ok: false, error: error.name, cause: error.cause?.code });
} finally { clearInterval(monitor); }
`;
        return runNode(container, source);
    }

    async function readLargeFile(container) {
        const source = `${apiSource}
const rpcId = crypto.randomUUID();
const start = Date.now();
const response = await fetch(base + '/api/workspaceFiles/readBytes', {
  method: 'POST', headers: { origin, cookie, 'content-type': 'application/json' },
  body: JSON.stringify({ type: 'client-request', rpcId, method: 'workspaceFiles/readBytes', payload: { args: { workspaceFileScopeId: sessionId, path: '/workspace/native-large.bin', options: {} } } }),
});
if (!response.ok) throw new Error('DSH readBytes HTTP ' + response.status);
const form = await response.formData();
const metadata = JSON.parse(form.get('metadata'));
if (metadata.rpcId !== rpcId || !metadata.result?.ok || !metadata.result.value.eof) throw new Error('Incomplete native read');
const attachment = metadata.attachments?.find((item) => item.codec === 'bytes' && item.path?.[0] === 'data');
const blob = attachment && form.get(attachment.part);
if (!(blob instanceof Blob)) throw new Error('DSH readBytes payload missing');
const bytes = Buffer.from(await blob.arrayBuffer());
const hash = (${digest.toString()})(bytes);
await report({ start, end: Date.now(), bytes: bytes.length, sha256: hash, });
`;
        return runNode(container, source);
    }

    try {
        const [alice, bob] = [start(0), start(1)];
        const marker = await upload(alice, 'original.bin', 4096);
        assert.equal(marker.ok, true);
        const checkFile = (container, name, bytes, fill) => {
            const hash = digest(Buffer.alloc(bytes, fill));
            const path = `/workspace/.dsh/attachments/v1/files/${hash.slice(0, 2)}/${hash}/${name}`;
            assert.equal(docker(['exec', container, 'sha256sum', path]).split(' ')[0], hash);
        };
        const free = () =>
            Number(docker(['exec', alice, 'df', '-Pk', '/workspace']).split('\n').at(-1).trim().split(/\s+/)[3]);
        const baseline = free();
        checkFile(alice, 'original.bin', 4096, 0x5a);
        const fillerMiB = 112;
        docker([
            'exec',
            alice,
            'sh',
            '-c',
            `dd if=/dev/zero of=/workspace/.capacity-filler bs=1M count=${fillerMiB} conv=fsync >/dev/null 2>&1`,
        ]);
        const usage = docker(['exec', alice, 'df', '-Pk', '/workspace']);
        console.log(
            JSON.stringify({
                storage: 'tmpfs',
                sizeMiB,
                aliceFillerMiB: fillerMiB,
                usage: usage.split('\n').at(-1),
            }),
        );

        const aliceFailure = upload(alice, 'alice-retry.bin', largeBytes);
        const bobLarge = upload(bob, 'bob-large.bin', largeBytes);
        const [failed, bobUploaded] = await Promise.all([aliceFailure, bobLarge]);
        const afterFailure = free();
        console.log(JSON.stringify({ failed, bobUploaded, baseline, afterFailure }));
        assert.equal(failed.ok, false);
        checkFile(alice, 'original.bin', 4096, 0x5a);
        checkFile(bob, 'bob-large.bin', largeBytes, 0x5a);
        assert.equal(bobUploaded.ok, true, 'Bob upload must complete while Alice storage is full');
        assert.equal(bobUploaded.bytes, largeBytes);
        assert.equal(bobUploaded.sha256, digest(Buffer.alloc(largeBytes, 0x5a)));

        docker(['exec', alice, 'rm', '-f', '/workspace/.capacity-filler']);
        const reclaimed = free();
        assert.ok(reclaimed >= afterFailure + fillerMiB * 1024);
        const aliceRetry = await upload(alice, 'alice-retry.bin', largeBytes);
        assert.equal(aliceRetry.ok, true, 'Alice retry must succeed after reclaiming capacity');
        assert.equal(aliceRetry.bytes, largeBytes);
        assert.equal(aliceRetry.sha256, digest(Buffer.alloc(largeBytes, 0x5a)));

        checkFile(alice, 'original.bin', 4096, 0x5a);
        checkFile(alice, 'alice-retry.bin', largeBytes, 0x5a);
        for (const container of [alice, bob]) {
            docker([
                'exec',
                container,
                'node',
                '-e',
                `require('node:fs').writeFileSync('/workspace/native-large.bin', Buffer.alloc(${readBytes}, 0xa5))`,
            ]);
        }
        const hash = digest(Buffer.alloc(readBytes, 0xa5));
        const downloads = await Promise.all([alice, bob].map((container) => readLargeFile(container)));
        for (const result of downloads) {
            assert.equal(result.bytes, readBytes);
            assert.equal(result.sha256, hash);
        }
        const overlap = (a, b) => Math.min(a.end, b.end) - Math.max(a.start, b.start);
        const uploadMs = overlap(failed, bobUploaded);
        const downloadMs = overlap(...downloads);
        console.log(
            JSON.stringify({
                reclaimed,
                aliceRetry,
                downloads,
                uploadMs,
                downloadMs,
                image,
            }),
        );
        await new Promise((resolve) => setTimeout(resolve, 10000));
        const settled = containers.map((name) =>
            Number(docker(['exec', name, 'cat', '/sys/fs/cgroup/memory.current'])),
        );
        // Read both ends of established loopback connections inside each isolated network namespace.
        const established = containers.map(
            (name) =>
                docker(['exec', name, 'cat', '/proc/net/tcp', '/proc/net/tcp6'])
                    .split('\n')
                    .filter((line) => line.trim().split(/\s+/)[3] === '01').length,
        );
        console.log(JSON.stringify({ gateway, settled, established }));
        assert.deepEqual(established, [0, 0], 'connections still established after idle period');
        assert.ok(
            downloads.every((item, i) => settled[i] < item.memoryBytes.peak),
            'memory did not fall below sampled peak',
        );
        assert.ok(uploadMs > 0 && downloadMs > 0, 'requests did not overlap');
        assert.ok(failed.minBlocks === 0, 'volume exhaustion unconfirmed');
        assert.ok(failed.noSpace, 'client did not receive an identifiable storage limit');
        assert.equal(failed.status, 200);
        assert.equal(failed.code, 'session/attachment-invalid');
        assert.equal(failed.reason, 'ENOSPC');
    } finally {
        if (containers.length) docker(['rm', '-f', ...containers]);
    }
}
