import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';

export async function verifyExitRetrieval({
    page, member, portal, original, source, exit, release, actorId, audit, step, status, check, timeout,
}) {
    const { workspaceId, instanceId, pvcUid, pvUid } = original;
    const endpoint = portal + '/api/v1/ops/workspaces/' + workspaceId + '/retrievals';
    const volume = pvcUid + '/' + pvUid;
    const authorization = {
        ticketId: 'BEN-09-03-' + randomUUID(),
        claimantVerificationRef: 'isolated-verified-claimant',
        relativePath: source.name,
        reason: 'BEN-09-03 隔离验收',
    };

    await step('active ordinary member cannot authorize retrieval or create a record', async () => {
        const denied = await member.request.post(endpoint, {
            headers: { Origin: portal, 'Sec-Fetch-Site': 'same-origin', 'Idempotency-Key': randomUUID() },
            data: authorization,
        });
        status(denied.status(), [403]);
        const records = await audit(workspaceId);
        check(records.length === 0, 'A retrieval record exists before authorized submission');
        return { workspaceId, status: denied.status(), records: records.length };
    });

    const operation = await step('operator authorizes one file from the original exit and reads the persisted audit', async () => {
        await page.getByLabel('组织工单', { exact: true }).fill(authorization.ticketId);
        await page.getByLabel('已核验领取人引用').fill(authorization.claimantVerificationRef);
        await page.getByLabel('单一相对路径').fill(authorization.relativePath);
        await page.getByLabel('取回原因').fill(authorization.reason);
        const response = page.waitForResponse(reply => reply.url() === endpoint && reply.request().method() === 'POST');
        void response.catch(() => {});
        await page.getByRole('button', { name: '提交取回授权' }).click();
        const accepted = await response;
        status(accepted.status(), [202]);
        const result = await accepted.json();
        const path = accepted.headers().location;
        check(result.operationId && result.kind === 'retrieval' && result.workspaceId === workspaceId &&
            path === '/api/v1/operations/' + result.operationId, 'Retrieval receipt has the wrong identity');
        const read = await page.request.get(portal + path);
        status(read.status(), [200]);
        const current = await read.json();
        check(current.operationId === result.operationId && current.kind === 'retrieval' &&
            current.workspaceId === workspaceId, 'Operation readback has the wrong identity');

        const records = await audit(workspaceId);
        const [row] = records;
        check(records.length === 1 && row.operation_id === result.operationId && row.actor_id === actorId &&
            row.exit_actor_id === actorId && row.exit_operation_id === exit.operationId &&
            row.close_operation_id === release.closeOperationId && row.instance === instanceId &&
            row.volume === volume && row.close_volume === volume && row.ticket_id === authorization.ticketId &&
            row.claimant_verification_ref === authorization.claimantVerificationRef &&
            row.relative_path === source.name && row.reason === authorization.reason &&
            Date.parse(row.accepted_at) >= Date.parse(row.write_release_confirmed_at) &&
            Date.parse(row.accepted_at) < Date.parse(exit.retainUntil),
        'Persisted authorization differs from the original exit, release, binding or submitted ticket');
        return { path, ...row };
    });

    await step('operator claims the exact file extracted by the read-only runner', async () => {
        await page.waitForFunction(async path => {
            const response = await fetch(path);
            if (!response.ok) return false;
            const result = await response.json();
            return result.status === 'extracted' && result.cleanup === 'confirmed' && result.staged === true;
        }, operation.path, { timeout });
        await page.getByRole('button', { name: '更新取回结果' }).click();
        await page.getByText('可领取', { exact: true }).waitFor();
        await page.getByLabel('领取工单').fill(authorization.ticketId);
        await page.getByLabel('领取人核验引用', { exact: true }).fill(authorization.claimantVerificationRef);
        const downloaded = page.waitForEvent('download');
        void downloaded.catch(() => {});
        await page.getByRole('button', { name: '领取文件' }).click();
        const download = await downloaded;
        const bytes = await readFile(await download.path());
        const sha256 = createHash('sha256').update(bytes).digest('hex');
        check(download.suggestedFilename() === source.name && bytes.length === source.bytes &&
            sha256 === source.sha256, 'Downloaded file differs from the original retained file');
        await page.getByText('服务端传输完成', { exact: true }).waitFor();
        await page.locator('#claim-details').getByText('未确认', { exact: true }).waitFor();

        const [row] = await audit(workspaceId);
        const [claim] = row.claims;
        check(row.operation_id === operation.operation_id && row.job_uid &&
            row.staging_sha256 === sha256 && row.staging_size === bytes.length &&
            row.cleanup_status === 'confirmed' && row.claims.length === 1 &&
            claim.actor_id === actorId && claim.outcome === 'server_write_completed' &&
            Date.parse(claim.authorized_at) >= Date.parse(row.accepted_at),
        'Runner or claim audit disagrees with the authorized retrieval');
        return { operationId: row.operation_id, jobUid: row.job_uid, claimId: claim.claim_id,
            cleanup: row.cleanup_status, bytes: bytes.length, sha256, externalHandoff: 'unconfirmed' };
    });
}
