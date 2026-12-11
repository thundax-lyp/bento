import { execFile } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';

import { destructionFlow, readWorkspacePdf, writeWorkspacePdf } from './ben-a03-destruction.mjs';

import { verifyExitRetrieval, verifyLockedRetrieval } from './ben-a03-retrieval.mjs';

const execute = promisify(execFile);

export async function runDispositionExit({
    config, portal, route, login, step, status, check, timeout, observeBinding,
}) {
    const { memberId, fenceCommand, dispositionAudit } = config.operationsExit;
    const { actorId, command: auditCommand } = dispositionAudit;
    check(config.isolated === true && typeof memberId === 'string' && memberId &&
        typeof actorId === 'string' && actorId, 'Configure the isolated member and expected operator');
    for (const command of [fenceCommand, auditCommand]) {
        check(Array.isArray(command) && command.length > 0 && command.every(arg => typeof arg === 'string' && arg),
            'Configure the fence and read-only exit audit commands');
    }
    async function observe([command, ...args], ...binding) {
        const { stdout } = await execute(command, [...args, ...binding], { timeout, maxBuffer: 8192 });
        return JSON.parse(stdout);
    }

    async function poll(read, message) {
        const deadline = Date.now() + timeout;
        while (Date.now() < deadline) {
            const result = await read();
            if (result) return result;
            await delay(500);
        }
        check(false, message);
    }

    let original;
    await step('member provisions an original Workspace and its CSI volume', async () => {
        const { page, context } = await login('alice', true);
        const opened = page.waitForResponse(response =>
            response.url() === portal + route.open && response.request().method() === 'POST');
        await page.locator(config.openSelector ?? '#open').click();
        status((await opened).status(), [200, 202]);
        const workspace = await poll(async () => {
            const response = await context.request.get(portal + route.summary);
            status(response.status(), [200]);
            const summary = await response.json();
            return summary.environmentState === 'ready' && summary;
        }, 'Workspace did not become ready');
        original = await observeBinding(config.bindingCommand, workspace.workspaceId, timeout);
        return original;
    });

    const { workspaceId, instanceId, pvcUid, pvUid } = original;
    const dispositionPath = '/api/v1/ops/workspaces/' + workspaceId + '/disposition';
    const { page } = await login('operator', true);
    const query = page.getByRole('button', { name: '查询', exact: true });
    const details = page.locator('#details');
    async function queryDisposition() {
        const response = page.waitForResponse(portal + dispositionPath);
        await query.click();
        const read = await response;
        status(read.status(), [200]);
        return read.json();
    }
    function field(label, value) {
        return details.locator('dt').filter({ hasText: label }).locator('+ dd')
            .and(page.getByText(value, { exact: true })).waitFor();
    }
    let operationId, operationPath, effectiveAt;
    await step('operator exits the named member through the portal and reads the original pending operation', async () => {
        await page.getByRole('link', { name: 'Workspace 处置查询' }).click();
        await page.getByLabel('Workspace ID').fill(workspaceId);
        const before = await queryDisposition();
        check(before.memberId === memberId && before.workspaceId === workspaceId &&
            before.binding.instance === instanceId && before.binding.volume === pvcUid + '/' + pvUid,
            'Portal lookup did not return the original member and binding');
        await field('归属成员', memberId);
        await page.getByLabel('退出原因', { exact: true }).fill('BEN-07-01 隔离联验');
        await page.getByRole('button', { name: '核对并退出' }).click();
        const dialog = page.getByRole('dialog', { name: '确认成员退出' });
        await dialog.getByText(`Workspace ${workspaceId} · 成员 ${memberId}`, { exact: true }).waitFor();
        const exitPath = '/api/v1/ops/members/' + encodeURIComponent(memberId) + '/exit';
        const submit = page.waitForResponse(portal + exitPath);
        await dialog.getByRole('button', { name: '确认退出', exact: true }).click();
        const accepted = await submit;
        status(accepted.status(), [202]);
        ({ operationId, effectiveAt } = await accepted.json());
        operationPath = accepted.headers().location;
        check(operationPath === '/api/v1/operations/' + operationId, 'Unexpected exit operation location');
        await page.getByText('退出清理待确认', { exact: true }).waitFor();
        const pending = await queryDisposition();
        check(pending.exit?.operationId === operationId && pending.exit.status === 'pending_confirmation' &&
            pending.exit.writeReleased === false && pending.lastObservedAt === null,
            'Pending exit projected an unconfirmed timestamp');
        await field('最近持久后端观测', '待确认');
        return { dispositionPath, operationPath, operationId, submitStatus: 202, queryStatus: 200,
            lastObservedAt: pending.lastObservedAt };
    });

    let fence;
    await step('node verifies runtime stop and CSI fencing of the original writer', async () => {
        fence = await observe(fenceCommand, operationId, workspaceId, instanceId, pvcUid, pvUid);
        check(fence.exitOperationId === operationId && fence.workspaceId === workspaceId &&
            fence.instanceId === instanceId && fence.pvcUid === pvcUid && fence.pvUid === pvUid &&
            fence.runtimeStopped === true && fence.storageFenced === true &&
            Date.parse(fence.requestedAt) >= Date.parse(effectiveAt) &&
            Date.parse(fence.storageObservedAt) >= Date.parse(fence.requestedAt) &&
            Date.parse(fence.observedAt) >= Date.parse(fence.storageObservedAt),
            'Node receipt does not confirm the original writer and volume');
        return fence;
    });

    await step('portal result and original operation match the persisted exit audit', async () => {
        const disposition = await poll(async () => {
            const result = await queryDisposition();
            return result.exit?.status === 'succeeded' && result;
        }, 'Exit did not reach retention after the node receipt');
        const audit = await observe(auditCommand, operationId, workspaceId, instanceId, pvcUid, pvUid);
        const operation = disposition.operations.find(item => item.operationId === operationId);
        check(audit?.OperationID === fence.operationId && audit.ActorID === actorId &&
            audit.MemberID === memberId && audit.WorkspaceID === workspaceId && audit.Instance === instanceId &&
            audit.Volume === pvcUid + '/' + pvUid && audit.Status === 'succeeded' &&
            Date.parse(audit.ConfirmedAt) >= Date.parse(fence.observedAt) &&
            operation?.kind === 'exit' && operation.actorId === audit.ActorID &&
            disposition.workspaceId === workspaceId && disposition.memberId === memberId &&
            disposition.binding.instance === instanceId && disposition.binding.volume === audit.Volume &&
            disposition.binding.bindingVersion === audit.BindingVersion && disposition.binding.template === audit.Template &&
            disposition.exit.operationId === operationId && disposition.exit.writeReleased === true &&
            disposition.workspaceState === 'retained' &&
            Date.parse(disposition.lastObservedAt) === Date.parse(audit.ConfirmedAt), 'Portal and exit audit differ');

        await field('归属成员', memberId);
        await field('Workspace ID', workspaceId);
        await field('实例', instanceId);
        await field('原卷', audit.Volume);
        await field('Workspace 状态', '保留中');
        await field('最近持久后端观测', disposition.lastObservedAt);
        await page.getByText('退出已完成', { exact: true }).waitFor();

        const link = page.getByRole('link', { name: '成员退出 · ' + operationId });
        check(await link.getAttribute('href') === operationPath, 'Portal link lost the original operation');
        const response = await page.request.get(portal + operationPath);
        status(response.status(), [200]);
        const originalExit = await response.json();
        check(originalExit.operationId === operationId && originalExit.memberId === memberId &&
            originalExit.status === 'succeeded' && originalExit.workspaceState === 'retained' &&
            originalExit.writeReleased === true, 'Original exit disagrees with the disposition query');

        return { dispositionPath, operationPath, queryStatus: 200, originalStatus: 200, operationId,
            closeOperationId: audit.OperationID, actorId, memberId, workspaceId, instanceId, pvcUid, pvUid,
            bindingVersion: audit.BindingVersion, lastObservedAt: disposition.lastObservedAt,
            confirmedAt: audit.ConfirmedAt, state: disposition.workspaceState, writeReleased: disposition.exit.writeReleased };
    });
}

export async function runOperationsExit({
    config, portal, route, operationPattern, environment, login, openWorkspace,
    step, status, check, until, timeout, observeBinding,
}) {
    const { pdf, memberId, fenceCommand, retainedFileCommand, destructionAuditCommand } = config.operationsExit ?? {};
    const destruction = config.operationsExit?.destruction &&
        destructionFlow({ portal, status, check, timeout });
    check(config.isolated === true && typeof memberId === 'string' && memberId.trim() &&
        typeof pdf === 'string' && pdf, 'Use an isolated deployment and a dedicated exit member and PDF');
    const retrieval = config.operationsExit?.retrieval;
    const commands = [fenceCommand, retainedFileCommand];
    if (retrieval) {
        check(typeof retrieval.actorId === 'string' && retrieval.actorId.trim(),
            'Configure the expected retrieval operator');
        commands.push(retrieval.auditCommand);
    }
    if (destruction) commands.push(destructionAuditCommand);
    const joint = retrieval && destruction;
    const releasePath = config.destructionReleasePath;
    if (joint) check(config.localFixture === true && releasePath === '/__ben-a03/start-destruction',
        'Run the joint scenario through the isolated Kubernetes browser fixture');
    for (const command of commands) {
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
            await writeWorkspacePdf(account, workspace.entry.origin, source, input, status, check, timeout);
            await readWorkspacePdf(account, workspace.entry.origin, source, status, check, timeout);
        }
        const { path, bytes, sha256 } = source;
        return { path, bytes, sha256 };
    });

    let dshData;
    if (destruction) {
        await step('native DSH stores a session, attachment and settings on the exiting Workspace', async () => {
            dshData = await destruction.createDshData(alice, a.entry.origin);
            return dshData;
        });
        await step('member submits and reads back the destruction request', () =>
            destruction.request(alice.context, a.workspaceId));
    }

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

    const release = await step('trusted runtime and CSI receipt confirms release of the original writer', async () => {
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

    const exit = await step('operator refreshes the same operation and sees Workspace retention', async () => {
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
        for (const value of [operationId, '已确认', '保留中', '组织工单', retained.retainUntil]) {
            await details.getByText(value, { exact: true }).waitFor();
        }
        return { operationId, state: retained.workspaceState, retainUntil: retained.retainUntil };
    });

    await step('original retained volume contains the identical file with a read-only mount', async () => {
        const { workspaceId, instanceId, pvcUid, pvUid } = original;
        const args = dshData ? [dshData.marker, dshData.sessionId, dshData.filename, dshData.sha256] : [];
        const proof = await observe(retainedFileCommand, workspaceId, instanceId, pvcUid, pvUid, source.name, ...args);
        check(proof.workspaceId === workspaceId && proof.instanceId === instanceId && proof.pvcUid === pvcUid &&
            proof.pvUid === pvUid && proof.readOnly === true && proof.bytes === source.bytes &&
            proof.sha256 === source.sha256, 'Retained read-only volume proof differs from the original file or binding');
        if (dshData) check(proof.dsh?.attachment === dshData.sha256 && proof.dsh?.history && proof.dsh?.config,
            'Original volume did not contain all three native DSH artifacts');
        return { workspaceId, pvcUid, pvUid, bytes: proof.bytes, sha256: proof.sha256, readOnly: true, dsh: proof.dsh };
    });

    let retrieved;
    if (retrieval) {
        retrieved = await verifyExitRetrieval({
            page, member: bob.context, portal, original, source, exit, release, actorId: retrieval.actorId,
            audit: workspaceId => observe(retrieval.auditCommand, workspaceId), step, status, check, timeout,
            verifyExpiry: retrieval.verifyExpiry === true,
        });
    }

    if (destruction) {
        const onLocked = joint ? async path => {
            const operator = page.context();
            const locked = await operator.request.get(portal + path);
            status(locked.status(), [200]);
            const result = await locked.json();
            check(path === '/api/v1/operations/' + result.operationId && result.workspaceState === 'destruction_locked' &&
                result.onlineDeletion === 'pending_confirmation',
                'Original Workspace lock was not persisted before the denial checks');
            const denied = await verifyLockedRetrieval({
                operator, portal, workspaceId: a.workspaceId, retrieval: retrieved,
                audit: workspaceId => observe(retrieval.auditCommand, workspaceId), status, check,
            });
            const restored = await operator.request.post(portal + '/api/v1/ops/member-exits/' + operationId + '/restore', {
                headers: { Origin: portal },
                data: { issuer: config.idpOrigin, subject: config.fixtureSubjects.alice, reason: 'BEN-A03 lock check' },
            });
            status(restored.status(), [200]);
            const rejoined = await login('alice', true);
            const reopened = await rejoined.context.request.post(portal + route.open, {
                headers: { Origin: portal, 'Idempotency-Key': randomUUID() }, maxRedirects: 0,
            });
            status(reopened.status(), [409]);
            const released = await operator.request.post(portal + releasePath);
            status(released.status(), [204]);
            return { ...denied, restoration: restored.status(), reopen: reopened.status(), checkedAt: new Date().toISOString() };
        } : undefined;
        const destroyed = await step('operator confirms the original Workspace and observes deletion', () =>
            destruction.destroy(page.context(), a.workspaceId, memberId, onLocked));
        await step('audit joins the original request, operator and exit to the deleted volume', async () => {
            const { workspaceId, instanceId, pvcUid, pvUid } = original;
            const proof = await observe(destructionAuditCommand, workspaceId, instanceId, pvcUid, pvUid,
                release.volumeHandle, operationId, release.closeOperationId, destroyed.requestId, destroyed.confirmationId,
                destroyed.operationId, memberId);
            check(proof.pvcAbsent && proof.pvAbsent && proof.operatorId && proof.csi?.VolumeHandle === release.volumeHandle,
                'Original volume deletion audit did not match the exit binding');
            if (joint) {
                const times = [proof.requestedAt, new Date(effectiveAt).toISOString(), proof.writeReleaseConfirmedAt, retrieved.acceptedAt,
                    retrieved.extractedAt, retrieved.claimAuthorizedAt, retrieved.claimFinishedAt,
                    proof.confirmedAt, proof.lockedAt, destroyed.lockChecks.deniedClaimFinishedAt,
                    proof.onlineDeletedAt].map(Date.parse);
                check(proof.operatorId === retrieval.actorId && times.every((time, i) =>
                    Number.isFinite(time) && (i === 0 || time >= times[i - 1])),
                'Audit does not order the original request, exit, claim, confirmation, lock and deletion');
            }
            return { ...proof, lastObservedAt: await destruction.verifyDisposition(page.context(), proof, retrieved, destroyed.lockChecks) };
        });
        await step('original environment and portal sessions are rejected after destruction', async () => {
            const oldEnvironment = await alice.context.request.get(a.entry.origin + '/', { maxRedirects: 0 });
            const oldSession = await alice.context.request.get(portal + route.summary, { headers: { Cookie: cookie } });
            status(oldEnvironment.status(), [401]);
            status(oldSession.status(), [401]);
            return { oldEnvironment: oldEnvironment.status(), oldSession: oldSession.status() };
        });
    }

    await step('the other member retains access to the same Workspace and file', async () => {
        check(!b.socket.closed, 'Exit closed the other member WebSocket');
        status((await bob.context.request.get(b.entry.origin + '/', { maxRedirects: 0 })).status(), [200]);
        const after = await observeBinding(config.bindingCommand, b.workspaceId, timeout);
        check(Object.keys(other).every(key => other[key] === after[key]), 'Unrelated Workspace binding changed');
        const { bytes, sha256 } = await readWorkspacePdf(bob, b.entry.origin, source, status, check, timeout);
        return { ...after, bytes, sha256, webSocketStatus: b.socket.status };
    });
}
