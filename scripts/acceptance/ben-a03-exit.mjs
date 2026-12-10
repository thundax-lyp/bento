import { execFile } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';

import { readPdf, uploadPdf } from './ben-a02-lifecycle.mjs';

const execute = promisify(execFile);

export async function runOperationsExit({
    config, portal, route, operationPattern, environment, login, openWorkspace,
    step, status, check, until, timeout, observeBinding,
}) {
    const { pdf, memberId, fenceCommand, retainedFileCommand } = config.operationsExit ?? {};
    check(config.isolated === true && typeof memberId === 'string' && memberId.trim() &&
        typeof pdf === 'string' && pdf, 'Use an isolated deployment and a dedicated exit member and PDF');
    for (const command of [fenceCommand, retainedFileCommand]) {
        check(Array.isArray(command) && command.length > 0 && command.every(arg => typeof arg === 'string' && arg),
            'Configure the fence and retained-file commands');
    }
    async function observe([command, ...args], ...parameters) {
        const { stdout } = await execute(command, [...args, ...parameters], { timeout, maxBuffer: 8192 });
        return JSON.parse(stdout);
    }
    const input = await readFile(pdf);
    check(input.length <= 64 * 1024 && input.subarray(0, 5).toString() === '%PDF-', 'Use a small PDF of at most 64 KiB');
    const name = 'bento-a03-' + randomUUID() + '.pdf';
    const source = {
        name, path: '/workspace/' + name, bytes: input.length,
        sha256: createHash('sha256').update(input).digest('hex'),
    };

    let alice, bob, a, b, original, other;
    await step('two members open distinct Workspaces with active native DSH WebSockets', async () => {
        alice = await login('alice', true);
        a = await openWorkspace(alice);
        bob = await login('bob', true);
        b = await openWorkspace(bob);
        [original, other] = await Promise.all([a, b].map(({ workspaceId }) =>
            observeBinding(config.bindingCommand, workspaceId, timeout)));
        check(Object.keys(original).every(key => original[key] !== other[key]), 'Test members share an environment binding');
        return { exiting: original, other, webSocketStatuses: [a.socket.status, b.socket.status] };
    });

    await step('both members write and read back the test file through DSH', async () => {
        for (const [account, workspace] of [[alice, a], [bob, b]]) {
            await uploadPdf(account.page, workspace.entry.origin, source, input, status, check);
            await readPdf(account.page, workspace.entry.origin, source, timeout, check);
        }
        const { path, bytes, sha256 } = source;
        return { path, bytes, sha256 };
    });

    let page, operationId, operationPath, submittedAt, effectiveAt;
    let pendingTicket, ticketAt, cookie;
    await step('operator submits exit and the portal reads the same pending operation', async () => {
        ({ page } = await login('operator', true));
        await page.getByRole('link', { name: 'Workspace 处置查询' }).click();
        await page.getByLabel('Workspace ID').fill(a.workspaceId);
        await page.getByRole('button', { name: '查询', exact: true }).click();
        await page.getByText(memberId, { exact: true }).waitFor();
        await page.getByLabel('退出原因', { exact: true }).fill('BEN-09-03 隔离验收');
        await page.getByRole('button', { name: '核对并退出' }).click();
        const dialog = page.getByRole('dialog', { name: '确认成员退出' });
        await dialog.getByText(`Workspace ${a.workspaceId} · 成员 ${memberId}`, { exact: true }).waitFor();

        cookie = (await alice.context.cookies(portal)).map(item => item.name + '=' + item.value).join('; ');
        check(cookie, 'Missing original portal session');
        ticketAt = Date.now();
        const ticket = await alice.context.request.post(portal + route.access(a.workspaceId), { headers: { Origin: portal } });
        status(ticket.status(), [200]);
        pendingTicket = environment((await ticket.json()).entryUrl);
        check(pendingTicket.origin === a.entry.origin && pendingTicket.pathname === '/_bento/entry' &&
            pendingTicket.searchParams.has('ticket'), 'Unexpected unredeemed entry ticket');

        const exitPath = '/api/v1/ops/members/' + encodeURIComponent(memberId) + '/exit';
        const submit = page.waitForResponse(response => response.url() === portal + exitPath && response.request().method() === 'POST');
        const read = page.waitForResponse(response => {
            const url = new URL(response.url());
            return url.origin === portal && operationPattern.test(url.pathname) && response.request().method() === 'GET';
        });
        void submit.catch(() => {});
        void read.catch(() => {});
        check(!a.socket.closed && !b.socket.closed, 'A member WebSocket closed before exit submission');
        submittedAt = performance.now();
        await dialog.getByRole('button', { name: '确认退出', exact: true }).click();

        const accepted = await submit;
        status(accepted.status(), [202]);
        operationPath = accepted.headers().location;
        const receipt = await accepted.json();
        operationId = receipt.operationId;
        check(operationPattern.test(operationPath) && operationPath === '/api/v1/operations/' + operationId &&
            receipt.kind === 'exit' && receipt.memberId === memberId, 'Exit returned a different operation');

        const originalRead = await read;
        status(originalRead.status(), [200]);
        check(originalRead.url() === portal + operationPath, 'Portal did not read the accepted operation');
        const pending = await originalRead.json();
        effectiveAt = Date.parse(pending.effectiveAt);
        check(pending.operationId === operationId && pending.kind === 'exit' && pending.memberId === memberId &&
            pending.status === 'pending_confirmation' && pending.workspaceState === 'closing' &&
            pending.memberState === 'revoked' && pending.writeReleased === false && !pending.retrievalChannel &&
            Number.isFinite(effectiveAt) && Date.parse(pending.disconnectRequestedAt) >= effectiveAt,
            'Exit did not show revocation while waiting for writer release');
        await page.getByText('退出清理待确认', { exact: true }).waitFor();
        await page.locator('#exit-details').getByText(operationId, { exact: true }).waitFor();
        return { operationId, status: pending.status, effectiveAt: pending.effectiveAt, disconnectRequestedAt: pending.disconnectRequestedAt };
    });

    await step('old session and entry fail, and the original WebSocket closes', async () => {
        const request = alice.context.request;
        const options = { maxRedirects: 0, timeout: Math.min(timeout, 10_000) };
        const [oldSession, oldEntry, oldEnvironment] = await Promise.all([
            request.get(portal + route.summary, { ...options, headers: { Cookie: cookie } }),
            request.get(pendingTicket.href, options),
            request.get(a.entry.origin + '/', options),
        ]);
        status(oldSession.status(), [401]);
        status(oldEntry.status(), [401, 404]);
        status(oldEnvironment.status(), [401]);
        check(Date.now() - ticketAt < 45_000, 'Entry denial may be due to ticket expiration');
        await until(() => a.socket.closed, Math.min(timeout, 30_000), 'Exit did not close the original DSH WebSocket');
        const disconnectMs = Math.ceil(a.socket.closedAt - submittedAt);
        check(disconnectMs >= 0 && disconnectMs <= 30_000 && !b.socket.closed, 'WebSocket closure timing or isolation failed');
        const denied = await login('alice', false);
        await denied.context.close();
        return { oldSession: oldSession.status(), oldEntry: oldEntry.status(), oldEnvironment: oldEnvironment.status(),
            reLogin: denied.callbackStatus, disconnectMs };
    });

    await step('trusted runtime and CSI receipt confirms release of the original writer', async () => {
        const { workspaceId, instanceId, pvcUid, pvUid } = original;
        const receipt = await observe(fenceCommand, operationId, workspaceId, instanceId, pvcUid, pvUid);
        check(receipt.exitOperationId === operationId && typeof receipt.operationId === 'string' &&
            receipt.workspaceId === workspaceId && receipt.instanceId === instanceId &&
            receipt.pvcUid === pvcUid && receipt.pvUid === pvUid &&
            receipt.runtimeStopped === true && receipt.storageFenced === true &&
            receipt.driver && receipt.volumeHandle && receipt.nodeUid && receipt.source &&
            Date.parse(receipt.requestedAt) >= effectiveAt &&
            Date.parse(receipt.storageObservedAt) >= Date.parse(receipt.requestedAt) &&
            Date.parse(receipt.observedAt) >= Date.parse(receipt.storageObservedAt), 'Receipt is not bound to the original exit writer');
        const { operationId: closeOperationId, driver, volumeHandle, nodeUid, source,
            requestedAt, storageObservedAt, observedAt } = receipt;
        return { operationId, closeOperationId, driver, volumeHandle, nodeUid, source, requestedAt, storageObservedAt, observedAt };
    });

    await step('operator refreshes the same operation and sees Workspace retention', async () => {
        const refresh = page.getByRole('button', { name: '更新退出结果' });
        const deadline = Date.now() + timeout;
        let retained;
        while (!retained && Date.now() < deadline) {
            const response = page.waitForResponse(portal + operationPath, { timeout: Math.max(1, deadline - Date.now()) });
            void response.catch(() => {});
            await refresh.click();
            const read = await response;
            status(read.status(), [200]);
            const result = await read.json();
            check(result.operationId === operationId && result.kind === 'exit' && result.memberId === memberId &&
                result.memberState === 'revoked', 'Refreshed result changed the operation or member');
            if (result.status === 'succeeded') retained = result;
            else {
                check(result.status === 'pending_confirmation' && result.workspaceState === 'closing' &&
                    result.writeReleased === false, 'Unexpected state before retention');
                await delay(500);
            }
        }
        check(retained?.workspaceState === 'retained' && retained.writeReleased === true &&
            retained.retrievalChannel === 'organization_ticket' && Date.parse(retained.retainUntil) > Date.now(),
            'Original Workspace did not reach retention after confirmed release');
        await page.getByText('退出已完成', { exact: true }).waitFor();
        const details = page.locator('#exit-details');
        for (const value of [operationId, '已确认', '保留中', '组织工单']) {
            await details.getByText(value, { exact: true }).waitFor();
        }
        return { operationId, state: retained.workspaceState, retainUntil: retained.retainUntil };
    });

    await step('original retained volume contains the identical file with a read-only mount', async () => {
        const { workspaceId, instanceId, pvcUid, pvUid } = original;
        const proof = await observe(retainedFileCommand, workspaceId, instanceId, pvcUid, pvUid, source.name);
        check(proof.workspaceId === workspaceId && proof.instanceId === instanceId && proof.pvcUid === pvcUid &&
            proof.pvUid === pvUid && proof.readOnly === true && proof.bytes === source.bytes &&
            proof.sha256 === source.sha256, 'Retained read-only volume proof differs from the original file or binding');
        return { workspaceId, pvcUid, pvUid, bytes: proof.bytes, sha256: proof.sha256, readOnly: true };
    });

    await step('the other member retains access to the same Workspace and file', async () => {
        check(!b.socket.closed, 'Exit closed the other member WebSocket');
        status((await bob.context.request.get(b.entry.origin + '/', { maxRedirects: 0 })).status(), [200]);
        const after = await observeBinding(config.bindingCommand, b.workspaceId, timeout);
        check(Object.keys(other).every(key => other[key] === after[key]), 'Unrelated Workspace binding changed');
        const { bytes, sha256 } = await readPdf(bob.page, b.entry.origin, source, timeout, check);
        return { ...after, bytes, sha256, webSocketStatus: b.socket.status };
    });
}
