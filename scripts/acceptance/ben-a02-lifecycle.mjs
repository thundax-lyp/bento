import { execFile } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';

const execute = promisify(execFile);
const digest = bytes => createHash('sha256').update(bytes).digest('hex');

export async function uploadPdf(page, origin, source, input, status, check) {
    await page.getByRole('button', { name: '导入 PDF', exact: true })
        .and(page.locator('button:enabled')).waitFor();
    const field = page.getByLabel('选择要导入 Workspace 的 PDF');
    await field.waitFor({ state: 'attached' });
    const receipt = page.waitForResponse(response => {
        const url = new URL(response.url());
        return url.origin === origin && url.pathname === '/api/bento/workspace-pdf' && response.request().method() === 'POST';
    });
    receipt.catch(() => {});
    await field.setInputFiles({ name: source.name, mimeType: 'application/pdf', buffer: input });
    const response = await receipt;
    status(response.status(), [201]);
    const saved = await response.json();
    check(saved.path === source.path && saved.bytes === source.bytes && saved.sha256 === source.sha256,
        'Browser upload receipt differs from source');
    await page.locator('[data-bento-pdf-status]').filter({ hasText: source.path }).waitFor();
}

export async function readPdf(page, origin, source, timeout, check) {
    const sessionId = 'session-' + randomUUID();
    const response = await page.evaluate(async ({ origin, path, sessionId, timeout }) => {
        if (location.origin !== origin) throw new Error('Unexpected DSH origin');
        const signal = AbortSignal.timeout(timeout);
        async function rpc(method, args) {
            const rpcId = crypto.randomUUID();
            const response = await fetch('/api/' + method, {
                method: 'POST', headers: { 'Content-Type': 'application/json' }, redirect: 'error', signal,
                body: JSON.stringify({ type: 'client-request', rpcId, method, payload: { args } }),
            });
            if (!response.ok) throw new Error('DSH RPC returned HTTP ' + response.status);
            const parts = response.headers.get('content-type')?.startsWith('multipart/form-data')
                ? await response.formData() : null;
            const envelope = parts ? JSON.parse(parts.get('metadata')) : await response.json();
            if (envelope.rpcId !== rpcId || !envelope.result?.ok) throw new Error('Invalid DSH RPC response');
            return { envelope, value: envelope.result.value, parts };
        }
        const created = await rpc('session/create', { request: { cwd: '/workspace', sessionId } });
        if (created.value.sessionId !== sessionId) throw new Error('DSH did not create the requested session');
        const { envelope, value, parts } = await rpc('workspaceFiles/readBytes', {
            workspaceFileScopeId: sessionId, path, options: {},
        });
        const attachment = envelope.attachments?.find(item =>
            item.codec === 'bytes' && item.path?.length === 1 && item.path[0] === 'data');
        const blob = attachment && parts?.get(attachment.part);
        if (!(blob instanceof Blob) || blob.size > 64 * 1024) throw new Error('Invalid PDF binary attachment');
        return { path: value.absolutePath, offset: value.offset, eof: value.eof, bytes: [...new Uint8Array(await blob.arrayBuffer())] };
    }, { origin, path: source.path, sessionId, timeout });
    check(response.path === source.path && response.offset === 0 && response.eof === true &&
        response.bytes.length === source.bytes && digest(Buffer.from(response.bytes)) === source.sha256,
        'DSH session read back different PDF bytes');
    return { sessionId, path: source.path, bytes: source.bytes, sha256: source.sha256 };
}

export async function runLifecycle({
    config, normalPath, browserReuse, portalCloseKind, portal, route, operationPattern, environment, login, openWorkspace, step, status, check, until, timeout,
}) {
    const { pdf, bindingCommand, fenceCommand, kinds = portalCloseKind ? [portalCloseKind] : ['stop', 'release'] } = config.lifecycle ?? {};
    check(Array.isArray(kinds) && kinds.length > 0 && new Set(kinds).size === kinds.length &&
        kinds.every(kind => kind === 'stop' || kind === 'release'), 'Configure distinct lifecycle.kinds of stop or release');
    check(typeof pdf === 'string' && pdf && Array.isArray(bindingCommand) && bindingCommand.length &&
        bindingCommand.every(arg => typeof arg === 'string' && arg), 'Configure lifecycle.pdf and lifecycle.bindingCommand');
    if (fenceCommand !== undefined) {
        check(Array.isArray(fenceCommand) && fenceCommand.length &&
            fenceCommand.every(arg => typeof arg === 'string' && arg), 'Invalid lifecycle.fenceCommand');
    }
    async function fixture(path) {
        check(typeof path === 'string' && path, 'Configure both PDF fixture paths');
        const input = await readFile(path);
        check(input.length <= 64 * 1024 && input.subarray(0, 5).toString() === '%PDF-', 'Use a small PDF of at most 64 KiB');
        const name = 'bento-a02-' + randomUUID() + '.pdf';
        const source = { name, path: '/workspace/' + name, bytes: input.length, sha256: digest(input) };
        return { input, source };
    }
    const primary = await fixture(pdf);
    const secondary = browserReuse ? await fixture(config.lifecycle.neighborPdf) : undefined;
    check(!secondary || secondary.source.sha256 !== primary.source.sha256, 'Use distinct PDF fixtures for each member');
    const headers = { Origin: portal };
    const requestOptions = { maxRedirects: 0, timeout };
    const open = async (label, requireOpen) => {
        const account = await login(label, true);
        return { ...account, ...await openWorkspace(account, requireOpen) };
    };
    async function observe(workspaceId) {
        const [command, ...args] = bindingCommand;
        const { stdout } = await execute(command, [...args, workspaceId], { timeout, maxBuffer: 8192 });
        const value = JSON.parse(stdout);
        const keys = ['workspaceId', 'pvcUid', 'pvUid', 'instanceId'];
        for (const key of keys) {
            check(/^[A-Za-z0-9_-]{1,128}$/.test(value[key] ?? '') && typeof value[key] === 'string', 'Invalid binding ' + key);
        }
        check(value.workspaceId === workspaceId, 'Observer returned a different Workspace');
        const binding = Object.fromEntries(keys.map(key => [key, value[key]]));
        check(!normalPath || value.dshStorage, 'Missing persistent DSH storage observation');
        if (value.dshStorage !== undefined) {
            const { mountPath, homePath } = value.dshStorage ?? {};
            check(mountPath === '/workspace' && homePath === '/workspace/.dsh',
                'Invalid persistent DSH storage observation');
            binding.dshStorage = { mountPath, homePath };
        }
        return binding;
    }

    async function confirmFence(operationId, oldBinding) {
        const [command, ...args] = fenceCommand;
        const { workspaceId, instanceId, pvcUid, pvUid } = oldBinding;
        const { stdout } = await execute(command, [...args, workspaceId, operationId, instanceId, pvcUid, pvUid],
            { timeout, maxBuffer: 8192 });
        const receipt = JSON.parse(stdout);
        check(receipt.runtimeStopped === true && receipt.storageFenced === true &&
            receipt.workspaceId === workspaceId && receipt.operationId === operationId &&
            receipt.instanceId === instanceId && receipt.pvcUid === pvcUid && receipt.pvUid === pvUid,
            'Fence observer did not confirm the closed binding');
        if (portalCloseKind) check(receipt.writeCapablePods === 0, 'A write-capable Pod still exists before reopen');
        if (portalCloseKind === 'release') check(receipt.originalPodAbsent === true, 'Original Pod still exists before reopen');
        const keys = ['driver', 'volumeHandle', 'source', 'nodeUid', 'requestedAt', 'storageObservedAt', 'observedAt'];
        check(keys.every(key => typeof receipt[key] === 'string' && /^[A-Za-z0-9_.:/+-]{1,128}$/.test(receipt[key])),
            'Invalid fence observation');
        return {
            ...oldBinding, operationId, runtimeStopped: true, storageFenced: true,
            ...(portalCloseKind ? { writeCapablePods: receipt.writeCapablePods } : {}),
            ...(portalCloseKind === 'release' ? { originalPodAbsent: true } : {}),
            ...Object.fromEntries(keys.map(key => [key, receipt[key]])),
        };
    }

    let current, binding, readback;
    await step('portal opens native DSH', async () => {
        current = await open('alice', false);
        return { muxStatus: current.socket.status };
    });
    async function prepareComposer(account) {
        const { page } = account;
        const preview = config.dsh?.continueSelector ? page.locator(config.dsh.continueSelector)
            : page.getByRole('button', { name: 'Continue', exact: true });
        await preview.click({ timeout: 5000 }).catch(async error => {
            if (error.name !== 'TimeoutError' || await preview.isVisible()) throw error;
        });
        if (normalPath && config.dsh?.workspaceSelector) {
            const workspace = page.locator(config.dsh.workspaceSelector).first();
            const importButton = page.getByRole('button', { name: '导入 PDF', exact: true });
            await workspace.or(importButton).first().waitFor();
            if (!await importButton.isVisible()) await workspace.click();
        } else {
            await selectWorkspaceRoot(page);
            await page.reload();
            account.socket = await account.activeSocket(account.socket);
        }
    }
    async function importFixture(account, { source, input }) {
        await prepareComposer(account);
        await uploadPdf(account.page, account.entry.origin, source, input, status, check);
        return { path: source.path, bytes: source.bytes, sha256: source.sha256 };
    }
    await step('browser imports PDF to Workspace', () => importFixture(current, primary));

    async function selectWorkspaceRoot(page) {
        const add = page.getByRole('button', { name: 'Add workspace', exact: true });
        await add.click();
        const picker = page.getByRole('dialog', { name: 'Select Workspace Directory' });
        await picker.getByRole('button', { name: 'Edit path' }).click();
        await picker.getByRole('textbox', { name: 'Edit path' }).fill('/workspace');
        await page.keyboard.press('Enter');
        await picker.getByRole('button', { name: 'Open', exact: true }).click();
        await picker.waitFor({ state: 'hidden' });
    }
    const sessions = new Set();
    const instances = new Set();
    await step('observe initial binding and read PDF in DSH session', async () => {
        binding = await observe(current.workspaceId);
        readback = await readPdf(current.page, current.entry.origin, primary.source, timeout, check);
        sessions.add(readback.sessionId);
        instances.add(binding.instanceId);
        return { binding, readback };
    });

    let neighbor, neighborBinding;
    if (normalPath) {
        await step('neighbor opens a separate Workspace from the same portal', async () => {
            neighbor = await open('bob', false);
            neighborBinding = await observe(neighbor.workspaceId);
            check(neighbor.entry.origin !== current.entry.origin &&
                ['workspaceId', 'pvcUid', 'pvUid', 'instanceId'].every(key => neighborBinding[key] !== binding[key]),
                'Neighbor and importing member share a Workspace, volume or Pod');
            return { binding: neighborBinding, muxStatus: neighbor.socket.status };
        });
    }
    if (browserReuse) {
        await step('Bob imports a distinct PDF through native DSH', () => importFixture(neighbor, secondary));
    }
    async function verifyNeighbor() {
        const httpStatus = await neighbor.page.evaluate(({ origin, timeout }) => {
            if (location.origin !== origin) throw new Error('Unexpected neighbor origin');
            return fetch('/', { cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(timeout) })
                .then(response => response.status);
        }, { origin: neighbor.entry.origin, timeout });
        status(httpStatus, [200]);
        const observed = await observe(neighbor.workspaceId);
        check(Object.keys(neighborBinding).filter(key => key !== 'dshStorage')
            .every(key => neighborBinding[key] === observed[key]), 'Neighbor binding changed');
        check(!neighbor.socket.closed, 'Neighbor WebSocket closed during member lifecycle');
        return { httpStatus, muxStatus: neighbor.socket.status, binding: observed };
    }

    async function closeAndReopen(label, source, kind) {
        const description = label === 'alice' ? kind : label + ' ' + kind;
        const previous = current;
        const oldBinding = binding;
        const request = previous.context.request;
        const workspacePath = '/api/v1/workspaces/' + encodeURIComponent(previous.workspaceId);
        const buttonName = kind === 'stop' ? '停止 Workspace' : '释放计算资源';
        const action = kind === 'stop' ? '停止' : '释放';
        let operationPath, pending, pendingStarted, closePage;
        await step(description + ' accepts close and revokes live entry', async () => {
            if (portalCloseKind) {
                closePage = await previous.context.newPage();
                await closePage.goto(portal + '/');
                await closePage.getByRole('button', { name: buttonName, exact: true }).waitFor();
            }
            pendingStarted = Date.now();
            const issued = await request.post(portal + route.access(previous.workspaceId), { ...requestOptions, headers });
            status(issued.status(), [200]);
            pending = environment((await issued.json()).entryUrl);
            check(pending.origin === previous.entry.origin && pending.pathname === '/_bento/entry' &&
                pending.searchParams.has('ticket'), 'Unexpected pending entry URL');
            check(!previous.socket.closed, 'Expected a live DSH WebSocket before close');
            let accepted;
            if (portalCloseKind) {
                closePage.once('dialog', async dialog => {
                    const message = dialog.message();
                    if (message.includes('可能中断正在运行的 DSH 任务') &&
                        message.endsWith(`确定${action}？`) && (kind !== 'release' || message.includes('可重新打开'))) {
                        await dialog.accept();
                    } else {
                        await dialog.dismiss();
                    }
                });
                const receipt = closePage.waitForResponse(response =>
                    response.url() === portal + workspacePath + '/' + kind && response.request().method() === 'POST');
                await Promise.all([receipt, closePage.getByRole('button', { name: buttonName, exact: true }).click()]);
                accepted = await receipt;
            } else {
                accepted = await request.post(portal + workspacePath + '/' + kind, {
                    ...requestOptions, headers: { ...headers, 'Idempotency-Key': randomUUID() },
                });
            }
            status(accepted.status(), [202]);
            operationPath = accepted.headers().location;
            const operation = await accepted.json();
            check(operationPattern.test(operationPath) && operationPath === '/api/v1/operations/' + operation.operationId &&
                operation.kind === kind, 'Invalid close operation receipt');
            const entryDenied = await request.get(pending.href, { ...requestOptions, timeout: 10_000 });
            status(entryDenied.status(), [404]);
            check(Date.now() - pendingStarted < 45_000, 'Pending entry denial could be due to expiry');
            await until(() => previous.socket.closed, timeout, 'Close did not disconnect DSH WebSocket');
            const sessionDenied = await request.get(previous.entry.origin + '/', requestOptions);
            status(sessionDenied.status(), [401, 403, 404]);
            return { operationPath, entryStatus: entryDenied.status(), sessionStatus: sessionDenied.status(), muxClosed: true };
        });
        await step(description + ' operation succeeds', async () => {
            const deadline = Date.now() + timeout;
            while (Date.now() < deadline) {
                const response = await request.get(portal + operationPath, {
                    ...requestOptions, timeout: Math.max(1, deadline - Date.now()),
                });
                status(response.status(), [200]);
                const operation = await response.json();
                check(operationPath.endsWith('/' + operation.operationId) && operation.kind === kind,
                    'Close polling returned a different operation');
                if (operation.status === 'succeeded') {
                    const summaryResponse = await request.get(portal + route.summary, requestOptions);
                    status(summaryResponse.status(), [200]);
                    const summary = await summaryResponse.json();
                    check(summary.workspaceId === previous.workspaceId && summary.environmentState === 'released' &&
                        !summary.appUrl, 'Workspace did not reach released state after close');
                    if (closePage) {
                        check(summary.workspaceState === 'available', 'Close did not preserve an available Workspace');
                        check(summary.closeKind === kind, 'Workspace did not read back the selected close action');
                        await closePage.getByRole('status').filter({ hasText: `Workspace 已${action}，原文件保留` }).waitFor();
                        await closePage.getByRole('button', { name: '打开 Workspace', exact: true })
                            .and(closePage.locator('button:enabled')).waitFor();
                    }
                    return { operationStatus: operation.status, environmentState: summary.environmentState,
                        ...(closePage ? { closeKind: summary.closeKind, portalConfirmed: true } : {}) };
                }
                check(['accepted', 'pending_confirmation'].includes(operation.status), 'Close operation reached an unexpected state');
                await delay(250);
            }
            check(false, 'Close operation did not succeed before timeout');
        });
        if (fenceCommand) {
            await step(description + ' verifies original CRI writer and CSI release', () =>
                confirmFence(operationPath.split('/').at(-1), oldBinding));
        }
        if (neighbor) await step(description + ' leaves the neighbor accessible before reopen', verifyNeighbor);
        await step(description + ' opens fresh browser entry and preserves PVC and PV', async () => {
            current = await open(label, true);
            check(current.workspaceId === previous.workspaceId, 'Workspace changed after reopen');
            const reopened = await observe(current.workspaceId);
            check(reopened.pvcUid === binding.pvcUid && reopened.pvUid === binding.pvUid &&
                !instances.has(reopened.instanceId) && reopened.instanceId !== neighborBinding?.instanceId,
                'Reopen changed the volume or reused an existing instance');
            check(!binding.dshStorage || reopened.dshStorage,
                'Reopen lost the persistent DSH storage observation');
            instances.add(reopened.instanceId);
            binding = reopened;
            const oldSession = await request.get(previous.entry.origin + '/', requestOptions);
            status(oldSession.status(), [401, 403, 404]);
            status((await request.get(previous.entry.href, requestOptions)).status(), [404]);
            status((await request.get(pending.href, requestOptions)).status(), [404]);
            await previous.context.close();
            return { binding: reopened, oldSessionStatus: oldSession.status(), muxStatus: current.socket.status };
        });
        if (browserReuse || portalCloseKind) {
            await step(description + ' locates PDF in native DSH by filename and saved path', async () => {
                await prepareComposer(current);
                const { page } = current;
                const field = page.getByLabel('PDF 文件名或保存路径');
                const button = page.getByRole('button', { name: '查找 PDF', exact: true });
                const result = page.locator('[data-bento-pdf-find]')
                    .filter({ hasText: `已找到 ${source.path}（${source.bytes} 字节）` });
                for (const value of [source.name, source.path]) {
                    await field.fill(value);
                    await button.click();
                    await result.waitFor();
                }
                return { filename: source.name, path: source.path, bytes: source.bytes };
            });
        }
        await step(description + ' reopened DSH session reads the original path and digest', async () => {
            readback = await readPdf(current.page, current.entry.origin, source, timeout, check);
            check(!sessions.has(readback.sessionId), 'Reopen reused an old DSH session');
            sessions.add(readback.sessionId);
            return readback;
        });
        if (neighbor) await step(description + ' reopen leaves the neighbor accessible', verifyNeighbor);
    }
    for (const kind of kinds) {
        await closeAndReopen('alice', primary.source, kind);
    }
    if (browserReuse) {
        [current, neighbor] = [neighbor, current];
        [binding, neighborBinding] = [neighborBinding, binding];
        instances.add(binding.instanceId);
        await closeAndReopen('bob', secondary.source, 'stop');
    }
}
