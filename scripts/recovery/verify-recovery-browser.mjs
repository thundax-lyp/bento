// Browser checks for the isolated recovery rehearsals. State contains only
// isolated test credentials and must stay outside the checkout.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { connect } from 'node:net';
import { once } from 'node:events';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';

import { recoveryDockerContext, recoveryFixture } from './fixtures.mjs';
import { destructionFlow, readWorkspacePdf } from '../acceptance/ben-a03-destruction.mjs';

const fixtureConfig = recoveryFixture();
const { name: worker, domain, port, managedMedia, sourceLoss } = fixtureConfig;
const dockerContext = recoveryDockerContext(fixtureConfig);
const operator = managedMedia && process.env.BENTO_A01_OPERATOR_USER ? 'OPERATOR' : 'ALICE';
const issuer = `https://login.${domain}:${port}/realms/${worker}`;
const [phase, fixture, statePath, playwright] = process.argv.slice(2);
assert(['prepare', 'active', 'release', 'release-restored', 'mutate', 'verify', 'disposition'].includes(phase) && fixture && statePath && playwright,
    'Usage: verify-recovery-browser.mjs prepare|active|release|release-restored|mutate|verify|disposition FIXTURE_DIR PRIVATE_STATE PLAYWRIGHT_MODULE');
if (sourceLoss) {
    const [platform] = JSON.parse(execFileSync('docker',
        ['--context', dockerContext, 'inspect', worker + '-platform'], { encoding: 'utf8' }));
    const ingress = platform.HostConfig.PortBindings['30443/tcp'] ?? [];
    assert(platform.State.Running && platform.Config.Labels['bento.run'] === worker &&
        Object.keys(platform.NetworkSettings.Networks).join() === worker &&
        ingress.length === 1 && ingress[0].HostIp === '127.0.0.1' && ingress[0].HostPort === String(port),
    'Unexpected source-loss browser fixture');
}
const { chromium } = await import(pathToFileURL(playwright).href);
const portal = `https://portal.${domain}:${port}`;
const timeout = 120_000;
const check = (value, description) => assert.ok(value, description);
const status = (actual, expected) => check(expected.includes(actual), `HTTP ${actual}, expected ${expected.join('/')}`);
const flow = destructionFlow({ portal, status, check, timeout });
const proxy = createServer();
proxy.on('connect', (request, client, head) => {
    const address = request.url.match(/^([a-z0-9.-]+):(\d+)$/);
    if (!address || !(((address[1] === `portal.${domain}` || address[1] === `login.${domain}`) &&
        address[2] === String(port)) || (address[1].endsWith(`.apps.${domain}`) && address[2] === '443'))) {
        client.destroy();
        return;
    }
    const server = connect(port, '127.0.0.1', () => {
        client.write('HTTP/1.1 200 Connection Established\r\n\r\n');
        server.write(head);
        client.pipe(server).pipe(client);
    });
    client.on('error', () => server.destroy());
    client.on('close', () => server.destroy());
    server.on('error', () => client.destroy());
});
proxy.listen(0, '127.0.0.1');
await once(proxy, 'listening');
const proxyConfig = { server: `http://127.0.0.1:${proxy.address().port}` };

const browser = await chromium.launch({
    proxy: proxyConfig,
    executablePath: process.env.BENTO_RECOVERY_BROWSER ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    args: [
        `--host-resolver-rules=MAP *.${domain} 127.0.0.1:${port}`,
        '--ignore-certificate-errors-spki-list=' + readFileSync(join(fixture, 'tls-spki.txt'), 'utf8').trim(),
    ],
});

async function login(label) {
    const context = await browser.newContext({ proxy: proxyConfig });
    const page = await context.newPage();
    let response;
    for (let attempt = 0; attempt < 10; attempt++) {
        response = await page.goto(portal + '/login', { timeout });
        if (![502, 503].includes(response.status())) break;
        await delay(1000);
    }
    const location = new URL(page.url());
    check(response.status() === 200, `OIDC login HTTP ${response.status()} at ${location.hostname}${location.pathname}`);
    await page.locator('input[name=username]').fill(process.env['BENTO_A01_' + label + '_USER']);
    await page.locator('input[name=password]').fill(process.env['BENTO_A01_' + label + '_PASSWORD']);
    await page.locator('#kc-login').click();
    await page.waitForURL(portal + '/**', { timeout });
    return { context, page };
}

async function post(account, path, data, expected) {
    const response = await account.context.request.post(portal + path, {
        headers: { Origin: portal, 'Idempotency-Key': randomUUID() }, data, timeout,
    });
    status(response.status(), [expected]);
    return response.json();
}

async function summary(account) {
    const response = await account.context.request.get(portal + '/api/v1/workspaces/default');
    status(response.status(), [200]);
    return response.json();
}

async function enter(account) {
    await account.page.goto(portal + '/');
    const open = account.page.locator('#open');
    await open.click();
    const deadline = Date.now() + timeout;
    const entered = url => url.hostname.endsWith(`.apps.${domain}`);
    while (!entered(new URL(account.page.url()))) {
        const remaining = deadline - Date.now();
        check(remaining > 0, 'Portal did not open the Workspace');
        try {
            await account.page.waitForURL(entered, { timeout: Math.min(remaining, 5000), waitUntil: 'commit' });
        } catch (error) {
            if (error.name !== 'TimeoutError') throw error;
            const resume = account.page.getByRole('button', { name: '继续查询', exact: true });
            if (await resume.isVisible() && await resume.isEnabled()) await resume.click();
            else if (await open.isVisible() && await open.isEnabled()) {
                const label = await open.innerText();
                check(label === '进入 DSH', 'Unexpected portal state: ' + label);
                await open.click();
            }
        }
    }
    return new URL(account.page.url()).origin;
}

function postgres(sql) {
    const args = ['--context', dockerContext, 'exec', worker + '-db', 'psql',
        '-U', 'bento', '-d', phase === 'release-restored' ? 'bento_recovery' : 'bento', '-XqAt', '-v', 'ON_ERROR_STOP=1', '-c', sql];
    const output = execFileSync('docker', args, { encoding: 'utf8', timeout }).trim();
    return output && JSON.parse(output);
}

function binding(workspaceId) {
    assert.match(workspaceId, /^[0-9a-f-]{36}$/);
    return postgres(`SELECT to_jsonb(w) FROM default_workspace w WHERE workspace_id = '${workspaceId}'`);
}

function sandboxCommand(...args) {
    return execFileSync('docker', ['--context', dockerContext, 'exec',
        worker + '-sandbox', 'kubectl', ...args], { encoding: 'utf8', timeout }).trim();
}

function setDestructionReclaimPolicy(subject) {
    const claim = 'workspace-' + createHash('sha256').update(subject.workspaceId).digest('hex').slice(0, 32);
    const pvc = JSON.parse(sandboxCommand('-n', 'bento-sandbox', 'get', 'pvc', claim, '-o', 'json'));
    const pv = JSON.parse(sandboxCommand('get', 'pv', pvc.spec.volumeName, '-o', 'json'));
    assert.equal(pvc.metadata.uid + '/' + pv.metadata.uid, subject.volume);
    assert.equal(pv.spec.csi.driver, 'hostpath.csi.k8s.io');
    sandboxCommand('patch', 'pv', pv.metadata.name, '--type=json', '-p', JSON.stringify([
        { op: 'test', path: '/metadata/uid', value: pv.metadata.uid },
        { op: 'replace', path: '/spec/persistentVolumeReclaimPolicy', value: 'Delete' },
    ]));
}

async function observeDestruction(operationPath) {
    const operation = operationPath.split('/').at(-1);
    assert.match(operation, /^[0-9a-f-]{36}$/);
    const annotation = 'bento.so/destruction-started-at';
    const deadline = Date.now() + timeout;
    while (Date.now() < deadline) {
        const target = postgres(`SELECT target FROM workspace_destruction_operation WHERE operation_id = '${operation}'`);
        if (target && !sandboxCommand('get', 'pv', target.PVName, '--ignore-not-found', '-o', 'name')) {
            const name = 'dsh-' + createHash('sha256').update(target.Released.Key).digest('hex').slice(0, 32);
            const sandbox = JSON.parse(sandboxCommand('-n', 'bento-sandbox', 'get', 'sandbox', name, '-o', 'json'));
            const started = sandbox.metadata.annotations[annotation];
            assert.ok(started, 'Sandbox destruction checkpoint missing');
            execFileSync('docker', ['--context', dockerContext, 'exec', '-i',
                '-e', 'BENTO_KUBECONFIG=/etc/rancher/k3s/k3s.yaml', '-e', 'BENTO_KUBE_CONTEXT=default',
                '-e', 'BENTO_KUBE_NAMESPACE=bento-sandbox',
                '-e', 'BENTO_DESTRUCTION_EVIDENCE_NAMESPACE=bento-destruction-evidence',
                worker + '-sandbox', '/tmp/hostpath-destruction'], {
                input: JSON.stringify({ Target: target, StartedAt: started }), timeout,
                stdio: ['pipe', 'ignore', 'inherit'],
            });
            return;
        }
        await delay(1000);
    }
    throw new Error('Original PV did not complete online deletion');
}


async function waitOperation(account, id, workspaceId) {
    const deadline = Date.now() + timeout;
    while (Date.now() < deadline) {
        const response = await account.context.request.get(portal + '/api/v1/operations/' + id);
        status(response.status(), [200]);
        const result = await response.json();
        if (result.status === 'succeeded') return result;
        const row = binding(workspaceId);
        const close = result.closeOperationId ?? (result.kind === 'exit' ? null : id);
        if (close) {
            try {
                execFileSync('docker', ['--context', dockerContext, 'exec', '-i',
                    '-e', 'BENTO_KUBECONFIG=/tmp/bento-local-fence.json', '-e', 'BENTO_KUBE_CONTEXT=default',
                    '-e', 'BENTO_KUBE_NAMESPACE=bento-sandbox', '-e', 'BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence',
                    worker + '-sandbox', '/tmp/hostpath-fence'], {
                    timeout: 28_000, stdio: ['pipe', 'ignore', 'ignore'],
                    input: JSON.stringify({ WorkspaceID: workspaceId, MemberID: row.member_id,
                        Key: row.allocation_key, Template: row.template, OperationID: close, Instance: row.instance,
                        BindingVersion: row.version, Volume: row.volume }),
                });
            } catch (error) {
                if (!Number.isInteger(error.status)) throw error;
            }
        }
        await delay(1000);
    }
    throw new Error('Write release or exit did not complete for ' + workspaceId);
}

function save(state) {
    writeFileSync(statePath, JSON.stringify(state), { mode: 0o600 });
}

async function rpc(account, origin, method, args) {
    const rpcId = randomUUID();
    const response = await account.context.request.post(origin + '/api/' + method, {
        headers: { Origin: origin }, data: { type: 'client-request', rpcId, method, payload: { args } }, timeout,
    });
    status(response.status(), [200]);
    const result = await response.json();
    assert.equal(result.rpcId, rpcId);
    assert.ok(result.result?.ok);
    return result.result.value;
}

async function prepare() {
    const admin = await login(operator);
    if (managedMedia && operator === 'OPERATOR') {
        for (const label of ['ALICE', 'BOB']) {
            await post(admin, '/api/v1/ops/members', {
                issuer, subject: process.env['BENTO_P08_' + label + '_SUBJECT'], reason: 'P08 synthetic Workspace',
            }, 200);
        }
    }
    const alice = await login('ALICE');
    const bob = await login('BOB');
    const third = JSON.parse(readFileSync(join(fixture, 'realm.json'))).users.find(user => user.username === 'unadmitted');
    const member = await post(admin, '/api/v1/ops/members', {
        issuer, subject: third.id, reason: 'P08 fixture',
    }, 200);
    const revoked = await login('DENIED');
    const subjects = {};
    for (const [name, account] of Object.entries({ alice, bob, revoked })) {
        const origin = await enter(account);
        const { workspaceId } = await summary(account);
        const row = binding(workspaceId);
        const { member_id: memberId, volume } = row;
        const input = readFileSync(join(fixture, 'smoke.pdf'));
        const file = `p08-${randomUUID()}.pdf`;
        const source = { name: file, path: '/workspace/' + file, bytes: input.length,
            sha256: createHash('sha256').update(input).digest('hex') };
        // Seed only the synthetic writer, then verify through the authenticated native DSH API.
        const pod = 'dsh-' + createHash('sha256').update(row.allocation_key).digest('hex').slice(0, 32);
        const writer = JSON.parse(sandboxCommand('-n', 'bento-sandbox', 'get', 'pod', pod, '-o', 'json'));
        assert.ok(row.instance && !row.closing && !row.released);
        assert.equal(writer.metadata.uid, row.instance);
        execFileSync('docker', ['--context', dockerContext, 'exec', '-i', worker + '-sandbox', 'kubectl',
            '-n', 'bento-sandbox', 'exec', '-i', pod, '-c', 'dsh', '--', 'node', '-e',
            "const fs = require('node:fs'); fs.writeFileSync(process.argv[1], fs.readFileSync(0), {flag:'wx'})",
            source.path], { input, timeout });
        await readWorkspacePdf(account, origin, source, status, check, timeout);
        const marker = 'p08-' + randomUUID();
        const settings = (await rpc(account, origin, 'settings/describe', {})).namespaces.find(item => item.ns === 'ui-theme');
        const updated = await rpc(account, origin, 'settings/update', {
            ns: 'ui-theme', patch: { textFontFamily: marker }, expectedRevision: settings.revision,
        });
        assert.equal(updated.user.textFontFamily, marker);
        const oldSession = await account.context.storageState();
        const release = await post(account, `/api/v1/workspaces/${workspaceId}/release`, undefined, 202);
        await waitOperation(account, release.operationId, workspaceId);
        subjects[name] = { origin, workspaceId, memberId, volume, source, marker, oldSession };
    }
    assert.equal(subjects.revoked.memberId, member.memberId);
    save({ subjects });
    console.log(JSON.stringify(Object.fromEntries(Object.entries(subjects).map(([name, value]) =>
        [name, { workspaceId: value.workspaceId, volume: value.volume, bytes: value.source.bytes }]))));
}

async function mutate(state) {
    const alice = await login(operator);
    const bob = await login('BOB');
    const { subjects } = state;
    await flow.request(bob.context, subjects.bob.workspaceId);
    for (const subject of [subjects.revoked, subjects.bob]) {
        const exit = await post(alice, `/api/v1/ops/members/${subject.memberId}/exit`, { reason: 'P08 post-backup exit' }, 202);
        await waitOperation(alice, exit.operationId, subject.workspaceId);
    }
    setDestructionReclaimPolicy(subjects.bob);
    const destruction = await flow.destroy(alice.context, subjects.bob.workspaceId, subjects.bob.memberId,
        observeDestruction);
    save({ ...state, destruction });
    console.log(JSON.stringify({ destroyed: destruction.operationId, state: destruction.workspaceState }));
}

async function verify(state) {
    const { subjects, destruction } = state;
    for (const subject of Object.values(subjects)) {
        const old = await browser.newContext({ storageState: subject.oldSession, proxy: proxyConfig });
        const result = await old.request.get(portal + '/api/v1/workspaces/default', { maxRedirects: 0 });
        status(result.status(), [401]);
        const oldGateway = await old.request.get(subject.origin + '/', { maxRedirects: 0 });
        status(oldGateway.status(), [401]);
        await old.close();
    }
    for (const label of ['BOB', 'DENIED']) {
        const denied = await login(label);
        const result = await denied.context.request.get(portal + '/api/v1/workspaces/default', { maxRedirects: 0 });
        status(result.status(), [401]);
    }
    const alice = await login('ALICE');
    const origin = await enter(alice);
    assert.equal((await summary(alice)).workspaceId, subjects.alice.workspaceId);
    const read = await readWorkspacePdf(alice, origin, subjects.alice.source, status, check, timeout);
    const settings = (await rpc(alice, origin, 'settings/describe', {})).namespaces.find(item => item.ns === 'ui-theme');
    assert.equal(settings.user.textFontFamily, subjects.alice.marker);
    console.log(JSON.stringify({ read, dshConfig: true, oldSessionsDenied: 3, oldGatewayGrantsDenied: 3,
        freshRevokedDenied: 2 }));
    const admin = operator === 'ALICE' ? alice : await login(operator);
    const response = await admin.context.request.get(portal + '/api/v1/operations/' + destruction.operationId);
    status(response.status(), [200]);
    const restored = await response.json();
    assert.equal(restored.workspaceState, 'destroyed');
    assert.equal(restored.onlineDeletion, 'confirmed');
    console.log(JSON.stringify({ originalWorkspace: subjects.alice.workspaceId, originalVolume: subjects.alice.volume,
        read, dshConfig: true, oldSessionsDenied: 3, oldGatewayGrantsDenied: 3, freshRevokedDenied: 2, destroyed: restored.operationId }));
}

try {
    if (phase === 'prepare') {
        await prepare();
    } else if (phase === 'active') {
        const alice = await login('ALICE');
        await enter(alice);
        console.log(JSON.stringify({ runningWorkspace: (await summary(alice)).workspaceId }));
    } else if (phase === 'release' || phase === 'release-restored') {
        const alice = await login('ALICE');
        const { workspaceId } = await summary(alice);
        const release = await post(alice, `/api/v1/workspaces/${workspaceId}/release`, undefined, 202);
        await waitOperation(alice, release.operationId, workspaceId);
        console.log(JSON.stringify({ releasedWorkspace: workspaceId, operationId: release.operationId }));
    } else {
        const state = JSON.parse(readFileSync(statePath));
        if (phase === 'disposition') {
            const alice = await login(operator);
            const response = await alice.context.request.get(portal + '/api/v1/operations/' + state.destruction.operationId);
            status(response.status(), [200]);
            const { onlineDeletion, backupState, backupRetainUntil, backupDisposedAt } = await response.json();
            assert.equal(onlineDeletion, 'confirmed');
            assert.equal(backupState, process.env.BENTO_EXPECT_BACKUP_STATE);
            const { page } = alice;
            await page.goto(portal + '/ops/disposition');
            await page.locator('#query input[name=workspace]').fill(state.subjects.bob.workspaceId);
            await page.locator('#query button').click();
            await page.locator('#details').waitFor({ state: 'visible' });
            const fields = await page.locator('#details dt').evaluateAll(terms =>
                Object.fromEntries(terms.map(term => [term.textContent, term.nextElementSibling.textContent])));
            assert.equal(fields['Workspace ID'], state.subjects.bob.workspaceId);
            assert.equal(fields['在线删除'], '已确认');
            assert.equal(fields['备份'], {
                retained: '备份仍在保留期', pending_confirmation: '待确认', expired_disposed: '到期处置已确认',
            }[backupState]);
            if (backupState === 'retained') assert.ok(Number.isFinite(Date.parse(backupRetainUntil)));
            if (backupState === 'expired_disposed') assert.ok(Number.isFinite(Date.parse(backupDisposedAt)));
            assert.equal(fields['备份保留至'], backupRetainUntil);
            assert.equal(fields['备份处置确认时间'], backupDisposedAt);
            console.log(JSON.stringify({ onlineDeletion, backupState, backupRetainUntil, backupDisposedAt,
                portal: fields['备份'] }));
        } else {
            await (phase === 'mutate' ? mutate(state) : verify(state));
        }
    }
} catch (error) {
    // Playwright's request call log can include test cookies.
    console.error(error.message.split('\n')[0]);
    process.exitCode = 1;
} finally {
    await browser.close();
    proxy.close();
}
