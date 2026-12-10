import assert from "node:assert/strict";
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
    await operator.getByText("退出待确认", { exact: true }).waitFor();
    await summary.getByText("已撤权", { exact: true }).waitFor();
    await summary.getByText(/^已请求 · /).waitFor();
    await summary.getByText("关闭中", { exact: true }).waitFor();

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
    console.log("operation " + receipt.operationId);
    console.log(
        "Validated browser authorization, cancellation, same-key replay, same-operation read retry, and retained state.",
    );
} finally {
    await browser?.close();
    proxy.close();
}
