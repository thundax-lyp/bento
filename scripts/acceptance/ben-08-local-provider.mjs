import { access, writeFile } from "node:fs/promises";
import { join } from "node:path";
import assert from "node:assert/strict";
import { createHash, randomUUID } from "node:crypto";
import { pathToFileURL } from "node:url";
import { setTimeout as delay } from "node:timers/promises";
import { readWorkspaceFile, uploadWorkspaceAttachment } from "./native-workspace-files.mjs";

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
    const login = async (subject, userAgent) => {
        const context = await browser.newContext({
            ignoreHTTPSErrors: true,
            userAgent,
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
    const post = (page, url, headers = {}) =>
        page.evaluate(
            async ({ url, key, headers }) => {
                const response = await fetch(url, {
                    method: "POST",
                    headers: { "Idempotency-Key": key, ...headers },
                });
                return { status: response.status, body: await response.text() };
            },
            { url, key: randomUUID(), headers },
        );
    async function openWorkspace(page = alice) {
        const entry = page.waitForResponse(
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
        page.on("response", onAccess);
        try {
            // Initial refresh can hide #refresh while Playwright waits for a stable
            // button. Re-resolve the current action on every click attempt.
            const action = page.locator("#refresh:visible:enabled, #open:visible:enabled");
            for (;;) {
                if (
                    !navigating &&
                    page.url().startsWith(portal + "/") &&
                    (await action.isVisible())
                )
                    await Promise.race([
                        entry,
                        action.click({ noWaitAfter: true }),
                    ]);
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
            const state = await page
                .locator("#status")
                .textContent({ timeout: 1000 })
                .catch(() => null);
            if (state && !state.includes("http"))
                console.error("Portal status:", state);
            throw error;
        } finally {
            page.off("response", onAccess);
        }
        await page.waitForURL(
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
    const source = await uploadWorkspaceAttachment(alice, origin, sessionId);
    await readWorkspaceFile(alice, origin, source, 15_000, assert.ok);

    const fixture = process.env.BENTO_TEST_WORKSPACE_FIXTURE;
    const rootFile = fixture && {
        path: "/workspace/ben-" + before.workspaceId + ".txt",
        bytes: Buffer.byteLength(before.workspaceId),
        sha256: createHash("sha256").update(before.workspaceId).digest("hex"),
    };
    async function verifyRootFile(phase) {
        stage = "Workspace root " + phase;
        await readWorkspaceFile(alice, origin, rootFile, 15000, assert.ok);
        console.log(JSON.stringify({ phase, rootFile }));
    }
    if (rootFile) {
        await writeFile(join(fixture, "workspace.ready"), before.workspaceId, { flag: "wx" });
        const deadline = Date.now() + 60000;
        for (;;) {
            try {
                await access(join(fixture, "workspace.done"));
                break;
            } catch (error) {
                if (error.code !== "ENOENT" || Date.now() >= deadline) throw error;
                await delay(250);
            }
        }
        await verifyRootFile("before");
    }
    const transfer = process.env.BENTO_TEST_TRANSFER_REOPEN === "1"
        ? await transferFiles()
        : null;

    // The operator drives the two real cutovers outside the browser.
    // A signal alone is insufficient: reauthorize and read both objects.
    const checkpoints = process.env.BENTO_TEST_PROVIDER_CUTOVERS;
    if (checkpoints) {
        const target = process.env.BENTO_TEST_PROVIDER_CUTOVER;
        assert.ok(["gateway", "database"].includes(target));
        stage = "cutover " + target;
        const signal = join(checkpoints, target);
        const started = Date.now();
        await writeFile(signal + ".ready", String(started), { flag: "wx" });
        for (;;) {
            try {
                await access(signal + ".done");
                break;
            } catch (err) {
                if (err.code !== "ENOENT" || Date.now() - started > 120000)
                    throw err;
                await delay(250);
            }
        }
        await alice.goto(portal + "/");
        await openWorkspace();
        assert.deepEqual(await summary(), before);
        const result = await rpc("session/projections", {
            request: { sessionId },
        });
        assert.equal(result.values.title, title);
        await readWorkspaceFile(alice, origin, source, 15000, assert.ok);
        console.log(
            JSON.stringify({
                target,
                elapsedMs: Date.now() - started,
                workspace: before.workspaceId,
                sessionId,
                sha256: source.sha256,
            }),
        );
    }
    stage = "reject unsupported stop";
    await alice.goto(portal + "/");
    await alice.locator("#close-limits").waitFor({ state: "visible" });
    assert.equal(await alice.locator("#stop").isVisible(), false);
    assert.match(
        await alice.locator("#close-limits").innerText(),
        /不支持停止/,
    );
    const endpoint = portal + "/api/v1/workspaces/" + before.workspaceId;
    assert.deepEqual(before.closeCapabilities, { stop: false, release: true });
    assert.equal(await alice.locator("#release").isEnabled(), true);
    const limits = await alice.locator("#close-limits").innerText();
    assert.match(limits, /不支持停止、挂起、原进程恢复/);
    assert.match(limits, /核对已保存的文件和会话.*更换实例后原进程不会延续/);
    assert.equal(
        await alice.getByRole("button", { name: /停止|挂起|恢复/ }).count(),
        0,
    );
    console.log(limits, before.closeCapabilities);
    for (const action of ["stop", "suspend", "pause", "resume", "restore"]) {
        const refused = await post(alice, endpoint + "/" + action, {
            "X-Bento-Test": "unsupported",
        });
        console.log(action, refused.status);
        assert.equal(refused.status, action === "stop" ? 409 : 404);
        if (action === "stop") {
            assert.equal(
                JSON.parse(refused.body).code,
                "provider_operation_unsupported",
            );
        }
        assert.deepEqual(await summary(), before);
        const access = await get(alice, origin + "/");
        assert.equal(access.status, 200);
        console.log(
            action,
            "summary unchanged, original access",
            access.status,
        );
    }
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
    const sessions = await rpc("session/list", { _request: {} });
    assert.ok(
        sessions.items.some((item) => item.sessionId === sessionId),
        "Original DSH session missing",
    );
    const original = await rpc("session/projections", {
        request: { sessionId },
    });
    assert.equal(original.values.title, title);
    await readWorkspaceFile(alice, origin, source, 15_000, assert.ok);
    if (rootFile) await verifyRootFile("after");
    if (transfer) await transferFiles(transfer);
    else if (process.env.BENTO_TEST_TRANSFER === "1") await transferFiles();
    async function transferFiles(previous) {
        const files = [];
        for (const size of [1, 10, 100]) {
            stage = (previous ? "restore " : "transfer ") + size + " MiB";
            const prior = previous?.find((file) => file.size === size);
            if (previous) assert.ok(prior);
            const name = prior?.name ?? "transfer-" + randomUUID() + ".bin";
            const result = await alice.evaluate(
                async ({ name, size, sessionId, expected }) => {
                    async function digest(bytes) {
                        return Array.from(
                            new Uint8Array(
                                await crypto.subtle.digest("SHA-256", bytes),
                            ),
                            (n) => n.toString(16).padStart(2, "0"),
                        ).join("");
                    }
                    let sha256 = expected;
                    let uploadMs;
                    const length = size * 1024 * 1024;
                    if (!expected) {
                        const data = new Uint8Array(size * 1024 * 1024);
                        for (let i = 0; i < data.length; i += 65536)
                            crypto.getRandomValues(data.subarray(i, i + 65536));
                        sha256 = await digest(data);
                        const start = performance.now();
                        const upload = await fetch(
                            "/api/session/uploadFileBinary?" +
                                new URLSearchParams({ sessionId, name }),
                            {
                                method: "POST",
                                headers: { "Content-Type": "application/octet-stream" },
                                body: new Blob([data], { type: "application/octet-stream" }),
                                signal: AbortSignal.timeout(120000),
                            },
                        );
                        const receipt = await upload.json();
                        uploadMs = performance.now() - start;
                        if (
                            upload.status !== 200 ||
                            !receipt.ok || !receipt.value?.receiptId ||
                            receipt.value.file?.attachmentId !== "sha256:" + sha256 ||
                            receipt.value.file.name !== name ||
                            receipt.value.file.bytes !== data.length
                        )
                            return { upload: upload.status };
                    }
                    const path = "/workspace/.dsh/attachments/v1/files/" + sha256.slice(0, 2) + "/" + sha256 + "/" + name;
                    const downloadStart = performance.now();
                    const received = new Uint8Array(length);
                    for (let offset = 0; offset < length;) {
                        const rpcId = crypto.randomUUID();
                        const response = await fetch(
                            "/api/workspaceFiles/readBytes",
                            {
                                method: "POST",
                                headers: { "Content-Type": "application/json" },
                                signal: AbortSignal.timeout(120000),
                                body: JSON.stringify({
                                    type: "client-request",
                                    rpcId,
                                    method: "workspaceFiles/readBytes",
                                    payload: {
                                        args: {
                                            workspaceFileScopeId: sessionId,
                                            path,
                                            options: { range: { offset } },
                                        },
                                    },
                                }),
                            },
                        );
                        if (
                            !response.ok ||
                            !response.headers
                                .get("content-type")
                                ?.startsWith("multipart/form-data")
                        )
                            return { download: response.status, uploadMs };
                        const parts = await response.formData();
                        const envelope = JSON.parse(parts.get("metadata"));
                        const attachment = envelope.attachments?.find(
                            (item) =>
                                item.codec === "bytes" && item.path?.[0] === "data",
                        );
                        const bytes = await parts
                            .get(attachment.part)
                            .arrayBuffer();
                        const read = envelope.result.value;
                        const end = offset + bytes.byteLength;
                        if (
                            envelope.rpcId !== rpcId ||
                            !envelope.result.ok ||
                            read.offset !== offset ||
                            read.absolutePath !== path ||
                            !bytes.byteLength ||
                            end > length ||
                            read.eof !== (end === length)
                        )
                            return { verified: false, offset };
                        received.set(new Uint8Array(bytes), offset);
                        offset = end;
                    }
                    const downloadMs = performance.now() - downloadStart;
                    const verified = (await digest(received)) === sha256;
                    return { uploadMs, downloadMs, sha256, verified };
                },
                { name, size, sessionId, expected: prior?.sha256 },
            );
            console.log(JSON.stringify({ stage, sizeMiB: size, ...result }));
            assert.equal(result.verified, true);
            files.push({ name, size, sha256: result.sha256 });
        }
        return files;
    }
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
    let revocation;
    if (process.env.BENTO_TEST_PROVIDER_REVOKE === "1") {
        stage = "secondary login";
        const other = await login("admitted", "BentoAcceptanceSecondary");
        await openWorkspace(other);
        const operator = await login("operator");
        const pages = [alice, other];
        stage = "live connections";
        await Promise.all(
            pages.map((page) =>
                page.evaluate(
                    () =>
                        new Promise((resolve, reject) => {
                            const ws = new WebSocket(
                                "wss://" + location.host + "/api/remote.mux",
                            );
                            window.probe = ws;
                            ws.onopen = () => resolve();
                            ws.onerror = () =>
                                reject(new Error("mux open failed"));
                            ws.onclose = () => {
                                window.closedAt = Date.now();
                            };
                            setTimeout(
                                () => reject(new Error("mux open timeout")),
                                10000,
                            );
                        }),
                ),
            ),
        );
        if (process.env.BENTO_TEST_PROVIDER_QUOTA === "1") {
            stage = "member connection quota";
            const rejection = await alice.evaluate(async () => {
                window.extraConnections = [];
                for (let i = 0; i < 7; i++) {
                    const result = await new Promise((resolve) => {
                        const ws = new WebSocket(
                            "wss://" + location.host + "/api/remote.mux",
                        );
                        ws.onopen = () => {
                            window.extraConnections.push(ws);
                            resolve("open");
                        };
                        ws.onerror = () => resolve("denied");
                        setTimeout(() => resolve("timeout"), 10000);
                    });
                    if (result === "timeout") throw new Error("quota timeout");
                    if (result === "denied") break;
                }
                const response = await fetch("/", {
                    headers: { Accept: "text/event-stream" },
                    signal: AbortSignal.timeout(10000),
                });
                return {
                    status: response.status,
                    code: (await response.json()).error,
                };
            });
            assert.deepEqual(rejection, {
                status: 429,
                code: "member_connection_limit",
            });
            console.log(JSON.stringify(rejection));
        }
        stage = "operator exit";
        const receipt = await operator.evaluate(async () => {
            const response = await fetch(
                "/api/v1/ops/members/local-provider-alice/exit",
                {
                    method: "POST",
                    headers: {
                        "Content-Type": "application/json",
                        "Idempotency-Key": crypto.randomUUID(),
                    },
                    body: JSON.stringify({
                        reason: "local provider active connection acceptance",
                    }),
                },
            );
            return { status: response.status, body: await response.json() };
        });
        assert.equal(receipt.status, 202);
        assert.equal(receipt.body.memberState, "revoked");
        const effective = Date.parse(receipt.body.effectiveAt);
        stage = "disconnect and deny";
        revocation = await Promise.all(
            pages.map(async (page) => {
                await page.waitForFunction(() => window.closedAt, null, {
                    timeout: 30000,
                });
                const ms =
                    (await page.evaluate(() => window.closedAt)) - effective;
                assert.ok(ms >= 0 && ms <= 30000);
                assert.equal((await get(page, origin + "/")).status, 401);
                const reconnect = await page.evaluate(
                    () =>
                        new Promise((resolve) => {
                            const ws = new WebSocket(
                                "wss://" + location.host + "/api/remote.mux",
                            );
                            ws.onopen = () => {
                                ws.close();
                                resolve("opened");
                            };
                            ws.onerror = () => resolve("denied");
                            setTimeout(() => resolve("timeout"), 10000);
                        }),
                );
                assert.equal(reconnect, "denied");
                return { ms, reconnect };
            }),
        );
    }
    console.log(
        JSON.stringify({
            revocation,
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
