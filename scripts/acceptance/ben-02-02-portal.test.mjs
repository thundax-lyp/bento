import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";
import { setImmediate } from "node:timers/promises";

const html = readFileSync(
    new URL(
        "../../apps/bento-server/internal/web/portal.html",
        import.meta.url,
    ),
    "utf8",
);
const script = html.split('<script type="module">')[1].split("</script>")[0];
const workspace = "/api/v1/workspaces/default";
const opening = workspace + "/open";
const operation = "/api/v1/operations/original";
const access = "/api/v1/workspaces/member-workspace/access";
const ready = { workspaceId: "member-workspace", workspaceState: "available", environmentState: "ready" };

async function portal(responses, confirm = () => true) {
    const open = {};
    const status = {};
    const stop = {};
    const release = {};
    const refresh = {};
    const closeLimits = {};
    const confirmations = { closest: () => ({ addEventListener() {} }) };
    const requests = [];
    const navigation = [];
    let keys = 0;
    runInNewContext(script, {
        crypto: { randomUUID: () => `generated-${++keys}` },
        document: {
            querySelector: (selector) => ({
                "#open": open,
                "#status": status,
                "#stop": stop,
                "#release": release,
                "#refresh": refresh,
                "#close-limits": closeLimits,
                "#confirmation-status": {},
                "#confirmations": confirmations,
            })[selector],
        },
        window: { confirm },
        location: { assign: (address) => navigation.push(address) },
        URL,
        setTimeout: (callback) => queueMicrotask(callback),
        fetch: async (path, { method = "GET", headers } = {}) => {
            requests.push([method, path, headers?.["Idempotency-Key"]]);
            const next = responses.shift();
            assert.ok(next, "unexpected request");
            assert.equal(path, next.path);
            if (next.loss) throw Error("test response lost");
            return {
                ok: (next.status ?? 200) < 400,
                status: next.status ?? 200,
                headers: { get: () => next.location },
                json: async () => next.body,
            };
        },
    });
    await setImmediate();
    return { open, status, stop, release, refresh, requests, navigation };
}

const success = () => [
    { path: operation, body: { status: "succeeded" } },
    { path: workspace, body: ready },
    {
        path: access,
        body: { entryUrl: "https://member-workspace.example.test/" },
    },
];

test("a second click after the lost receipt reuses the same application key", async () => {
    const page = await portal([
        { path: workspace, body: { environmentState: "absent" } },
        { path: opening, loss: true },
        { path: opening, status: 202, location: operation },
        ...success(),
    ]);
    await page.open.onclick();
    assert.equal(page.status.textContent, "test response lost");
    assert.equal(page.open.disabled, false);
    await page.open.onclick();
    assert.deepEqual(page.requests.slice(1, 3), [
        ["POST", opening, "generated-1"],
        ["POST", opening, "generated-1"],
    ]);
    assert.deepEqual(page.navigation, [
        "https://member-workspace.example.test/",
    ]);
});

test("a refreshed portal queries the persisted operation and enters the original Workspace", async () => {
    const page = await portal([
        {
            path: workspace,
            body: {
                environmentState: "provisioning",
                openOperationId: "original",
            },
        },
        ...success(),
    ]);
    assert.equal(page.status.textContent, "Workspace 创建结果待确认");
    await page.open.onclick();
    assert.deepEqual(page.requests, [
        ["GET", workspace, undefined],
        ["GET", operation, undefined],
        ["GET", workspace, undefined],
        ["POST", access, undefined],
    ]);
    assert.deepEqual(page.navigation, [
        "https://member-workspace.example.test/",
    ]);
});

test("the portal keeps querying the accepted operation after Kubernetes stays unknown", async () => {
    const page = await portal([
        { path: workspace, body: { environmentState: "absent" } },
        { path: opening, status: 202, location: operation },
        ...Array.from({ length: 60 }, () => ({
            path: operation,
            body: { status: "pending_confirmation" },
        })),
        ...success(),
    ]);
    await page.open.onclick();
    assert.equal(page.status.textContent, "Workspace 创建结果仍待确认，点击继续查询");
    assert.equal(page.open.textContent, "继续查询");
    assert.deepEqual(page.navigation, []);
    await page.open.onclick();
    assert.equal(page.requests.filter(([, path]) => path === opening).length, 1);
    assert.deepEqual(page.navigation, [
        "https://member-workspace.example.test/",
    ]);
});

const stopPath = "/api/v1/workspaces/member-workspace/stop";
const stopped = { workspaceId: ready.workspaceId, environmentState: "released", closeKind: "stop" };
const receipt = { operationId: "original", kind: "stop" };

for (const [kind, action] of [["stop", "停止"], ["release", "释放"]]) {
    const closePath = `/api/v1/workspaces/member-workspace/${kind}`;
    const receipt = { operationId: "original", kind };

    test(`canceling ${kind} warns about DSH interruption and sends no mutation`, async () => {
        const page = await portal([{ path: workspace, body: ready }], message => {
            assert.match(message, /可能中断正在运行的 DSH 任务/);
            if (kind === "release") assert.match(message, /Workspace 和已保存的文件会保留，可重新打开/);
            return false;
        });
        await page[kind].onclick();
        assert.equal(page.requests.length, 1);
        assert.equal(page.open.disabled, false);
    });

    test(`${kind} waits for its receipt and authoritative Workspace state before reopening`, async () => {
        const page = await portal([
            { path: workspace, body: ready },
            { path: closePath, status: 202, location: operation, body: receipt },
            { path: operation, body: { ...receipt, status: "pending_confirmation" } },
            { path: operation, body: { ...receipt, status: "succeeded" } },
            { path: workspace, body: { ...stopped, closeKind: kind } },
            { path: opening, status: 202, location: operation },
            ...success(),
        ]);
        const stopping = page[kind].onclick();
        assert.equal(page.open.disabled, true);
        assert.equal(page.stop.disabled, true);
        assert.equal(page.release.disabled, true);
        await stopping;
        assert.equal(page.stop.hidden, true);
        assert.equal(page.release.hidden, true);
        assert.equal(page.status.textContent, `Workspace 已${action}，原文件保留`);
        assert.equal(page.open.textContent, "打开 Workspace");
        await page.open.onclick();
        assert.deepEqual(page.requests.slice(1, 6), [
            ["POST", closePath, "generated-1"],
            ["GET", operation, undefined],
            ["GET", operation, undefined],
            ["GET", workspace, undefined],
            ["POST", opening, "generated-2"],
        ]);
        assert.equal(page.navigation.length, 1);
    });
}

test("release rejects a stop receipt without polling its operation", async () => {
    const releasePath = "/api/v1/workspaces/member-workspace/release";
    const page = await portal([
        { path: workspace, body: ready },
        { path: releasePath, status: 202, location: operation, body: receipt },
        { path: workspace, body: ready },
    ]);
    await page.release.onclick();
    assert.equal(page.status.textContent, "释放请求缺少有效的操作回执");
    assert.deepEqual(page.requests.map(([method, path]) => [method, path]), [
        ["GET", workspace],
        ["POST", releasePath],
        ["GET", workspace],
    ]);
});

test("refresh reads the release action separately and blocks open while closing", async () => {
    const page = await portal([
        { path: workspace, body: { ...stopped, environmentState: "closing", closeKind: "release" } },
        { path: workspace, body: { ...stopped, closeKind: "release" } },
    ]);
    assert.equal(page.status.textContent, "正在确认 Workspace 释放");
    assert.equal(page.refresh.hidden, false);
    assert.equal(page.open.disabled, true);
    await page.refresh.onclick();
    assert.equal(page.status.textContent, "Workspace 已释放，原文件保留");
    assert.equal(page.open.disabled, false);
});

test("a lost stop receipt keeps the key for retry while the Workspace still reads ready", async () => {
    const page = await portal([
        { path: workspace, body: ready },
        { path: stopPath, loss: true },
        { path: workspace, body: ready },
        { path: stopPath, status: 202, location: operation, body: receipt },
        { path: operation, body: { ...receipt, status: "succeeded" } },
        { path: workspace, body: stopped },
    ]);
    await page.stop.onclick();
    await page.stop.onclick();
    assert.deepEqual(page.requests.filter(([, path]) => path === stopPath), [
        ["POST", stopPath, "generated-1"],
        ["POST", stopPath, "generated-1"],
    ]);
    assert.equal(page.status.textContent, "Workspace 已停止，原文件保留");
});

for (const kind of ["stop", "release"]) {
    test(`${kind} recovers the persisted operation after losing both receipts`, async () => {
        const closePath = `/api/v1/workspaces/member-workspace/${kind}`;
        const closing = {
            ...ready,
            environmentState: "closing",
            closeKind: kind,
            closeOperationId: "original",
        };
        const pending = {
            path: operation,
            body: {
                operationId: "original",
                kind,
                status: "pending_confirmation",
            },
        };
        const page = await portal([
            { path: workspace, body: ready },
            { path: closePath, loss: true },
            { path: workspace, body: closing },
            { path: operation, loss: true },
            { path: workspace, body: closing },
            pending,
            { path: workspace, body: closing },
            { path: operation, body: { ...pending.body, status: "succeeded" } },
            { path: workspace, body: { ...stopped, closeKind: kind } },
        ]);
        await page[kind].onclick();
        assert.match(page.status.textContent, /正在确认 Workspace/);
        assert.equal(page.open.disabled, true);
        assert.equal(page.refresh.hidden, false);
        await page.refresh.onclick();
        assert.match(page.status.textContent, /正在确认 Workspace/);
        assert.equal(page.open.disabled, true);
        await page.refresh.onclick();
        assert.equal(page.open.disabled, false);
        assert.deepEqual(
            page.requests.filter(([method]) => method === "POST"),
            [["POST", closePath, "generated-1"]],
        );

        const reloaded = await portal([
            { path: workspace, body: closing },
            pending,
        ]);
        assert.equal(reloaded.open.disabled, true);
        assert.deepEqual(
            reloaded.requests.map(([method, path]) => [method, path]),
            [
                ["GET", workspace],
                ["GET", operation],
            ],
        );
    });
}

test("the portal disables access until it can reconcile a lost close response", async () => {
    const page = await portal([
        { path: workspace, body: ready },
        { path: stopPath, loss: true },
        { path: workspace, loss: true },
        { path: workspace, body: ready },
        { path: stopPath, status: 202, location: operation, body: receipt },
        { path: operation, body: { ...receipt, status: "succeeded" } },
        { path: workspace, body: stopped },
    ]);
    await page.stop.onclick();
    assert.equal(page.open.disabled, true);
    assert.equal(page.refresh.hidden, false);
    await page.refresh.onclick();
    await page.stop.onclick();
    assert.deepEqual(page.requests.filter(([, path]) => path === stopPath), [
        ["POST", stopPath, "generated-1"],
        ["POST", stopPath, "generated-1"],
    ]);
});

test("an open conflict reconciles the in-flight close and leaves access disabled", async () => {
    const page = await portal([
        { path: workspace, body: stopped },
        { path: opening, status: 409 },
        { path: workspace, body: { ...ready, environmentState: "closing", closeKind: "stop", closeOperationId: "original" } },
        { path: operation, body: { ...receipt, status: "pending_confirmation" } },
        { path: workspace, body: stopped },
        { path: opening, status: 202, location: operation },
        ...success(),
    ]);
    await page.open.onclick();
    assert.equal(page.status.textContent, "正在确认 Workspace 停止");
    assert.equal(page.open.disabled, true);
    assert.deepEqual(page.navigation, []);
    await page.refresh.onclick();
    await page.open.onclick();
    assert.deepEqual(page.requests.filter(([, path]) => path === opening), [
        ["POST", opening, "generated-1"],
        ["POST", opening, "generated-2"],
    ]);
    assert.equal(page.navigation.length, 1);
});

test("maintenance disables first allocation until the portal refreshes an enabled summary", async () => {
    const page = await portal([
        { path: workspace, body: { workspaceState: "uninitialized", environmentState: "allocation_paused" } },
        { path: workspace, body: { workspaceState: "uninitialized", environmentState: "absent" } },
    ]);
    assert.match(page.status.textContent, /环境维护中/);
    assert.equal(page.open.disabled, true);
    assert.equal(page.refresh.hidden, false);
    await page.refresh.onclick();
    assert.equal(page.open.disabled, false);
    assert.deepEqual(page.requests, [
        ["GET", workspace, undefined],
        ["GET", workspace, undefined],
    ]);
});

test("maintenance beginning after page load blocks a stale open and preserves the key", async () => {
    const absent = { workspaceState: "uninitialized", environmentState: "absent" };
    const page = await portal([
        { path: workspace, body: absent },
        { path: opening, status: 503, body: { code: "workspace_allocation_paused" } },
        { path: workspace, body: absent },
        { path: opening, status: 202, location: operation },
        ...success(),
    ]);
    await page.open.onclick();
    assert.match(page.status.textContent, /环境维护中/);
    assert.equal(page.open.disabled, true);
    assert.equal(page.refresh.hidden, false);
    await page.refresh.onclick();
    await page.open.onclick();
    assert.deepEqual(page.requests.filter(([, path]) => path === opening), [
        ["POST", opening, "generated-1"],
        ["POST", opening, "generated-1"],
    ]);
    assert.equal(page.navigation.length, 1);
});
