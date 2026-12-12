import assert from "node:assert/strict";
import { once } from "node:events";
import { readFile } from "node:fs/promises";
import { createServer } from "node:http";

const { chromium } = await import(process.env.BENTO_TEST_PLAYWRIGHT_MODULE);
const html = await readFile(new URL("../../apps/bento-server/internal/web/disposition.html", import.meta.url), "utf8");
const exit = {
    kind: "exit", operationId: "exit-1", memberId: "member-1", status: "succeeded",
    memberState: "revoked", workspaceState: "retained", writeReleased: true,
    retainUntil: new Date(Date.now() + 3600_000).toISOString(),
};
const disposition = {
    workspaceId: "workspace-1", memberId: exit.memberId, workspaceState: "retained",
    binding: { status: "recorded" }, exit, operations: [],
};
const server = createServer((request, response) => {
    if (request.url === "/ops/disposition") {
        response.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
        response.end(html);
        return;
    }
    const bodies = {
        "/api/v1/ops/confirmation-cases": [],
        "/api/v1/ops/workspaces/workspace-1/disposition": disposition,
        "/api/v1/operations/exit-1": disposition.exit,
    };
    const body = bodies[request.url];
    response.writeHead(body ? 200 : 404, { "Content-Type": "application/json" });
    response.end(JSON.stringify(body ?? {}));
});

server.listen(0, "127.0.0.1");
await once(server, "listening");
let browser;
try {
    browser = await chromium.launch({ executablePath: process.env.BENTO_TEST_CHROMIUM });
    const page = await browser.newPage();
    page.setDefaultTimeout(5000);
    await page.goto(`http://127.0.0.1:${server.address().port}/ops/disposition`);
    await page.locator("#query input").fill(disposition.workspaceId);

    async function query() {
        const result = page.waitForResponse((response) => response.url().endsWith("/disposition"));
        await page.locator("#query button").click();
        assert.equal((await result).status(), 200);
        await page.locator("#status").getByText("查询完成", { exact: true }).waitFor();
    }

    async function field(list, label, expected) {
        const value = page.locator(list).getByText(label, { exact: true }).locator("+ dd");
        await value.getByText(expected, { exact: true }).waitFor();
    }

    await query();
    await field("#details", "Workspace 状态", "保留中");
    await field("#exit-details", "退出后的 Workspace 状态", "保留中");

    disposition.exit = { ...exit, workspaceState: "retention_expired" };
    await page.locator("#read-exit").click();
    await field("#details", "Workspace 状态", "保留期已结束");
    await field("#exit-details", "退出后的 Workspace 状态", "保留期已结束");

    disposition.workspaceState = "destroyed";
    disposition.exit = { ...exit, workspaceState: "destroyed" };
    disposition.destruction = { onlineDeletion: "confirmed" };
    for (const [state, label] of [
        ["retained", "备份仍在保留期"],
        ["expired_disposed", "到期处置已确认"],
        ["pending_confirmation", "待确认"],
    ]) {
        disposition.destruction.backupState = state;
        await query();
        await field("#details", "Workspace 状态", "已销毁");
        await field("#details", "备份", label);
    }
} finally {
    await browser?.close();
    server.close();
}
