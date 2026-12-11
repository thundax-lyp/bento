import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { workspaceFixtureProxy } from "./fixtures/workspace-browser-proxy.mjs";

const [module, portal, issuer, fixture] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const proxy = await workspaceFixtureProxy(portal);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: ["--ignore-certificate-errors"],
    proxy: proxy.settings,
}).catch(error => {
    proxy.close();
    throw error;
});
const base = portal + "/api/v1/workspaces/default";

async function login(member) {
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    await context.addCookies([{ name: "test_subject", value: member, url: issuer }]);
    const page = await context.newPage();
    page.setDefaultTimeout(8_000);
    page.setDefaultNavigationTimeout(8_000);
    const callback = page.waitForResponse(response =>
        response.url().startsWith(portal + "/auth/callback?"));
    assert.equal((await page.goto(portal)).status(), 200);
    assert.equal((await callback).status(), 303);
    return page;
}

function button(page, name) {
    return page.getByRole("button", { name, exact: true });
}

async function readOriginal(page, action, member) {
    const access = page.waitForResponse(response =>
        response.request().method() === "POST" && response.url().endsWith("/access"));
    await button(page, action).click();
    assert.equal((await access).status(), 200);
    await page.waitForURL(url => url.hostname.endsWith(".env.test") && !url.search, { waitUntil: "commit" });
    assert.equal((await page.locator("body").innerText()).trim(), "original " + member);
}

try {
    const control = await login("control");
    await readOriginal(control, "打开 Workspace", "control");
    const first = await login("first");
    const initial = await (await first.request.get(base)).json();
    assert.equal(initial.environmentState, "absent");
    assert.equal(initial.workspaceId, undefined);
    const opening = first.waitForResponse(response =>
        response.url() === base + "/open" && response.request().method() === "POST");
    await button(first, "打开 Workspace").click();
    const accepted = await opening;
    assert.equal(accepted.status(), 202);
    const operationPath = accepted.headers().location;
    assert.match(operationPath, /^\/api\/v1\/operations\/[^/]+$/);
    const operation = portal + operationPath;
    const id = operationPath.split("/").at(-1);
    async function checkBindingPending() {
        const data = await (await first.request.get(base)).json();
        assert.equal(data.openOperationId, id);
        assert.equal(data.appUrl, undefined);
        assert.equal(data.environmentState, "binding_pending_confirmation");
        assert.deepEqual(await (await first.request.get(operation)).json(), {
            operationId: id, status: "pending_confirmation", kind: "open",
            preparationPhase: "checking_binding",
        });
        assert.equal((await first.request.post(
            portal + "/api/v1/workspaces/" + data.workspaceId + "/access",
            { headers: { Origin: portal } },
        )).status(), 404);
        return data.workspaceId;
    }
    const workspaceId = await checkBindingPending();
    assert.equal((await control.request.get(operation)).status(), 404);
    const advance = async () => {
        assert.equal((await fetch(fixture + "/first-ready", { method: "POST" })).status, 204);
    };
    const progress = first.getByText("Workspace 绑定待核对，暂时无法访问或处置。", { exact: true });
    await progress.waitFor();
    await advance();
    // An observed mismatch stays fenced until the original binding and DSH are ready.
    assert.equal((await first.reload()).status(), 200);
    await progress.waitFor();
    assert.equal(await checkBindingPending(), workspaceId);
    await advance();
    await readOriginal(first, "继续查询", "first");
    assert.equal(await first.evaluate(async () => (await fetch("/write-probe", { method: "POST" })).status), 204);
    assert.deepEqual(await (await first.request.get(operation)).json(), {
        operationId: id, status: "succeeded", kind: "open",
    });
    assert.notEqual(new URL(first.url()).hostname, new URL(control.url()).hostname);
    await first.context().close();
    console.log("first allocation: isolated ownership, mount/readiness gates, reload, original operation and app verified");
    for (const [stage, message] of Object.entries({
        backend_rejected: "后端拒绝请求。请联系管理员解除拒绝后重试。",
        insufficient_capacity: "环境容量不足。请等待管理员补足计算或存储容量后重试。",
        volume_mount_failed: "工作区卷挂载失败。请联系管理员恢复原卷的挂载后重试。",
        dsh_startup_failed: "DSH 启动失败。请联系管理员恢复 DSH 服务后重试。",
    })) {
        const page = await login(stage);
        const accepted = page.waitForResponse(response =>
            response.url() === base + "/open" && response.request().method() === "POST");
        await button(page, "打开 Workspace").click();
        const receipt = await accepted;
        assert.equal(receipt.status(), 202);
        const path = receipt.headers().location;
        assert.match(path, /^\/api\/v1\/operations\/[^/]+$/);
        const location = portal + path;
        const original = path.split("/").at(-1);
        await page.getByText(message, { exact: true }).waitFor();
        const state = await (await page.request.get(base, { timeout: 5000 })).json();
        assert.equal(state.openOperationId, original);
        assert.equal(state.failureStage, stage);
        assert.equal(state.environmentState, "preparation_failed");
        assert.equal(state.appUrl, undefined);
        assert.deepEqual(await (await page.request.get(location)).json(), {
            operationId: original, status: "preparation_failed", kind: "open", failureStage: stage,
        });
        assert.equal((await control.request.get(location)).status(), 404);
        assert.equal((await page.request.post(
            portal + "/api/v1/workspaces/" + state.workspaceId + "/access",
            { headers: { Origin: portal } },
        )).status(), 404);
        assert.equal((await page.reload()).status(), 200);
        await page.getByText(message, { exact: true }).waitFor();
        assert.equal((await control.reload()).status(), 200);
        assert.equal((await control.locator("body").innerText()).trim(), "original control");
        assert.equal((await fetch(fixture + "/repair?member=" + stage, { method: "POST" })).status, 204);
        const retry = page.waitForResponse(response => response.url() === base + "/open");
        await readOriginal(page, "重试准备", stage);
        assert.equal((await retry).headers().location, path);
        assert.equal(await page.evaluate(async () => (await fetch("/write-probe", { method: "POST" })).status), 204);
        assert.equal((await (await page.request.get(location)).json()).status, "succeeded");
        await page.context().close();
        console.log(stage + ": failure, reload, gated access, same-operation retry, original file and writer verified");
    }
} finally {
    proxy.close();
    await browser.close();
}
