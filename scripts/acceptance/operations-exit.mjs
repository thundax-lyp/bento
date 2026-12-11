import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createServer } from "node:http";
import { connect } from "node:net";
import { once } from "node:events";
import { pathToFileURL } from "node:url";

const [module, portal, issuer, upstream] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
// Tunnel only test Workspace HTTPS hosts to the local Bento listener.
const proxy = createServer();
proxy.on("connect", (request, client, head) => {
    if (!/^[a-z0-9-]+\.env\.test:443$/.test(request.url)) {
        client.destroy();
        return;
    }
    const target = connect(Number(new URL(portal).port), "127.0.0.1", () => {
        client.write("HTTP/1.1 200 Connection Established\r\n\r\n");
        if (head.length) target.write(head);
        client.pipe(target).pipe(client);
    });
    target.on("error", () => client.destroy());
    client.on("error", () => target.destroy());
    client.on("close", () => target.destroy());
});
proxy.listen(0, "127.0.0.1");
await once(proxy, "listening");
let browser;
try {
    browser = await chromium.launch({
        executablePath: process.env.BENTO_TEST_CHROMIUM,
        proxy: {
            server: `http://127.0.0.1:${proxy.address().port}`,
            bypass: "127.0.0.1",
        },
    });

    async function signIn(subject) {
        const context = await browser.newContext({ ignoreHTTPSErrors: true });
        await context.addCookies([
            { name: "test_subject", value: subject, url: issuer },
        ]);
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        const response = await page.goto(portal + "/login");
        assert.equal(response.status(), 200, await response.text());
        await page.getByRole("heading", { name: "默认 Workspace" }).waitFor();
        return page;
    }

    const member = await signIn("member");
    assert.equal(
        await member.getByRole("link", { name: "Workspace 处置查询" }).count(),
        0,
    );
    const denied = await member.context().newPage();
    assert.equal(
        (await denied.goto(portal + "/ops/disposition")).status(),
        403,
    );
    await denied.close();
    const exitPath = "/api/v1/ops/members/exit-browser-member/exit";
    assert.equal(
        await member.evaluate(async (path) => {
            const result = await fetch(path, { method: "POST" });
            return result.status;
        }, exitPath),
        403,
    );

    await member.getByRole("button", { name: "打开 Workspace" }).click();
    await member.getByRole("heading", { name: "Test Workspace" }).waitFor();
    const workspace = new URL(member.url()).hostname.split(".")[0];
    const retrievalPath = `/api/v1/ops/workspaces/${workspace}/retrievals`;
    const post = (page, path, data, key) => page.request.post(portal + path, {
        headers: { Origin: portal, "Sec-Fetch-Site": "same-origin",
            ...(key && { "Idempotency-Key": key }) },
        data,
    });
    assert.equal((await post(member, retrievalPath, {}, "member-denied")).status(), 403);
    assert.equal((await post(member, "/api/v1/ops/retrievals/unknown/claims", {},
        "member-denied")).status(), 403);
    assert.equal((await member.request.get(portal + "/api/v1/ops/retrievals/unknown/claims/unknown")).status(), 403);
    const destructionRequest = await post(member,
        `/api/v1/workspaces/${workspace}/destruction-requests`,
        { reason: "lock verification fixture" }, "browser-destruction");
    assert.equal(destructionRequest.status(), 201);
    const { requestId } = await destructionRequest.json();
    await member.evaluate(async () => {
        const response = await fetch("/stream");
        const reader = response.body.getReader();
        const first = await reader.read();
        if (new TextDecoder().decode(first.value) !== "connected\n")
            throw Error("stream did not connect");
        window.streamClosed = reader.read().then(
            ({ done }) => done,
            () => true,
        );
    });

    const operator = await signIn("operator");
    const crossSite = await operator.request.post(portal + exitPath, {
        headers: {
            Origin: "https://other.test",
            "Sec-Fetch-Site": "cross-site",
            "Idempotency-Key": "cross-site",
        },
        data: { reason: "cross-site" },
    });
    assert.equal(crossSite.status(), 403);
    await operator.getByRole("link", { name: "Workspace 处置查询" }).click();
    await operator.getByLabel("Workspace ID").fill(workspace);
    const query = operator.getByRole("button", { name: "查询", exact: true });
    const dispositionPath = `/api/v1/ops/workspaces/${workspace}/disposition`;
    await operator.route(portal + dispositionPath, (route) => route.abort(), {
        times: 1,
    });
    await query.click();
    await operator.getByText("查询失败，请重试", { exact: true }).waitFor();
    await query.click();
    await operator.getByText("exit-browser-member", { exact: true }).waitFor();

    const attempts = [];
    operator.on("request", (request) => {
        if (request.url() === portal + exitPath && request.method() === "POST")
            attempts.push(request);
    });

    const reason = operator.getByLabel("退出原因", { exact: true });
    const propose = operator.getByRole("button", { name: "核对并退出" });
    const dialog = operator.getByRole("dialog", { name: "确认成员退出" });
    await reason.fill("浏览器验收");
    await propose.click();
    await dialog
        .getByText(`Workspace ${workspace} · 成员 exit-browser-member`, {
            exact: true,
        })
        .waitFor();
    await dialog.getByRole("button", { name: "取消" }).click();
    assert.equal(attempts.length, 0);
    await propose.click();
    const unavailable = operator.waitForResponse(
        (response) => response.url() === portal + exitPath,
    );
    await dialog.getByRole("button", { name: "确认退出", exact: true }).click();
    assert.equal((await unavailable).status(), 503);
    await operator
        .getByText("退出提交结果待确认，可重试原请求", { exact: true })
        .waitFor();

    assert.equal(await member.evaluate(() => window.streamClosed), true);
    assert.equal(
        await member.evaluate(async () => (await fetch("/")).status),
        401,
    );
    const oldSession = await member.context().newPage();
    assert.equal(
        (await oldSession.goto(portal + "/api/v1/workspaces/default")).status(),
        401,
    );
    assert.equal((await oldSession.goto(portal + "/login")).status(), 403);

    await operator.route(
        portal + "/api/v1/operations/*",
        (route) => route.abort(),
        { times: 1 },
    );
    const retried = operator.waitForResponse(
        (response) => response.url() === portal + exitPath,
    );
    await operator.getByRole("button", { name: "重试退出提交" }).click();
    const accepted = await retried;
    assert.equal(accepted.status(), 202);
    const receipt = await accepted.json();
    const operationPath = portal + "/api/v1/operations/" + receipt.operationId;
    assert.equal(accepted.headers().location, new URL(operationPath).pathname);
    await operator
        .getByText("退出已受理，原操作回读失败，请更新退出结果", {
            exact: true,
        })
        .waitFor();
    assert.equal(attempts.length, 2);
    for (const request of attempts) {
        const headers = await request.allHeaders();
        assert.equal(headers.origin, portal);
        assert.ok(headers["idempotency-key"]);
        assert.equal(
            headers["idempotency-key"],
            attempts[0].headers()["idempotency-key"],
        );
        assert.deepEqual(request.postDataJSON(), { reason: "浏览器验收" });
    }

    const refresh = operator.getByRole("button", { name: "更新退出结果" });
    const originalRead = operator.waitForResponse(operationPath);
    await refresh.click();
    assert.equal((await originalRead).status(), 200);
    const summary = operator.locator("#exit-details");
    await operator.getByText("退出清理待确认", { exact: true }).waitFor();
    await summary.getByText("已撤权", { exact: true }).waitFor();
    await summary.getByText(/^已请求 · /).waitFor();
    await summary.getByText("关闭中", { exact: true }).waitFor();

    const retrievalInput = {
        ticketId: "ORG-123",
        claimantVerificationRef: "verified-456",
        relativePath: " reports/test.txt",
        reason: "取回验收",
    };
    const confirmation = await post(operator, `/api/v1/ops/workspaces/${workspace}/destruction-confirmations`, {
        requestId, memberId: "exit-browser-member", scope: "workspace_and_dsh",
        backupPolicy: "retain_separately",
    });
    assert.equal(confirmation.status(), 201, await confirmation.text());
    const { confirmationId } = await confirmation.json();
    assert.equal(await (await fetch(upstream + "/stop-unknown", {
        signal: AbortSignal.timeout(10000),
    })).text(), "exit-browser-member");
    assert.equal(await member.evaluate(async () => (await fetch("/stream")).status), 401);
    assert.equal((await post(operator, retrievalPath, retrievalInput, "pending")).status(), 409);
    // Keep the retrieval member independent of the irreversible destruction lock.
    const writer = await signIn("destruction");
    await writer.getByRole("button", { name: "打开 Workspace" }).click();
    await writer.getByRole("heading", { name: "Test Workspace" }).waitFor();
    const writerWorkspace = new URL(writer.url()).hostname.split(".")[0];
    const writerPath = `/api/v1/ops/workspaces/${writerWorkspace}`;
    const writerRequest = await post(writer,
        `/api/v1/workspaces/${writerWorkspace}/destruction-requests`,
        { reason: "验证等待写入权回收" }, "writer-request");
    assert.equal(writerRequest.status(), 201);
    const writerConfirmation = await post(operator, writerPath + "/destruction-confirmations", {
        requestId: (await writerRequest.json()).requestId,
        memberId: "exit-browser-destruction",
        scope: "workspace_and_dsh",
        backupPolicy: "retain_separately",
    });
    assert.equal(writerConfirmation.status(), 201, await writerConfirmation.text());
    const writerInput = {
        confirmationId: (await writerConfirmation.json()).confirmationId,
        reason: "验证写入权未知时的销毁锁",
    };
    const readJSON = async (path) => {
        const response = await operator.request.get(portal + path);
        assert.equal(response.status(), 200, await response.text());
        return response.json();
    };
    const destroyPath = writerPath + "/destroy";
    assert.equal((await post(writer, destroyPath, writerInput, "member-denied")).status(), 403);
    assert.equal((await readJSON(writerPath + "/disposition")).destruction, undefined);

    const writerExit = await post(operator, "/api/v1/ops/members/exit-browser-destruction/exit",
        { reason: "验证销毁保护" }, "writer-exit");
    assert.equal(writerExit.status(), 202);
    const writerExitID = (await writerExit.json()).operationId;
    const setBindingMismatch = async (mismatch) => {
        const result = await fetch(upstream + `/destruction-binding?mismatch=${mismatch}`,
            { method: "POST", signal: AbortSignal.timeout(10000) });
        assert.equal(result.status, 204);
    };
    await setBindingMismatch(true);
    assert.equal((await post(operator, destroyPath, writerInput, "wrong-binding")).status(), 409);
    assert.equal((await readJSON(writerPath + "/disposition")).destruction, undefined);
    await setBindingMismatch(false);

    const assertWaitingForRelease = (result, operationId) => {
        assert.equal(result.operationId, operationId);
        assert.equal(result.workspaceState, "destruction_locked");
        assert.equal(result.onlineDeletion, "pending_confirmation");
        assert.deepEqual(result.pendingChecks, ["write_release"]);
    };
    const destruction = await post(operator, destroyPath, writerInput, "writer-destroy");
    assert.equal(destruction.status(), 202, await destruction.text());
    const destructionReceipt = await destruction.json();
    const destructionID = destructionReceipt.operationId;
    const destructionLocation = `/api/v1/operations/${destructionID}`;
    assert.ok(destructionID);
    assert.equal(destruction.headers().location, destructionLocation);
    assertWaitingForRelease(destructionReceipt, destructionID);
    const replay = await post(operator, destroyPath, writerInput, "writer-destroy");
    assert.equal(replay.status(), 202, await replay.text());
    assert.equal(replay.headers().location, destructionLocation);
    assertWaitingForRelease(await replay.json(), destructionID);
    assertWaitingForRelease(await readJSON(destructionLocation), destructionID);
    assertWaitingForRelease((await readJSON(writerPath + "/disposition")).destruction, destructionID);
    const waitingExit = await readJSON(`/api/v1/operations/${writerExitID}`);
    assert.equal(waitingExit.status, "pending_confirmation");
    assert.equal(waitingExit.writeReleased, false);
    assert.equal((await post(operator, writerPath + "/retrievals", retrievalInput, "locked")).status(), 409);

    for (let i = 0; ; i++) {
        const attempt = await fetch(upstream + "/destruction-attempt", {
            signal: AbortSignal.timeout(10000),
        });
        if (attempt.status === 204) break;
        assert.equal(attempt.status, 202, await attempt.text());
        assert.ok(i < 20, "destruction worker did not retry");
        await new Promise((resolve) => setTimeout(resolve, 500));
    }
    assert.equal((await post(operator, `/api/v1/ops/member-exits/${writerExitID}/restore`, {
        issuer, subject: "destruction", reason: "验证销毁锁仍阻止重开",
    })).status(), 200);
    const restoredWriter = await signIn("destruction");
    assert.equal((await post(restoredWriter, "/api/v1/workspaces/default/open",
        undefined, "locked-reopen")).status(), 409);
    assertWaitingForRelease(await readJSON(destructionLocation), destructionID);
    console.log("destruction " + destructionID);

    assert.equal(
        (await fetch(upstream + "/release", { method: "POST" })).status,
        204,
    );
    for (
        let i = 0;
        i < 15 &&
        !(await operator.getByText("退出已完成", { exact: true }).isVisible());
        i++
    ) {
        await refresh.click();
        await new Promise((resolve) => setTimeout(resolve, 500));
    }
    await operator.getByText("退出已完成", { exact: true }).waitFor();
    await summary.getByText(receipt.operationId, { exact: true }).waitFor();
    await summary.getByText("已确认", { exact: true }).waitFor();
    await summary.getByText("保留中", { exact: true }).waitFor();
    await summary.getByText("组织工单", { exact: true }).waitFor();
    assert.ok(
        Date.parse(
            await summary
                .locator("dt", { hasText: "保留截止" })
                .locator("+ dd")
                .textContent(),
        ) > Date.now(),
    );

    const original = operator.getByRole("link", {
        name: "成员退出 · " + receipt.operationId,
    });
    await original.waitFor();
    assert.equal(
        await original.getAttribute("href"),
        new URL(operationPath).pathname,
    );
    assert.equal(await propose.isVisible(), false);
    const retrievalPosts = [];
    operator.on("request", (request) => {
        if (request.url() === portal + retrievalPath && request.method() === "POST")
            retrievalPosts.push(request);
    });
    const submitRetrieval = operator.getByRole("button", { name: "提交取回授权" });
    await operator.getByLabel("组织工单", { exact: true }).fill(retrievalInput.ticketId);
    await operator.getByLabel("已核验领取人引用").fill(retrievalInput.claimantVerificationRef);
    await operator.getByLabel("单一相对路径").fill(retrievalInput.relativePath);
    await operator.getByLabel("取回原因").fill(retrievalInput.reason);
    await submitRetrieval.click();
    await operator.getByText("取回提交结果待确认，可重试原请求").waitFor();
    await operator.reload();
    await operator.getByLabel("Workspace ID").fill(workspace);
    await query.click();
    const retrievalResponse = operator.waitForResponse(portal + retrievalPath);
    await operator.getByRole("button", { name: "重试取回提交" }).click();
    const retrievalReceipt = await retrievalResponse;
    assert.equal(retrievalReceipt.status(), 202);
    const { operationId: retrievalID } = await retrievalReceipt.json();
    await operator.getByText("已受理，等待提取", { exact: true }).waitFor();
    const claimButton = operator.getByRole("button", { name: "领取文件" });
    assert.equal(await claimButton.isVisible(), false);
    assert.equal(retrievalPosts.length, 2);
    for (const request of retrievalPosts) {
        const headers = await request.allHeaders();
        assert.equal(headers.origin, portal);
        assert.ok(headers["idempotency-key"]);
        assert.equal(headers["idempotency-key"], retrievalPosts[0].headers()["idempotency-key"]);
        assert.deepEqual(request.postDataJSON(), retrievalInput);
    }

    assert.equal((await fetch(upstream + "/extract", { method: "POST" })).status, 204);
    await operator.waitForFunction(async (path) => {
        const response = await fetch(path);
        return response.ok && (await response.json()).cleanup === "confirmed";
    }, "/api/v1/operations/" + retrievalID);
    await operator.getByRole("button", { name: "更新取回结果" }).click();
    await operator.getByText("可领取", { exact: true }).waitFor();
    const claimPath = portal + "/api/v1/ops/retrievals/" + retrievalID + "/claims";
    const claimKeys = [];
    operator.on("request", (request) => {
        if (request.url() === claimPath && request.method() === "POST")
            claimKeys.push(request.headers()["idempotency-key"]);
    });
    await operator.route(claimPath, (route) => route.abort(), { times: 1 });
    await claimButton.click();
    await operator.getByText("领取结果待确认，可核对原领取请求").waitFor();
    const downloaded = operator.waitForEvent("download");
    const successfulClaim = operator.waitForResponse(claimPath);
    await operator.getByRole("button", { name: "核对原领取请求" }).click();
    const download = await downloaded;
    const downloadedAudit = (await successfulClaim).headers().location;
    assert.ok(downloadedAudit);
    assert.equal(claimKeys.length, 2);
    assert.ok(claimKeys[0]);
    assert.equal(claimKeys[0], claimKeys[1]);
    assert.equal(download.suggestedFilename(), "test.txt");
    assert.equal(await readFile(await download.path(), "utf8"), "isolated browser retrieval\n");
    await operator.getByText("服务端传输完成", { exact: true }).waitFor();
    await operator.locator("#claim-details").getByText("未确认", { exact: true }).waitFor();

    // Drop a completed server response before releasing it to the browser.
    let droppedAudit;
    await operator.route(claimPath, async (route) => {
        const response = await route.fetch();
        assert.equal(response.status(), 200);
        droppedAudit = response.headers().location;
        await route.abort();
    }, { times: 1 });
    await operator.getByLabel("领取工单").fill(retrievalInput.ticketId);
    await operator.getByLabel("领取人核验引用", { exact: true }).fill(retrievalInput.claimantVerificationRef);
    await claimButton.click();
    await operator.getByText("领取结果待确认，可核对原领取请求").waitFor();

    await operator.reload();
    await operator.getByLabel("Workspace ID").fill(workspace);
    await query.click();
    const replayedClaim = operator.waitForResponse(claimPath);
    await operator.getByRole("button", { name: "核对原领取请求" }).click();
    const claimReplay = await replayedClaim;
    assert.equal(claimReplay.status(), 409);
    assert.equal(claimReplay.headers().location, droppedAudit);
    assert.equal(claimKeys.length, 4);
    assert.notEqual(claimKeys[0], claimKeys[2]);
    assert.equal(claimKeys[2], claimKeys[3]);
    await operator.getByText("服务端传输完成", { exact: true }).waitFor();
    await operator.locator("#claim-details").getByText("未确认", { exact: true }).waitFor();

    await operator.locator(`#operations a[href="${downloadedAudit}"]`).click();
    const handoff = operator.locator("#handoff");
    await handoff.getByLabel("原组织工单").fill(retrievalInput.ticketId);
    await handoff.getByLabel("交接证据引用").fill("synthetic-browser-receipt");
    await handoff.getByLabel("交接结果").selectOption("delivered");
    await handoff.getByRole("button", { name: "记录外部交接结果" }).click();
    await operator.locator("#claim-details").getByText("已交付", { exact: true }).waitFor();
    await operator.reload();
    await operator.getByLabel("Workspace ID").fill(workspace);
    await query.click();
    await operator.locator("#claim-details").getByText("已交付", { exact: true }).waitFor();
    assert.equal(await handoff.isVisible(), false);

    const refreshRetrieval = operator.getByRole("button", { name: "更新取回结果" });
    assert.equal((await fetch(upstream + "/expire", { method: "POST" })).status, 204);
    await refreshRetrieval.click();
    await operator.locator("#retrieval-eligibility").getByText("保留期已结束", { exact: true }).waitFor();
    assert.equal(await submitRetrieval.isVisible(), false);
    assert.equal(await claimButton.isVisible(), false);
    assert.equal((await post(operator, retrievalPath, retrievalInput, "expired")).status(), 409);
    await operator.locator(`#operations a[href="${droppedAudit}"]`).click();
    await handoff.getByLabel("原组织工单").fill(retrievalInput.ticketId);
    await handoff.getByLabel("交接证据引用").fill("synthetic-browser-expiry");
    await handoff.getByLabel("交接结果").selectOption("rejected");
    await handoff.getByLabel("拒绝原因").selectOption("retention_expired");
    await handoff.getByRole("button", { name: "记录外部交接结果" }).click();
    await operator.locator("#claim-details").getByText("已拒绝", { exact: true }).waitFor();

    const locked = await post(operator, `/api/v1/ops/workspaces/${workspace}/destroy`, {
        confirmationId, reason: "lock verification fixture",
    }, "browser-lock");
    assert.equal(locked.status(), 202, await locked.text());
    await refreshRetrieval.click();
    await operator.locator("#retrieval-eligibility").getByText("已锁定销毁", { exact: true }).waitFor();
    assert.equal(await submitRetrieval.isVisible(), false);
    assert.equal(await claimButton.isVisible(), false);
    const late = await signIn("late");
    const openPath = "/api/v1/workspaces/default/open";
    const lateOpen = post(late, openPath, undefined, "late-first-open");
    const fixture = async (path, method = "POST") => {
        const response = await fetch(upstream + path, {
            method, signal: AbortSignal.timeout(15000),
        });
        assert.ok(response.ok, path);
        return response;
    };
    await fixture("/late-open-accepted", "GET");
    const lateSummary = await late.request.get(portal + "/api/v1/workspaces/default");
    assert.equal(lateSummary.status(), 200);
    const { workspaceId: lateWorkspace, environmentState } = await lateSummary.json();
    assert.equal(environmentState, "provisioning");
    await operator.getByLabel("Workspace ID").fill(lateWorkspace);
    await query.click();
    await operator.getByText("exit-browser-late", { exact: true }).waitFor();
    await reason.fill("首次分配在途");
    await propose.click();
    const lateExitPath = portal + "/api/v1/ops/members/exit-browser-late/exit";
    const lateExit = operator.waitForResponse(lateExitPath);
    await dialog.getByRole("button", { name: "确认退出", exact: true }).click();
    const lateReceipt = await lateExit;
    assert.equal(lateReceipt.status(), 202);
    const { operationId: lateID } = await lateReceipt.json();
    await operator.getByText("退出清理待确认", { exact: true }).waitFor();
    assert.equal((await late.request.get(portal + "/api/v1/workspaces/default")).status(), 401);
    assert.equal((await post(late, openPath, undefined, "late-reopen")).status(), 401);

    await fixture("/late-backend-unavailable", "GET");
    await fixture("/late-reveal");
    const opened = await lateOpen;
    assert.equal(opened.status(), 202);
    assert.equal((await late.request.get(portal + opened.headers().location)).status(), 401);
    assert.equal(await (await fixture("/late-stop-unknown", "GET")).text(), "exit-browser-late");
    await refresh.click();
    await operator.getByText("退出清理待确认", { exact: true }).waitFor();
    const lateRead = async () => {
        const result = await operator.request.get(portal + "/api/v1/operations/" + lateID);
        assert.equal(result.status(), 200);
        return result.json();
    };
    assert.equal((await lateRead()).writeReleased, false);
    assert.equal((await post(operator, `/api/v1/ops/workspaces/${lateWorkspace}/retrievals`,
        retrievalInput, "late-pending")).status(), 409);
    await fixture("/late-release");
    for (let i = 0; i < 20 && !(await lateRead()).writeReleased; i++)
        await new Promise((resolve) => setTimeout(resolve, 500));
    const lateRetained = await lateRead();
    assert.equal(lateRetained.operationId, lateID);
    assert.equal(lateRetained.workspaceState, "retained");
    assert.equal(lateRetained.writeReleased, true);
    await refresh.click();
    await operator.getByText("退出已完成", { exact: true }).waitFor();
    await summary.getByText("保留中", { exact: true }).waitFor();
    console.log("late operation " + lateID);
    console.log("retrieval " + retrievalID);
    console.log("operation " + receipt.operationId);
    console.log(
        "Validated browser authorization, cancellation, same-key replay, same-operation read retry, and retained state.",
    );
} finally {
    await browser?.close();
    proxy.close();
}
