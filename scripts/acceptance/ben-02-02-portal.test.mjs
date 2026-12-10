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
const ready = { workspaceId: "member-workspace", environmentState: "ready" };

async function portal(responses) {
    const open = {};
    const status = {};
    const requests = [];
    const navigation = [];
    let keys = 0;
    runInNewContext(script, {
        crypto: { randomUUID: () => `generated-${++keys}` },
        document: {
            querySelector: (selector) => (selector === "#open" ? open : status),
        },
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
                ok: true,
                status: next.status ?? 200,
                headers: { get: () => next.location },
                json: async () => next.body,
            };
        },
    });
    await setImmediate();
    return { open, status, requests, navigation };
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
