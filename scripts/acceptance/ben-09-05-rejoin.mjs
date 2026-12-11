import { execFile } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';

import { destructionFlow, readWorkspacePdf, writeWorkspacePdf } from './ben-a03-destruction.mjs';

const execute = promisify(execFile);

export async function runRejoin({
    config, portal, route, environment, login, openWorkspace, step, status, check, until, timeout, observeBinding,
}) {
    const { memberId, pdf, fenceCommand, rejoin } = config.operationsExit;
    const { identityFile, observeCommand, authorizeDeleteCommand } = rejoin;
    const { issuer, subject } = JSON.parse(await readFile(identityFile, 'utf8'));
    check(config.isolated === true && new URL(issuer).origin === config.idpOrigin && subject,
        'Configure the isolated Keycloak identity');
    const reason = 'BEN-09-05 synthetic acceptance';
    const input = await readFile(pdf);
    const name = 'bento-a03-' + randomUUID() + '.pdf';
    const source = { name, path: '/workspace/' + name, bytes: input.length,
        sha256: createHash('sha256').update(input).digest('hex') };
    const flow = destructionFlow({ portal, status, check, timeout });
    async function observe([command, ...args], ...parameters) {
        const { stdout } = await execute(command, [...args, ...parameters], { timeout, maxBuffer: 2 ** 20 });
        return JSON.parse(stdout);
    }
    async function post(account, path, expected, data, key) {
        const headers = { Origin: portal };
        if (key) headers['Idempotency-Key'] = key;
        const response = await account.context.request.post(portal + path, { headers, data, maxRedirects: 0 });
        status(response.status(), [expected]);
        return response;
    }
    async function get(account, url, expected = 200) {
        const response = await account.context.request.get(new URL(url, portal).href, { maxRedirects: 0 });
        status(response.status(), Array.isArray(expected) ? expected : [expected]);
        return response;
    }
    async function waitForOperation(account, path) {
        const deadline = Date.now() + timeout;
        do {
            const result = await (await get(account, path)).json();
            if (result.status === 'succeeded') return result;
            check(result.status !== 'failed' && result.status !== 'preparation_failed', 'Operation failed before confirmation');
            await delay(500);
        } while (Date.now() < deadline);
        check(false, 'Operation did not reach confirmed success');
    }
    const binding = workspace => observeBinding(config.bindingCommand, workspace.workspaceId, timeout);
    let original, other, alice, bob, operator, a, b, oldTicket, rejoinTicket, ticketTime, dshData;
    await step('seed independent Workspaces through Keycloak, HTTPS and native DSH', async () => {
        alice = await login('alice', true);
        a = await openWorkspace(alice);
        bob = await login('bob', true);
        b = await openWorkspace(bob);
        operator = await login('operator', true);
        [original, other] = await Promise.all([binding(a), binding(b)]);
        check(['workspaceId', 'instanceId', 'pvcUid', 'pvUid'].every(key => original[key] !== other[key]),
            'The synthetic target shares a binding with the control');
        for (const [account, workspace] of [[alice, a], [bob, b]]) {
            await writeWorkspacePdf(account, workspace.entry.origin, source, input, status, check, timeout);
            await readWorkspacePdf(account, workspace.entry.origin, source, status, check, timeout);
        }
        if (authorizeDeleteCommand) {
            dshData = await flow.createDshData(alice, a.entry.origin);
            await flow.request(alice.context, original.workspaceId);
            await observe(observeCommand, 'old-files', original.workspaceId, original.instanceId, source.name,
                dshData.marker, dshData.sessionId, dshData.filename, dshData.sha256);
        }
        const ticket = await post(alice, route.access(a.workspaceId), 200);
        oldTicket = environment((await ticket.json()).entryUrl);
        const second = await post(alice, route.access(a.workspaceId), 200);
        rejoinTicket = environment((await second.json()).entryUrl);
        check(second.status() === 200 && rejoinTicket.origin === oldTicket.origin &&
            oldTicket.searchParams.has('ticket') && rejoinTicket.searchParams.has('ticket') &&
            oldTicket.href !== rejoinTicket.href, 'Expected two independent original gateway tickets');
        ticketTime = Date.now();
        return { original, other, source, dshData };
    });

    const exitPath = '/api/v1/ops/members/' + encodeURIComponent(memberId) + '/exit';
    const exitKey = randomUUID();
    let exit, exitLocation;
    const replay = async () => {
        const response = await post(operator, exitPath, 202, { reason }, exitKey);
        const result = await response.json();
        const location = response.headers().location;
        check(location === '/api/v1/operations/' + result.operationId && result.memberId === memberId,
            'Invalid exit receipt');
        if (exit) check(result.operationId === exit.operationId && location === exitLocation,
            'The original exit request produced another operation');
        return { result, location };
    };
    await step('replay a committed exit whose receipt the browser did not receive', async () => {
        const url = portal + exitPath;
        let dropped;
        await operator.page.route(url, async request => {
            const response = await request.fetch();
            if (response.status() === 202) {
                const { operationId } = await response.json();
                dropped = { operationId, location: response.headers().location };
            }
            await response.dispose();
            await request.abort();
        }, { times: 1 });
        const delivered = await operator.page.evaluate(async ({ path, reason, exitKey }) => {
            try {
                await fetch(path, { method: 'POST', headers: {
                    'Content-Type': 'application/json', 'Idempotency-Key': exitKey,
                }, body: JSON.stringify({ reason }) });
                return true;
            } catch {
                return false;
            }
        }, { path: exitPath, reason, exitKey });
        check(dropped?.operationId && !delivered, 'The lost-receipt simulation did not commit and drop the response');
        ({ result: exit, location: exitLocation } = await replay());
        check(dropped.operationId === exit.operationId && dropped.location === exitLocation,
            'Replay did not locate the operation in the dropped receipt');
        const originalRead = await (await get(operator, exitLocation)).json();
        check(originalRead.operationId === exit.operationId && originalRead.memberId === memberId,
            'Operation readback disagrees with replay');
        const [oldSession, ticket] = await Promise.all([
            get(alice, route.summary, 401), get(alice, oldTicket.href, [401, 404]),
        ]);
        check(Date.now() - ticketTime < 45_000, 'The revoked ticket could have expired before verification');
        await until(() => a.socket.closed, 30_000, 'Old DSH WebSocket stayed open');
        return { operationId: exit.operationId, oldSession: oldSession.status(), oldTicket: ticket.status(),
            oldSocketClosed: a.socket.closed };
    });

    const restore = async () => {
        const response = await post(operator, '/api/v1/ops/member-exits/' + exit.operationId + '/restore',
            200, { issuer, subject, reason });
        const result = await response.json();
        check(result.memberId === memberId && result.memberState === 'active', 'Restored a different identity');
        return result.memberId;
    };
    await step('confirm release of the original writer and retained binding', async () => {
        const receipt = await observe(fenceCommand, exit.operationId, original.workspaceId, original.instanceId,
            original.pvcUid, original.pvUid);
        check(receipt.runtimeStopped && receipt.storageFenced && receipt.pvcUid === original.pvcUid &&
            receipt.pvUid === original.pvUid, 'Original writer release did not match the original volume');
        const retained = await waitForOperation(operator, exitLocation);
        check(retained.status === 'succeeded' && retained.workspaceState === 'retained' && retained.writeReleased &&
            Date.parse(retained.retainUntil) > Date.now(), 'Original volume is outside retention');
        return { receipt, retainUntil: retained.retainUntil };
    });

    if (!authorizeDeleteCommand) {
        await step('restore the same identity and reopen the original volume exactly once', async () => {
            await restore();
            const restored = await login('alice', true);
            await replay();
            await get(restored, route.summary);
            await get(alice, route.summary, 401);
            const deniedTicket = await get(restored, rejoinTicket.href, [401, 404]);
            check(Date.now() - ticketTime < 240_000, 'The second original ticket could have expired before verification');
            const openKey = randomUUID();
            const first = await post(restored, route.open, 202, undefined, openKey);
            const retry = await post(restored, route.open, 202, undefined, openKey);
            check(first.headers().location === retry.headers().location, 'Open replay produced a second operation');
            await waitForOperation(restored, first.headers().location);
            await restored.page.reload();
            const reopened = await openWorkspace(restored);
            const current = await binding(reopened);
            check(['workspaceId', 'pvcUid', 'pvUid'].every(key => current[key] === original[key]) &&
                current.instanceId !== original.instanceId, 'Rejoin did not replace the writer on the original volume');
            await replay();
            await get(restored, route.summary);
            const gatewayUnavailable = Symbol('gateway unavailable');
            let file, retriedAfter502 = false;
            try {
                file = await readWorkspacePdf(restored, reopened.entry.origin, source, (actual, expected) => {
                    if (actual === 502) throw gatewayUnavailable;
                    status(actual, expected);
                }, check, timeout);
            } catch (error) {
                if (error !== gatewayUnavailable) throw error;
                retriedAfter502 = true;
                await delay(1000);
                file = await readWorkspacePdf(restored, reopened.entry.origin, source, status, check, timeout);
            }
            const audit = await observe(observeCommand, 'reopen', original.workspaceId, exit.operationId, openKey);
            check(audit.exits === 1 && audit.reopens === 1 && audit.matched === true,
                'PostgreSQL did not retain exactly the original exit and a single matching reopen');
            return { current, file, audit, retriedAfter502, oldTicketAfterRestore: deniedTicket.status(), reopenPath: first.headers().location };
        });
    } else {
        let destruction;
        await step('rejoin during pending deletion leaves the original Workspace locked', async () => {
            destruction = await flow.destroy(operator.context, original.workspaceId, memberId, async operationPath => {
                await restore();
                const lockedMember = await login('alice', true);
                const before = await (await get(lockedMember, route.summary)).json();
                check(before.workspaceId === original.workspaceId && before.workspaceState === 'destruction_locked',
                    'Default Workspace summary lost the pending destruction lock');
                const blocked = await post(lockedMember, route.open, 409, undefined, randomUUID());
                await post(lockedMember, route.access(original.workspaceId), 404);
                const locked = await (await get(operator, operationPath)).json();
                const disposition = await (await get(operator,
                    '/api/v1/ops/workspaces/' + original.workspaceId + '/disposition')).json();
                check(locked.workspaceState === 'destruction_locked' && locked.onlineDeletion === 'pending_confirmation' &&
                    disposition.destruction?.operationId === locked.operationId && disposition.exit?.operationId === exit.operationId &&
                    disposition.binding.volume === original.pvcUid + '/' + original.pvUid,
                'Rejoining changed the pinned deletion lock or binding');
                await lockedMember.context.close();
                await observe(authorizeDeleteCommand, original.workspaceId, original.pvcUid, original.pvUid, locked.operationId);
                return { blocked: blocked.status(), operationId: locked.operationId, state: locked.workspaceState };
            });
            return destruction;
        });
        await step('fresh Keycloak login after online deletion provisions an empty Workspace', async () => {
            await restore();
            const fresh = await login('alice', true);
            const before = await (await get(fresh, route.summary)).json();
            check(before.workspaceState === 'uninitialized' && before.environmentState === 'absent' && !before.workspaceId,
                'Confirmed deletion did not expose the first-open action');
            await post(fresh, route.access(original.workspaceId), 404);
            const allocated = await openWorkspace(fresh, true);
            const current = await binding(allocated);
            check(['workspaceId', 'instanceId', 'pvcUid', 'pvUid'].every(key => current[key] !== original[key]),
                'First open after destruction reused an original binding');
            const audit = await observe(observeCommand, 'replacement', original.workspaceId, current.workspaceId,
                exit.operationId, destruction.operationId);
            check(audit.originalKey && audit.currentKey && audit.originalKey !== audit.currentKey &&
                audit.exits === 1 && audit.destructions === 1, 'The allocation key or original operation history is wrong');
            const empty = await observe(observeCommand, 'new-files', current.workspaceId, current.instanceId, source.name,
                dshData.marker, dshData.sessionId, dshData.filename, dshData.sha256);
            check(empty.absent === true, 'Original artifacts are present on the replacement volume');
            const [originalExit, originalDestroy] = await Promise.all([
                (await get(operator, exitLocation)).json(),
                (await get(operator, '/api/v1/operations/' + destruction.operationId)).json(),
            ]);
            check(originalExit.operationId === exit.operationId && originalExit.workspaceState === 'destroyed' &&
                originalDestroy.operationId === destruction.operationId && originalDestroy.onlineDeletion === 'confirmed',
                'Original exit and destruction no longer agree with the terminal state');
            return { current, audit, empty, oldExit: originalExit.operationId, oldDestroy: originalDestroy.operationId };
        });
    }

    await step('control member retains original connection, claim and file', async () => {
        const current = await binding(b);
        check(['workspaceId', 'instanceId', 'pvcUid', 'pvUid'].every(key => current[key] === other[key]) &&
            !b.socket.closed && b.socket.status === 101, 'Control Workspace changed during rejoin');
        const file = await readWorkspacePdf(bob, b.entry.origin, source, status, check, timeout);
        return { current, file, webSocket: b.socket.status };
    });
}
