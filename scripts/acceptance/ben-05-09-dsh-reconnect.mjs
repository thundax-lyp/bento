import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { once } from 'node:events';
import { createServer } from 'node:http';
import { connect } from 'node:net';
import { setTimeout as delay } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';

const [module, portal, listener, issuer, kubeconfig] = process.argv.slice(2);
const namespace = 'bento-c-ben0509';
const writer = namespace + '-writer';
const healthy = namespace + '-healthy';
const apiNode = namespace + '-api';
const receipts = namespace + '-evidence';
const workspacePath = '/api/v1/workspaces/default';
const marker = 'ben0509-' + randomUUID();
const payload = Buffer.from('DSH attachment ' + marker);
const digest = createHash('sha256').update(payload).digest('hex');
const filename = marker + '.txt';

const run = (file, ...args) => execFileSync(file, args, { encoding: 'utf8', timeout: 15_000 }).trim();
const kube = (...args) => run('kubectl', '--kubeconfig', kubeconfig, '--context', 'default', '-n', namespace, ...args);
const docker = (...args) => run('docker', ...args);
const get = (...args) => JSON.parse(kube('get', ...args, '-o', 'json'));
const podExec = (pod, ...args) => kube('exec', pod, '-c', 'dsh', '--', ...args);
const nodeReady = (name) => get('node', name).status.conditions.find(item => item.type === 'Ready').status;

async function waitFor(check, stage, timeout = 120_000) {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
        const result = await check();
        if (result) return result;
        await delay(750);
    }
    assert.fail(stage);
}

function binding() {
    const { items } = get('pods');
    assert.equal(items.length, 1);
    const pod = items[0];
    assert.equal(pod.spec.nodeName, writer);
    const claimName = pod.spec.volumes.find(volume => volume.name === 'workspace').persistentVolumeClaim.claimName;
    const claim = get('pvc', claimName);
    const volume = get('pv', claim.spec.volumeName);
    assert.equal(volume.spec.claimRef.uid, claim.metadata.uid);
    assert.deepEqual(claim.spec.accessModes, ['ReadWriteOncePod']);
    assert.equal(volume.spec.csi.driver, 'hostpath.csi.k8s.io');
    const version = podExec(pod.metadata.name, 'dsh', '--version');
    assert.match(version, /\b0\.2\.2-rc\.5\b/);
    return { pod: pod.metadata.name, podUid: pod.metadata.uid, claimName, claimUid: claim.metadata.uid,
        volumeName: volume.metadata.name, volumeUid: volume.metadata.uid, node: pod.spec.nodeName, version };
}

function sameVolume(before, after) {
    assert.equal(after.claimUid, before.claimUid);
    assert.equal(after.volumeUid, before.volumeUid);
}

function switchPartition(action) {
    const ip = name => docker('inspect', '-f',
        '{{with index .NetworkSettings.Networks "' + namespace + '"}}{{.IPAddress}}{{end}}', name);
    const apiIP = ip(apiNode);
    assert.match(apiIP, /^\d+\.\d+\.\d+\.\d+$/);
    assert.equal(ip(writer), get('node', writer).status.addresses.find(a => a.type === 'InternalIP').address);
    docker('exec', writer, 'iptables', '-w', action, 'OUTPUT', '-d', apiIP, '-p', 'tcp', '--dport', '6443', '-j', 'DROP');
}

const { chromium } = await import(pathToFileURL(module).href);
const proxy = createServer();
const portalHost = new URL(portal).host;
const listenerPort = Number(listener.split(':').at(-1));
assert.equal(listener, '127.0.0.1:' + listenerPort);
const sockets = new Set();
proxy.on('connection', socket => {
    sockets.add(socket);
    socket.once('close', () => sockets.delete(socket));
});
proxy.on('connect', (request, client, head) => {
    if (request.url !== portalHost && !/^[a-z0-9-]+\.apps\.ben0509\.test:443$/.test(request.url)) {
        client.destroy();
        return;
    }
    const target = connect(listenerPort, '127.0.0.1', () => {
        client.write('HTTP/1.1 200 Connection Established\r\n\r\n');
        if (head.length) target.write(head);
        client.pipe(target).pipe(client);
    });
    target.on('error', () => client.destroy());
    target.on('close', () => client.destroy());
    client.on('error', () => target.destroy());
    client.on('close', () => target.destroy());
});
proxy.listen(0, '127.0.0.1');
await once(proxy, 'listening');
let browser;
let partitioned = false;
let stage = 'login';
try {
    browser = await chromium.launch({
        executablePath: process.env.BENTO_TEST_CHROMIUM,
        proxy: { server: 'http://127.0.0.1:' + proxy.address().port, bypass: '<-loopback>,127.0.0.1' },
    });
    console.log('Chromium ' + browser.version());
    const context = await browser.newContext({ ignoreHTTPSErrors: true, locale: 'en-US' });
    await context.addCookies([{ name: 'test_subject', value: 'admitted', url: issuer }]);
    async function browserRequest(page, path, options) {
        return page.evaluate(async ({ path, options }) => {
            const response = await fetch(path, { cache: 'no-store', ...options });
            return { status: response.status, body: await response.text() };
        }, { path, options });
    }
    const openPortal = async () => {
        const page = await context.newPage();
        await page.goto(portal);
        await page.locator('#open').waitFor();
        return page;
    };
    const summary = async () => {
        const observer = await openPortal();
        try {
            const response = await browserRequest(observer, workspacePath);
            assert.equal(response.status, 200);
            return JSON.parse(response.body);
        } finally {
            await observer.close();
        }
    };
    async function enter(page) {
        const isApp = res => new URL(res.url()).hostname.endsWith('.apps.ben0509.test');
        const entry = page.waitForResponse(res => isApp(res) && new URL(res.url()).pathname === '/_bento/entry', { timeout: 125_000 });
        const root = page.waitForResponse(res => isApp(res) && new URL(res.url()).pathname === '/' &&
            res.request().resourceType() === 'document', { timeout: 125_000 });
        const cdp = await context.newCDPSession(page);
        await cdp.send('Network.enable');
        const muxRequests = new Set();
        cdp.on('Network.webSocketCreated', ({ requestId, url }) => {
            if (new URL(url).pathname === '/api/remote.mux') muxRequests.add(requestId);
        });
        let muxStatus;
        cdp.on('Network.webSocketHandshakeResponseReceived', ({ requestId, response }) => {
            if (muxRequests.has(requestId)) muxStatus = response.status;
        });
        await page.locator('#open').click();
        const [redeemed, document] = await Promise.all([entry, root]);
        const connect = page.getByRole('button', { name: 'Continue', exact: true });
        await waitFor(async () => {
            if (await connect.isVisible()) await connect.click();
            return muxStatus === 101;
        }, 'native DSH mux did not upgrade', 20_000);
        await cdp.detach();
        assert.equal(redeemed.status(), 303);
        assert.equal(document.status(), 200);
        assert.equal(new URL(document.url()).search, '');
        return new URL(document.url()).origin;
    }

    let page = await openPortal();
    stage = 'first entry';
    let origin = await enter(page);
    const initial = binding();
    const workspaceId = (await summary()).workspaceId;
    async function rpc(method, args) {
        const rpcId = randomUUID();
        assert.equal(new URL(page.url()).origin, origin);
        const response = await browserRequest(page, '/api/' + method, {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, redirect: 'error',
            body: JSON.stringify({ type: 'client-request', rpcId, method, payload: { args } }),
        });
        assert.equal(response.status, 200, method);
        const envelope = JSON.parse(response.body);
        assert.equal(envelope.rpcId, rpcId, method);
        assert.ok(envelope.result?.ok, method);
        return envelope.result.value;
    }
    const theme = async () => (await rpc('settings/describe', {})).namespaces.find(ns => ns.ns === 'ui-theme');
    const history = async (sessionId) => JSON.stringify(await rpc('session/events', {
        request: { address: { kind: 'session', sessionId } },
    }));
    stage = 'create native DSH data';
    const { sessionId } = await rpc('session/create', { request: {} });
    const { receiptId, file } = await rpc('fileUploads/upload', {
        agentId: sessionId, request: { name: filename, data: payload.toString('base64') },
    });
    assert.equal(file.attachmentId, 'sha256:' + digest);
    assert.equal(file.bytes, payload.length);
    const prompt = await rpc('session/prompt', {
        request: { sessionId, requestId: randomUUID(), mode: 'queue',
            content: [{ type: 'text', text: marker }, { type: 'file', receiptId }] },
    });
    assert.ok(prompt.accepted);
    const settings = await theme();
    const updated = await rpc('settings/update', {
        ns: 'ui-theme', patch: { textFontFamily: marker }, expectedRevision: settings.revision,
    });
    assert.equal(updated.user.textFontFamily, marker);
    const containsOriginalPrompt = async () => {
        const data = await history(sessionId);
        return data.includes(marker) && data.includes(file.attachmentId);
    };
    await waitFor(containsOriginalPrompt, 'native history missing original prompt and attachment');
    async function readOriginalData(bound, reopened = true) {
        assert.ok(await containsOriginalPrompt(), 'native history did not load original prompt and attachment');
        assert.equal((await theme()).user.textFontFamily, marker);
        const root = '/workspace/.dsh/attachments/v1/files/' + digest.slice(0, 2) + '/' + digest;
        assert.equal(podExec(bound.pod, 'sha256sum', root + '/' + filename).split(/\s+/)[0], digest);
        assert.equal((await summary()).workspaceId, workspaceId);
        if (reopened) {
            await page.waitForFunction(font => document.body.style
                .getPropertyValue('--dsh-font-family-text').includes(font), marker);
        }
    }
    await readOriginalData(initial, false);
    console.log(JSON.stringify({ stage: 'initial', workspaceId, ...initial, attachmentSha256: digest }));

    stage = 'close browser tab';
    await page.close();
    assert.equal(context.pages().length, 0);
    const closedTab = await summary();
    assert.equal(closedTab.environmentState, 'ready');
    assert.equal(closedTab.closeOperationId, undefined);
    page = await openPortal();
    origin = await enter(page);
    const samePod = binding();
    assert.deepEqual(samePod, initial);
    await readOriginalData(samePod);
    console.log(JSON.stringify({ stage, ...samePod }));

    async function submitStop(confirm) {
        const dialog = page.waitForEvent('dialog');
        const click = page.locator('#stop').click();
        const warning = await dialog;
        const message = warning.message();
        if (confirm) await warning.accept();
        else await warning.dismiss();
        await click;
        assert.match(message, /可能中断正在运行的 DSH 任务/);
    }
    async function stop() {
        const response = page.waitForResponse(res => new URL(res.url()).pathname ===
            '/api/v1/workspaces/' + workspaceId + '/stop' && res.request().method() === 'POST');
        await submitStop(true);
        const accepted = await response;
        assert.equal(accepted.status(), 202);
        const location = accepted.headers().location;
        assert.match(location, /^\/api\/v1\/operations\/[\w-]+$/);
        return location;
    }
    async function operation(path) {
        const response = await browserRequest(page, path);
        assert.equal(response.status, 200);
        return JSON.parse(response.body);
    }
    const cri = uid => docker('exec', writer, 'crictl', '--runtime-endpoint',
        'unix:///run/k3s/containerd/containerd.sock', 'ps', '-q', '--label', 'io.kubernetes.pod.uid=' + uid);
    async function confirmed(path, old) {
        await waitFor(async () => (await operation(path)).status === 'succeeded', 'trusted stop did not complete');
        const result = await operation(path);
        assert.equal(result.kind, 'stop');
        assert.equal((await summary()).environmentState, 'released');
        assert.equal(get('pods').items.length, 0);
        assert.equal(cri(old.podUid), '');
        console.log(JSON.stringify({ stage: 'trusted stop', operationId: result.operationId, oldPod: old.podUid }));
    }

    stage = 'explicit stop';
    await page.goto(portal);
    await submitStop(false);
    assert.equal((await summary()).environmentState, 'ready');
    assert.deepEqual(binding(), initial);
    const normalStop = await stop();
    await confirmed(normalStop, initial);
    await page.goto(portal);
    origin = await enter(page);
    const afterStop = binding();
    sameVolume(initial, afterStop);
    assert.notEqual(afterStop.podUid, initial.podUid);
    await readOriginalData(afterStop);
    console.log(JSON.stringify({ stage, ...afterStop }));

    stage = 'writer partition';
    await page.goto(portal);
    await page.locator('#stop').waitFor();
    switchPartition('-I');
    partitioned = true;
    await waitFor(() => nodeReady(writer) === 'Unknown', 'writer never became Unknown');
    assert.equal(nodeReady(healthy), 'True');
    const partitionStop = await stop();
    await waitFor(async () => (await operation(partitionStop)).status === 'pending_confirmation',
        'stop must remain pending while writer is Unknown');
    const denied = await browserRequest(page, workspacePath + '/open', {
        method: 'POST', headers: { 'Idempotency-Key': randomUUID() },
    });
    assert.equal(denied.status, 409);
    assert.equal((await summary()).environmentState, 'closing');
    assert.deepEqual(get('pods').items.map(pod => pod.metadata.uid), [afterStop.podUid]);
    assert.equal(get('pvc', afterStop.claimName).metadata.uid, afterStop.claimUid);
    assert.equal(get('pv', afterStop.volumeName).metadata.uid, afterStop.volumeUid);
    const access = await browserRequest(page, '/api/v1/workspaces/' + workspaceId + '/access', { method: 'POST' });
    assert.equal(access.status, 404);
    assert.ok(cri(afterStop.podUid));
    assert.equal(get('configmaps', '-n', receipts).items.filter(item => item.metadata.name !== 'kube-root-ca.crt').length, 1);
    console.log(JSON.stringify({ stage, nodeReady: 'Unknown', healthy: 'True', reopen: denied.status, access: access.status,
        operationId: (await operation(partitionStop)).operationId, oldWriterRunning: true }));

    stage = 'recover writer';
    switchPartition('-D');
    partitioned = false;
    await waitFor(() => nodeReady(writer) === 'True', 'writer did not return');
    await confirmed(partitionStop, afterStop);
    await page.goto(portal);
    origin = await enter(page);
    const recovered = binding();
    sameVolume(initial, recovered);
    assert.notEqual(recovered.podUid, afterStop.podUid);
    assert.notEqual(recovered.podUid, initial.podUid);
    await readOriginalData(recovered);
    console.log(JSON.stringify({ stage, ...recovered, attachmentSha256: digest, historyLoaded: true, settingsLoaded: true }));
} catch (error) {
    // Browser errors may contain transient entry tickets or local connection data.
    console.error(stage, error.stack?.match(/ben-05-09-dsh-reconnect\.mjs:\d+:\d+/)?.[0], error.code ?? error.name, error.message?.match(/net::ERR_[A-Z_]+/)?.[0]);
    process.exitCode = 1;
} finally {
    try {
        if (partitioned) switchPartition('-D');
    } finally {
        for (const socket of sockets) socket.destroy();
        proxy.close();
        await browser?.close();
    }
}
