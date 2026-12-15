import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';
import { readPdf } from './ben-a02-lifecycle.mjs';
import { workspaceFixtureProxy } from './fixtures/workspace-browser-proxy.mjs';

const [module, portal, issuer, kubeconfig, fault, cluster] = process.argv.slice(2);
const namespace = 'bento-sandbox';
const writer = 'ben0604-writer';
const standby = 'ben0604-standby';
const storage = 'ben0604-storage';
const failedNode = fault === 'sandbox' ? writer : storage;
const workspacePath = '/api/v1/workspaces/default';
const marker = 'ben0604-' + randomUUID();
const run = (file, ...args) => execFileSync(file, args, { encoding: 'utf8', timeout: 30_000 }).trim();
const kube = (...args) => run('kubectl', '--kubeconfig', kubeconfig, '--context', 'default', '-n', namespace, ...args);
const get = (...args) => JSON.parse(kube('get', ...args, '-o', 'json'));
const vmStatus = name => run('limactl', 'list', name, '--format', '{{.Status}}');
const check = (result, description) => assert.ok(result, description);

async function waitFor(check, stage, timeout = 120_000) {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
        const result = await check();
        if (result) return result;
        await delay(750);
    }
    assert.fail(stage);
}

function binding(node) {
    const { items } = get('pods');
    assert.equal(items.length, 1);
    const pod = items[0];
    assert.equal(pod.spec.nodeName, node);
    const claimName = pod.spec.volumes.find(volume => volume.name === 'workspace').persistentVolumeClaim.claimName;
    const claim = get('pvc', claimName);
    const volume = get('pv', claim.spec.volumeName);
    assert.equal(volume.spec.claimRef.uid, claim.metadata.uid);
    assert.deepEqual(claim.spec.accessModes, ['ReadWriteOncePod']);
    assert.equal(volume.spec.csi.driver, 'driver.longhorn.io');
    const version = kube('exec', pod.metadata.name, '-c', 'dsh', '--', 'dsh', '--version');
    assert.match(version, /\b0\.2\.2-rc\.5\b/);
    return { pod: pod.metadata.name, podUid: pod.metadata.uid, claimName, claimUid: claim.metadata.uid,
        volumeName: volume.metadata.name, volumeUid: volume.metadata.uid, node: pod.spec.nodeName, handle: volume.spec.csi.volumeHandle, version };
}

function sameVolume(before, after) {
    assert.equal(after.claimUid, before.claimUid);
    assert.equal(after.volumeUid, before.volumeUid);
}

const { chromium } = await import(pathToFileURL(module).href);
const appDomain = "apps.ben0604.test";
const proxy = await workspaceFixtureProxy(portal, { appDomain, proxyPortal: true });
let browser;

let stage = 'login';
try {
    browser = await chromium.launch({
        executablePath: process.env.BENTO_TEST_CHROMIUM,
        proxy: proxy.settings,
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
        const isApp = res => new URL(res.url()).hostname.endsWith('.' + appDomain);
        const entry = page.waitForResponse(res => isApp(res) && new URL(res.url()).pathname === '/_bento/entry', { timeout: 125_000 });
        const root = page.waitForResponse(res => isApp(res) && new URL(res.url()).pathname === '/' &&
            res.request().resourceType() === 'document', { timeout: 125_000 });
        await page.locator('#open').click();
        const [redeemed, document] = await Promise.all([entry, root]);
        console.log(JSON.stringify({ stage, entryStatus: redeemed.status(), dshStatus: document.status() }));
        assert.equal(redeemed.status(), 303);
        assert.equal(document.status(), 200);
        const app = new URL(document.url());
        assert.equal(app.search, '');
        await page.waitForURL(url => url.origin === app.origin && url.pathname === '/', { waitUntil: 'domcontentloaded' });
        return app.origin;
    }

    const page = await openPortal();
    stage = 'first entry';
    let origin = await enter(page);
    const workspaceId = (await summary()).workspaceId;

    async function readFile(deadline = Date.now() + 30_000, file = source) {
        let lastFailure;
        const remaining = deadline - Date.now();
        try {
            return await waitFor(async () => {
                const connect = page.getByRole('button', { name: 'Continue', exact: true });
                if (await connect.isVisible()) await connect.click();
                try {
                    return await readPdf(page, origin, file, Math.min(15_000, deadline - Date.now()), check);
                } catch (error) {
                    lastFailure = error.message.match(/DSH RPC returned HTTP \d+|Invalid DSH RPC response|Invalid PDF binary attachment|Unexpected DSH origin|DSH session read back different PDF bytes/)?.[0];
                    return false;
                }
            }, 'native DSH did not read the confirmed file', remaining);
        } catch (error) {
            if (lastFailure) console.error(lastFailure);
            throw error;
        }
    }
    const storageVolume = handle => get('volumes.longhorn.io', handle, '-n', 'longhorn-system');
    const stop = async () => {
        await page.goto(portal);
        const dialog = page.waitForEvent('dialog');
        const response = page.waitForResponse(res => new URL(res.url()).pathname ===
            '/api/v1/workspaces/' + workspaceId + '/stop' && res.request().method() === 'POST');
        const click = page.locator('#stop').click();
        void response.catch(() => {});
        void click.catch(() => {});
        await (await dialog).accept();
        await click;
        const accepted = await response;
        assert.equal(accepted.status(), 202);
        const location = accepted.headers().location;
        assert.match(location, /^\/api\/v1\/operations\/[\w-]+$/);
        return location;
    };
    const operation = async path => {
        const response = await browserRequest(page, path);
        assert.equal(response.status, 200);
        return JSON.parse(response.body);
    };

    stage = 'save file in DSH';
    async function writeSample(sequence, oldContainer) {
        const name = marker + '-' + sequence;
        const payload = Buffer.from('%PDF-1.4\n% ' + name + '\n%%EOF\n');
        const source = {
            name: name + '.pdf', path: '/workspace/' + name + '.pdf', bytes: payload.length,
            sha256: createHash('sha256').update(payload).digest('hex'),
        };
        if (oldContainer) {
            // Use the guest runtime independently of the unavailable node agent and gateway.
            const digest = run('limactl', 'shell', writer, '--', 'sudo', 'k3s', 'crictl', 'exec',
                oldContainer, 'node', '-e', `
                    const fs = require('node:fs');
                    const [path, data] = process.argv.slice(1);
                    fs.writeFileSync(path, Buffer.from(data, 'base64'), { flag: 'wx', flush: true });
                    console.log(require('node:crypto').createHash('sha256').update(fs.readFileSync(path)).digest('hex'));
                `, source.path, payload.toString('base64'));
            assert.equal(digest, source.sha256);
            console.log(JSON.stringify({ stage: 'old runtime write', sequence, at: Date.now(), ...source }));
            return source;
        }
        const receipt = await page.evaluate(async ({ source, bytes }) => {
            const query = new URLSearchParams({ name: source.name, sha256: source.sha256 });
            const response = await fetch('/api/bento/workspace-pdf?' + query, {
                method: 'POST',
                headers: { 'Content-Type': 'application/pdf' },
                body: new Uint8Array(bytes),
                signal: AbortSignal.timeout(15_000),
            });
            return { status: response.status, body: await response.json() };
        }, { source, bytes: [...payload] });
        assert.equal(receipt.status, 201);
        assert.deepEqual(receipt.body, { path: source.path, bytes: source.bytes, sha256: source.sha256 });
        console.log(JSON.stringify({ stage: 'confirmed write', sequence, at: Date.now(), ...source }));
        return source;
    }
    const source = await writeSample(1);
    assert.equal((await readFile()).sha256, source.sha256);

    stage = 'verify initial volume placement';
    const initial = binding(writer);
    await waitFor(() => storageVolume(initial.handle).status.robustness === 'healthy', 'Longhorn volume was not healthy');
    const replicas = get('replicas.longhorn.io', '-n', 'longhorn-system').items
        .filter(replica => replica.spec.volumeName === initial.handle && replica.status.currentState === 'running')
        .map(replica => replica.spec.nodeID).sort();
    assert.deepEqual(replicas, [standby, storage, writer]);
    console.log(JSON.stringify({ stage, cluster, workspaceId, ...initial, replicas, ...source }));

    stage = 'isolate ' + fault + ' node';
    assert.equal(get('ns', 'kube-system').metadata.uid, cluster);
    assert.equal(vmStatus(failedNode), 'Running');
    const pause = fault === 'sandbox' && process.env.BENTO_BEN0604_PAUSE_AGENT === '1';
    const containers = pause ? JSON.parse(run('limactl', 'shell', writer, '--', 'sudo', 'k3s', 'crictl',
        'ps', '--name', 'dsh', '-o', 'json')).containers.filter(c =>
        c.labels['io.kubernetes.pod.uid'] === initial.podUid && c.metadata.name === 'dsh') : [];
    if (pause) assert.equal(containers.length, 1);
    const faultAt = Date.now();
    let oldWrite;
    if (pause) {
        // The dedicated guest keeps its existing containers while the node agent cannot reconcile.
        run('limactl', 'shell', writer, '--', 'sudo', 'systemctl', 'kill', '--kill-whom=main',
            '--signal=STOP', 'k3s-agent.service');
        try {
            oldWrite = await writeSample(2, containers[0].id);
        } finally {
            run('limactl', 'stop', '--force', failedNode);
        }
    } else {
        run('limactl', 'stop', '--force', failedNode);
    }
    assert.equal(vmStatus(failedNode), 'Stopped');
    const entryAt = Date.now();
    const observer = await openPortal();
    try {
        const response = await browserRequest(observer, workspacePath);
        assert.equal(response.status, 200);
        assert.equal(JSON.parse(response.body).workspaceId, workspaceId);
    } finally {
        await observer.close();
    }
    const portalAt = Date.now();
    assert.ok(portalAt - faultAt <= 60_000, 'portal exceeded 60 seconds');
    console.log(JSON.stringify({ stage, failedNode, faultAt, entryAt, portalAt, vmStatus: vmStatus(failedNode) }));

    if (fault === 'storage') {
        stage = 'read file with storage VM down';
        await waitFor(() => storageVolume(initial.handle).status.robustness === 'degraded',
            'Longhorn did not confirm loss of a replica', Math.max(1000, 60_000 - (Date.now() - faultAt)));
        assert.equal((await readFile()).sha256, source.sha256);
        assert.equal(binding(writer).podUid, initial.podUid);
        oldWrite = await writeSample(2);
        console.log(JSON.stringify({ stage, at: Date.now(), sha256: source.sha256 }));
    }

    stage = 'confirm writer release before reopening';
    const stopPath = await stop();
    const pending = await waitFor(async () => {
        const result = await operation(stopPath);
        return result.status === 'pending_confirmation' && result;
    }, 'writer stop did not remain pending without a receipt');
    const checkpoint = await waitFor(() => {
        const sandbox = get('sandbox', initial.pod);
        const recorded = JSON.parse(sandbox.metadata.annotations?.['bento.so/stop'] ?? '{}');
        return recorded.Operation === pending.operationId && recorded.Instance === initial.podUid &&
            recorded.VolumeHandle === initial.handle && recorded;
    }, 'original stop checkpoint was not recorded');
    const denied = await browserRequest(page, workspacePath + '/open', {
        method: 'POST', headers: { 'Idempotency-Key': randomUUID() },
    });
    assert.equal(denied.status, 409);
    assert.ok(get('pods').items.every(pod => pod.metadata.uid === initial.podUid));
    assert.equal(vmStatus(failedNode), 'Stopped');
    console.log(JSON.stringify({ stage: 'reopen blocked without receipt', operationId: pending.operationId, at: Date.now() }));
    stage = 'run deployed fence observer';
    function publishFence(operation, holdPowerOff) {
        return execFileSync(process.env.BENTO_BEN0604_FENCE_BIN, [
            '-sandbox', initial.pod, '-operation', operation, '-control', 'ben0604-control', '-writer', writer,
            ...(holdPowerOff ? ['-power-off-held'] : []),
        ], {
            encoding: 'utf8', timeout: 30_000, stdio: ['ignore', 'pipe', 'pipe'],
            env: {
                ...process.env,
                BENTO_KUBECONFIG: process.env.BENTO_BEN0604_FENCE_KUBECONFIG,
                BENTO_KUBE_CONTEXT: 'default',
                BENTO_KUBE_NAMESPACE: namespace,
                BENTO_FENCE_EVIDENCE_NAMESPACE: 'bento-fence',
            },
        });
    }
    assert.throws(() => publishFence(randomUUID(), fault === 'sandbox'),
        error => error.stderr?.includes('original Longhorn stop checkpoint is unconfirmed'));
    if (fault === 'storage') {
        assert.throws(() => publishFence(pending.operationId, true),
            error => error.stderr?.includes('original VM power-off is unconfirmed'));
    }
    let lastFenceError;
    try {
        await waitFor(() => {
            try {
                publishFence(pending.operationId, fault === 'sandbox');
                return true;
            } catch (error) {
                lastFenceError = error.stderr?.trim();
                return false;
            }
        }, 'observer did not publish a receipt', 180_000);
    } catch (error) {
        console.error(lastFenceError);
        throw error;
    }
    const receipts = get('configmaps', '-n', 'bento-fence').items
        .filter(configmap => configmap.data?.evidence)
        .map(configmap => JSON.parse(configmap.data.evidence))
        .filter(evidence => evidence.Target.OperationID === pending.operationId);
    assert.equal(receipts.length, 1);
    const [evidence] = receipts;
    assert.equal(evidence.Target.Node, initial.node);
    assert.equal(evidence.Target.NodeUID, get('node', initial.node).metadata.uid);
    assert.equal(evidence.Target.Instance, initial.podUid);
    assert.equal(evidence.Target.Volume, initial.claimUid + '/' + initial.volumeUid);
    assert.equal(evidence.Target.VolumeHandle, initial.handle);
    assert.equal(evidence.Target.Driver, 'driver.longhorn.io');
    assert.equal(evidence.Target.BindingVersion, checkpoint.LonghornTarget.BindingVersion);
    assert.equal(evidence.Target.RequestedAt, checkpoint.RequestedAt);
    assert.equal(evidence.RuntimeStopped, true);
    assert.equal(evidence.StorageFenced, true);
    assert.equal(evidence.Source, fault === 'sandbox' ? 'lima-poweroff/longhorn-v1' : 'lima-cri/longhorn-v1');
    console.log(JSON.stringify({ stage, operationId: pending.operationId, source: evidence.Source,
        oldNodeUid: evidence.Target.NodeUID, oldBinding: evidence.Target.BindingVersion, at: evidence.ObservedAt }));
    const released = await waitFor(async () => {
        const result = await operation(stopPath);
        return result.status === 'succeeded' && result;
    }, 'trusted stop did not complete', 180_000);
    assert.equal((await summary()).environmentState, 'released');
    assert.equal(get('pods').items.length, 0);
    assert.equal(storageVolume(initial.handle).status.state, 'detached');
    assert.equal(vmStatus(failedNode), 'Stopped');
    const releasedAt = Date.now();
    kube('label', 'node', writer, 'ben0604-dsh-');
    kube('label', 'node', standby, 'ben0604-dsh=true');

    stage = 'reopen on the healthy node';
    await page.goto(portal);
    origin = await enter(page);
    const recovered = binding(standby);
    sameVolume(initial, recovered);
    assert.equal(recovered.handle, initial.handle);
    assert.notEqual(recovered.podUid, initial.podUid);
    assert.equal((await readFile(faultAt + 600_000)).sha256, source.sha256);
    if (oldWrite) assert.equal((await readFile(faultAt + 600_000, oldWrite)).sha256, oldWrite.sha256);
    const newWrite = await writeSample(3);
    assert.equal((await readFile(faultAt + 600_000, newWrite)).sha256, newWrite.sha256);
    const recoveredAt = Date.now();
    assert.ok(recoveredAt - faultAt <= 600_000, 'Workspace exceeded 10 minutes');
    assert.equal(get('ns', 'kube-system').metadata.uid, cluster);
    assert.equal(vmStatus(failedNode), 'Stopped');
    console.log(JSON.stringify({ stage, ...recovered, stopOperation: released.operationId, releasedAt,
        recoveredAt, portalMs: portalAt - faultAt, workspaceMs: recoveredAt - faultAt, ...source }));
} catch (error) {
    // Avoid printing browser URLs that could contain transient entry tickets.
    console.error(stage, error.stack?.match(/ben-06-04-single-node-recovery\.mjs:\d+:\d+/)?.[0],
        error.code ?? error.name, error.message?.match(/net::ERR_[A-Z_]+/)?.[0]);
    process.exitCode = 1;
} finally {
    proxy.close();
    await browser?.close();
}
