import assert from "node:assert/strict";
import { createHash, randomUUID } from "node:crypto";
import { pathToFileURL } from "node:url";
import { setTimeout as delay } from "node:timers/promises";
import { readPdf } from "./ben-a02-lifecycle.mjs";

const [module, portal, listener, issuer] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: [
        "--no-proxy-server",
        "--ignore-certificate-errors",
        `--host-resolver-rules=MAP *.env.test ${listener}`,
    ],
});
let stage = "login";
try {
    const login = async (subject) => {
        const context = await browser.newContext({
            ignoreHTTPSErrors: true,
            locale: "en-US",
        });
        await context.addCookies([
            { name: "test_subject", value: subject, url: issuer },
        ]);
        const page = await context.newPage();
        page.setDefaultTimeout(20_000);
        await page.goto(portal + "/");
        return page;
    };
    const alice = await login("admitted");
    const bob = await login("neighbor");
    const portalStatus = [];
    alice.on("response", (response) => {
        const address = new URL(response.url());
        if (address.origin === portal && address.pathname.startsWith("/api/")) {
            const key =
                address.pathname.replace(/\/[0-9a-f-]{36}(?=\/|$)/g, "/:id") +
                "=" +
                response.status();
            if (portalStatus.at(-1) !== key) portalStatus.push(key);
        }
    });

    async function get(page, url) {
        const tab = await page.context().newPage();
        try {
            const pending = tab.waitForResponse(
                (response) => response.url() === url,
                { timeout: 20_000 },
            );
            pending.catch(() => {});
            await tab.goto(url).catch((error) => {
                if (!error.message.includes("ERR_HTTP_RESPONSE_CODE_FAILURE"))
                    throw error;
            });
            const response = await pending;
            return {
                status: response.status(),
                body: response.ok() ? await response.text() : "",
            };
        } finally {
            await tab.close();
        }
    }
    const summary = async () => {
        const response = await get(
            alice,
            portal + "/api/v1/workspaces/default",
        );
        assert.equal(response.status, 200);
        return JSON.parse(response.body);
    };
    const post = (page, url) =>
        page.evaluate(
            async ({ url, key }) => {
                const response = await fetch(url, {
                    method: "POST",
                    headers: { "Idempotency-Key": key },
                });
                return { status: response.status, body: await response.text() };
            },
            { url, key: randomUUID() },
        );
    async function openWorkspace() {
        const entry = alice.waitForResponse(
            (response) => new URL(response.url()).pathname === "/_bento/entry",
            { timeout: 180_000 },
        );
        entry.catch(() => {});
        let navigating = false;
        const onAccess = (response) => {
            const address = new URL(response.url());
            if (
                address.origin === portal &&
                address.pathname.endsWith("/access") &&
                response.ok()
            )
                navigating = true;
        };
        alice.on("response", onAccess);
        try {
            const open = alice.locator("#open");
            const refresh = alice.locator("#refresh");
            for (;;) {
                if (!navigating && alice.url().startsWith(portal + "/")) {
                    if (
                        (await refresh.isVisible()) &&
                        (await refresh.isEnabled())
                    )
                        await refresh.click();
                    if (await open.isEnabled()) await open.click();
                }
                const response = await Promise.race([entry, delay(1000)]);
                if (response) {
                    assert.equal(response.status(), 303);
                    break;
                }
            }
        } catch (error) {
            console.error(
                "Portal response sequence:",
                portalStatus.slice(-15).join(" "),
            );
            const state = await alice
                .locator("#status")
                .textContent({ timeout: 1000 })
                .catch(() => null);
            if (state && !state.includes("http"))
                console.error("Portal status:", state);
            throw error;
        } finally {
            alice.off("response", onAccess);
        }
        await alice.waitForURL(
            (url) =>
                url.hostname.endsWith(".env.test") &&
                url.origin !== portal &&
                url.pathname === "/",
        );
    }
    async function rpc(method, args) {
        return alice.evaluate(
            async ({ method, args }) => {
                const rpcId = crypto.randomUUID();
                const response = await fetch("/api/" + method, {
                    method: "POST",
                    headers: { "Content-Type": "application/json" },
                    body: JSON.stringify({
                        type: "client-request",
                        rpcId,
                        method,
                        payload: { args },
                    }),
                });
                if (!response.ok)
                    throw new Error(
                        "DSH RPC HTTP " + response.status + " " + method,
                    );
                const envelope = await response.json();
                if (envelope.rpcId !== rpcId || !envelope.result?.ok)
                    throw new Error("Invalid DSH RPC result");
                return envelope.result.value;
            },
            { method, args },
        );
    }
    stage = "initial open";
    await openWorkspace();
    const before = await summary();
    const origin = before.appUrl;
    async function verifyPdfLimits() {
        const response = await get(alice, origin + "/api/bento/workspace-pdf/limits");
        assert.equal(response.status, 200);
        const limits = JSON.parse(response.body);
        assert.equal(limits.maxBytes, Number(process.env.BENTO_PDF_MAX_BYTES || 262144));
        assert.equal(limits.workspaceQuotaBytes, Number(process.env.BENTO_PDF_WORKSPACE_QUOTA_BYTES || 1048576));
    }
    await verifyPdfLimits();

    stage = "DSH data and Workspace file";
    const sessionId = "session-" + randomUUID();
    const session = await rpc("session/create", {
        request: { cwd: "/workspace", sessionId },
    });
    assert.equal(session.sessionId, sessionId);
    const title = "Bento local persistence " + randomUUID();
    assert.equal(
        (await rpc("session/rename", { request: { sessionId, title } })).title,
        title,
    );
    const file = Buffer.from("%PDF-1.4\n% Bento local acceptance\n%%EOF\n");
    const name = "ben08-" + randomUUID() + ".pdf";
    const source = {
        name,
        path: "/workspace/" + name,
        bytes: file.length,
        sha256: createHash("sha256").update(file).digest("hex"),
    };
    const saved = await alice.evaluate(
        async ({ source, bytes }) => {
            const query = new URLSearchParams({
                name: source.name,
                sha256: source.sha256,
            });
            const response = await fetch("/api/bento/workspace-pdf?" + query, {
                method: "POST",
                headers: { "Content-Type": "application/pdf" },
                body: new Uint8Array(bytes),
            });
            return { status: response.status, body: await response.json() };
        },
        { source, bytes: [...file] },
    );
    assert.equal(saved.status, 201);
    assert.equal(saved.body.path, source.path);
    assert.equal(saved.body.sha256, source.sha256);
    await readPdf(alice, origin, source, 15_000, assert.ok);

    stage = "reject unsupported stop";
    await alice.goto(portal + "/");
    await alice.locator("#close-limits").waitFor({ state: "visible" });
    assert.equal(await alice.locator("#stop").isVisible(), false);
    assert.match(
        await alice.locator("#close-limits").innerText(),
        /不支持停止/,
    );
    const endpoint = portal + "/api/v1/workspaces/" + before.workspaceId;
    const refused = await post(alice, endpoint + "/stop");
    assert.equal(refused.status, 409);
    assert.equal(
        JSON.parse(refused.body).code,
        "provider_operation_unsupported",
    );
    assert.equal((await post(bob, endpoint + "/release")).status, 404);
    assert.equal((await get(bob, origin + "/")).status, 401);
    assert.deepEqual(await summary(), before);

    const faultURL = process.env.BENTO_TEST_PROVIDER_FAULT_URL;
    const fault = async (action) => {
        const response = await fetch(faultURL + "/" + action, {
            method: "POST",
            headers: {
                Authorization:
                    "Bearer " + process.env.BENTO_TEST_PROVIDER_FAULT_SECRET,
            },
        });
        assert.ok(response.ok);
        return response;
    };
    if (faultURL) {
        stage = "provider connection outage";
        await fault("interrupt");
        try {
            assert.equal(
                (await summary()).environmentState,
                "backend_unavailable",
            );
            assert.equal((await get(alice, origin + "/")).status, 502);
            assert.equal((await get(bob, origin + "/")).status, 401);
            await alice.reload();
            await alice.waitForFunction(() =>
                document
                    .querySelector("#status")
                    .textContent.includes("环境后端暂不可用"),
            );
        } finally {
            await fault("restore");
        }
        stage = "reauthorize original binding";
        await openWorkspace();
        assert.deepEqual(await summary(), before);
        assert.ok(
            (await rpc("session/list", { _request: {} })).items.some(
                (item) => item.sessionId === sessionId || item.id === sessionId,
            ),
        );
        await alice.goto(portal + "/");
    }

    stage = "portal release";
    alice.on("dialog", (dialog) => void dialog.accept());
    const released = alice.waitForResponse(
        (response) => response.url() === endpoint + "/release",
    );
    await alice.locator("#release").click();
    const releaseResponse = await released;
    assert.equal(releaseResponse.status(), 202);
    const receipt = await releaseResponse.json();
    const retry = await alice.evaluate(
        async ({ url, key }) => {
            const response = await fetch(url, {
                method: "POST",
                headers: { "Idempotency-Key": key },
            });
            return { status: response.status, body: await response.json() };
        },
        {
            url: releaseResponse.url(),
            key: releaseResponse.request().headers()["idempotency-key"],
        },
    );
    assert.equal(retry.status, 202);
    assert.equal(retry.body.operationId, receipt.operationId);
    await alice.waitForFunction(
        () => document.querySelector("#status").textContent.includes("已释放"),
        undefined,
        { timeout: 90_000 },
    );
    assert.equal((await summary()).environmentState, "released");
    assert.equal((await get(alice, origin + "/")).status, 401);

    stage = "portal reopen and readback";
    await openWorkspace();
    const after = await summary();
    assert.equal(after.workspaceId, before.workspaceId);
    assert.equal(after.appUrl, origin);
    await verifyPdfLimits();
    const sessions = await rpc("session/list", { _request: {} });
    assert.ok(
        sessions.items.some((item) => item.sessionId === sessionId),
        "Original DSH session missing",
    );
    const original = await rpc("session/projections", {
        request: { sessionId },
    });
    assert.equal(original.values.title, title);
    await readPdf(alice, origin, source, 15_000, assert.ok);
    let connectionFaultVerified = false;
    if (faultURL) {
        const evidence = await (await fault("evidence")).json();
        if (process.env.BENTO_LOCAL_EMBED_API_PORT) {
            assert.deepEqual(
                evidence,
                { lostCreate: true, creates: 2 },
                JSON.stringify(evidence),
            );
        }
        connectionFaultVerified = true;
    }
    console.log(
        JSON.stringify({
            connectionFaultVerified,
            lostReleaseConfirmation: true,
            workspace: before.workspaceId,
            archiveFileSHA256: source.sha256,
            dshSession: sessionId,
            release: 202,
            reopen: 303,
            unsupportedStop: 409,
            crossMember: 404,
        }),
    );
} catch (error) {
    console.error(
        stage,
        error.name,
        typeof error.actual === "number" ? error.actual : "",
        error.message?.match(
            /DSH RPC HTTP [0-9]+ [a-zA-Z/]+|Invalid DSH RPC result/,
        )?.[0] ?? "",
        error.stack?.match(/ben-08-local-provider\.mjs:\d+:\d+/)?.[0] ?? "",
    );
    process.exitCode = 1;
} finally {
    await browser.close();
}
