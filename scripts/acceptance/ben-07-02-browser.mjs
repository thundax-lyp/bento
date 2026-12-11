import assert from "node:assert/strict";
import { setTimeout as delay } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const [module, portal, issuer, fixture, fault] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
});
try {
    const signIn = async (subject) => {
        const context = await browser.newContext({ ignoreHTTPSErrors: true });
        await context.addCookies([{ name: "test_subject", value: subject, url: issuer }]);
        const page = await context.newPage();
        page.setDefaultTimeout(10_000);
        assert.equal((await page.goto(portal + "/login")).status(), 200);
        await page.getByRole("heading", { name: "默认 Workspace" }).waitFor();
        return page;
    };
    const control = async (path, method = "POST") => {
        const response = await fetch(fixture + path, { method });
        assert.ok(response.ok, await response.clone().text());
        return response;
    };
    const snapshot = async () => (await control("/snapshot", "GET")).json();
    const waitFor = async (predicate) => {
        let state;
        for (let attempt = 0; attempt < 150; attempt++) {
            state = await snapshot();
            if (predicate(state)) return state;
            await delay(100);
        }
        assert.fail(JSON.stringify(state));
    };
    const post = (page, path, data, key) => page.request.post(portal + path, {
        headers: { Origin: portal, "Sec-Fetch-Site": "same-origin", "Idempotency-Key": key },
        data,
    });
    const owner = await signIn("owner");
    const member = await signIn("member");
    const operator = await signIn("operator");

    const base = "/api/v1/workspaces/default";
    assert.equal((await post(owner, base + "/open", undefined, "initial")).status(), 202);
    const summary = async () => {
        const response = await owner.request.get(portal + base);
        assert.equal(response.status(), 200);
        return response.json();
    };
    const initial = await summary();
    const workspace = initial.workspaceId;
    assert.ok(workspace);
    if (fault === "mismatch") {
        assert.equal(initial.environmentState, "ready");
        await control("/fault");
        assert.equal((await summary()).environmentState, "binding_pending_confirmation");
    }
    const dispositionPath = `/api/v1/ops/workspaces/${workspace}/disposition`;
    const retrievalPath = `/api/v1/ops/workspaces/${workspace}/retrievals`;
    const exitPath = "/api/v1/ops/members/disposition-owner/exit";
    const initialState = await snapshot();
    const assertDenied = async (response, code) => {
        assert.equal(response.status(), code);
        assert.equal(response.headers()["cache-control"], "no-store");
        const body = await response.text();
        for (const forbidden of [workspace, "disposition-owner", "replacement-instance", "volume-", "operationId"]) {
            assert.ok(!body.includes(forbidden), body);
        }
    };
    await assertDenied(await member.request.get(portal + "/ops/disposition"), 403);
    await assertDenied(await member.request.get(portal + dispositionPath), 403);
    await assertDenied(await post(member, exitPath, { reason: "Denied exit" }, "denied"), 403);
    assert.deepEqual(await snapshot(), initialState);
    assert.equal(initialState.sessions, 1);
    assert.equal(initialState.revocations, 0);
    assert.equal(initialState.exits, 0);

    await operator.getByRole("link", { name: "Workspace 处置查询" }).click();
    await operator.getByLabel("Workspace ID").fill(workspace);
    const query = async () => {
        const refreshed = operator.waitForResponse((response) => response.url() === portal + dispositionPath);
        await operator.getByRole("button", { name: "查询", exact: true }).click();
        const response = await refreshed;
        assert.equal(response.status(), 200);
        await operator.getByText("查询完成", { exact: true }).waitFor();
        return response.json();
    };
    const before = await query();
    const bindingPending = fault !== "unconfirmed";
    assert.equal(before.binding.status, bindingPending ? "pending_confirmation" : "recorded");
    if (fault === "missing") assert.equal(before.binding.instance, undefined);
    if (fault === "mismatch") assert.equal(before.binding.instance, "instance-" + workspace);
    assert.deepEqual(await snapshot(), initialState);

    await operator.getByLabel("退出原因", { exact: true }).fill("BEN-07-02 acceptance");
    await operator.getByRole("button", { name: "核对并退出" }).click();
    const accepted = operator.waitForResponse((response) =>
        response.url() === portal + exitPath && response.request().method() === "POST");
    await operator.getByRole("button", { name: "确认退出" }).click();
    const receipt = await accepted;
    assert.equal(receipt.status(), 202);
    const { operationId } = await receipt.json();
    assert.ok(operationId);
    const originalPath = "/api/v1/operations/" + operationId;
    assert.equal(receipt.headers().location, originalPath);
    await control("/run");
    const pending = await waitFor((state) => state.progress === "pending_confirmation");
    assert.equal(pending.exits, 1);
    assert.equal(pending.revocations, 1);
    assert.equal(pending.sessions, 0);
    assert.equal(pending.released, false);
    assert.equal(pending.stops?.length ?? 0, bindingPending ? 0 : 1);
    assert.ok(pending.closeId);
    await assertDenied(await member.request.get(portal + originalPath), 404);

    const readOriginal = async () => {
        const read = operator.waitForResponse((response) => response.url() === portal + originalPath);
        await operator.getByRole("button", { name: "更新退出结果" }).click();
        const response = await read;
        assert.equal(response.status(), 200);
        return response.json();
    };
    const pendingQuery = await query();
    const original = await readOriginal();
    assert.deepEqual(original, pendingQuery.exit);
    assert.equal(original.operationId, operationId);
    assert.equal(original.status, "pending_confirmation");
    assert.equal(original.writeReleased, false);
    assert.equal(original.retrievalChannel, undefined);
    assert.deepEqual(original.pendingChecks,
        bindingPending ? ["workspace_binding", "write_release"] : ["write_release"]);
    await operator.getByText("退出清理待确认", { exact: true }).waitFor();
    await operator.getByText("当前未开放取回", { exact: true }).waitFor();
    await operator.getByText(bindingPending
        ? "核对原实例、卷和绑定版本；核对后端对旧写入权回收的确认"
        : "核对后端对旧写入权回收的确认", { exact: true }).waitFor();

    const retrieval = await post(operator, retrievalPath, {
        ticketId: "test-ticket", claimantVerificationRef: "test-claimant",
        relativePath: "test.txt", reason: "test",
    }, "premature");
    assert.equal(retrieval.status(), 409);
    const stillPending = await snapshot();
    assert.equal(stillPending.retrievals, 0);
    assert.equal(stillPending.destructions, 0);
    assert.equal(stillPending.released, false);
    assert.equal(stillPending.ensures, initialState.ensures);
    if (bindingPending) assert.equal(stillPending.stops?.length ?? 0, 0);

    await control("/recover");
    const resolved = await waitFor((state) => state.progress === "succeeded");
    assert.equal(resolved.closeId, pending.closeId);
    assert.equal(resolved.exits, 1);
    assert.equal(resolved.released, true);
    assert.equal(resolved.ensures, initialState.ensures);
    assert.equal(resolved.retrievals, 0);
    assert.equal(resolved.destructions, 0);
    for (const target of resolved.stops) {
        assert.equal(target.OperationID, pending.closeId);
        assert.equal(target.WorkspaceID, workspace);
        assert.equal(target.MemberID, "disposition-owner");
        assert.equal(target.Instance, "instance-" + workspace);
        assert.equal(target.Volume, "volume-" + workspace);
        assert.equal(target.BindingVersion, "1");
    }
    const recovered = await readOriginal();
    assert.equal(recovered.operationId, operationId);
    assert.equal(recovered.status, "succeeded");
    assert.equal(recovered.workspaceState, "retained");
    assert.equal(recovered.writeReleased, true);
    assert.equal(recovered.pendingChecks, undefined);
    await operator.getByText("退出已完成", { exact: true }).waitFor();
    const final = await query();
    assert.equal(final.binding.status, "recorded");
    assert.deepEqual(final.exit, recovered);
    assert.ok(final.operations.some((op) => op.operationId === operationId));
    assert.equal(await operator.getByText("待核对", { exact: true }).count(), 0);
    console.log(`${fault} workspace=${workspace} exit=${operationId} close=${pending.closeId}`);
} finally {
    await browser.close();
}
