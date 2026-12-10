import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

const [module, portal, issuer, control, fault, spki] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: [
        "--no-proxy-server",
        `--ignore-certificate-errors-spki-list=${spki}`,
        `--host-resolver-rules=MAP *.env.test 127.0.0.1:${new URL(portal).port}`,
    ],
});
const summary = portal + "/api/v1/workspaces/default";
const operation = portal + "/api/v1/operations/";
const callbackURL = portal + "/auth/callback?";
const fileName = "login-fixture.txt";
const originalText = "original Workspace file\n";

function pathTaken(response, replica, ingress) {
    const headers = response.headers();
    assert.equal(headers["x-test-replica"], replica);
    assert.equal(headers["x-test-ingress"], ingress);
}

async function pageFor(subject) {
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    await context.addCookies([{ name: "test_subject", value: subject, url: issuer }]);
    await context.route("**/favicon.ico", (route) => route.abort());
    const page = await context.newPage();
    page.setDefaultTimeout(10_000);
    return page;
}

async function signIn(subject) {
    const page = await pageFor(subject);
    const response = await page.goto(portal);
    assert.equal(response.status(), 200);
    pathTaken(response, "0", "0");
    await page.getByRole("heading", { name: "默认 Workspace" }).waitFor();
    return page;
}

function open(page, key) {
    return page.request.post(summary + "/open", {
        headers: { Origin: portal, "Idempotency-Key": key },
        timeout: 15_000,
    });
}

async function boundFile(page, button) {
    await page.getByRole("button", { name: button, exact: true }).click();
    await page.getByRole("heading", { name: "Test Workspace" }).waitFor();
    const href = page.url();
    const fileURL = new URL(fileName, href).href;
    const response = page.waitForResponse((r) => r.url() === fileURL);
    await page.getByRole("link", { name: "Read test file" }).click();
    const file = await response;
    assert.equal(file.status(), 200);
    assert.equal(await file.text(), originalText);
    return { fileURL, file };
}

function session(cookies) {
    const cookie = cookies.find(({ name }) => name === "__Host-bento-session");
    assert.ok(cookie?.secure && cookie.httpOnly);
    return cookie.value;
}

try {
    const primary = await signIn("admitted");
    const originalSession = session(await primary.context().cookies(portal));
    const { fileURL, file } = await boundFile(primary, "打开 Workspace");
    pathTaken(file, "0", "0");
    const waiting = await signIn("waiting");

    // Start an OIDC attempt on the first Bento process, retaining the
    // authorization redirect and browser cookies until after the fault.
    const signingIn = await pageFor("admitted");
    const started = await signingIn.request.get(portal + "/login", { maxRedirects: 0 });
    assert.equal(started.status(), 303);
    pathTaken(started, "0", "0");
    const authorization = new URL(started.headers().location);
    assert.equal(authorization.origin, issuer);
    assert.equal(authorization.pathname, "/authorize");

    const key = "unacknowledged-initial-open";
    const interrupted = open(waiting, key).then(
        (response) => response.status(),
        () => "disconnected",
    );
    const injection = await fetch(control + "/fault", {
        method: "POST",
        signal: AbortSignal.timeout(12_000),
    });
    assert.equal(injection.status, 200, await injection.clone().text());
    const { operationId, at, pid } = await injection.json();
    assert.match(operationId, /^[a-f0-9-]{36}$/);
    const faultAt = Date.parse(at);
    assert.ok(pid > 0);
    console.log(`${fault}: SIGKILL pid=${pid} at ${at}, operation=${operationId}`);
    assert.ok([502, "disconnected"].includes(await interrupted));

    const ingress = fault === "ingress" ? "1" : "0";
    const healthy = await waiting.request.get(summary);
    assert.equal(healthy.status(), 200);
    pathTaken(healthy, "1", ingress);
    assert.equal((await healthy.json()).openOperationId, operationId);
    const entryAt = Date.now();
    const finishedLogin = signingIn.waitForResponse(
        (response) => response.url().startsWith(callbackURL),
    );
    const navigation = signingIn.goto(authorization.href);
    const finish = await finishedLogin;
    assert.equal(finish.status(), 303);
    pathTaken(finish, "1", ingress);
    assert.equal((await navigation).status(), 200);
    assert.notEqual(session(await signingIn.context().cookies(portal)), originalSession);

    // Reconnect the original browser with its existing Gateway and portal sessions.
    const recovered = await primary.reload();
    assert.equal(primary.url(), fileURL);
    assert.equal(recovered.status(), 200);
    pathTaken(recovered, "1", ingress);
    assert.equal(await recovered.text(), originalText);
    assert.equal(session(await primary.context().cookies(portal)), originalSession);
    const fileAt = Date.now();

    const pending = await waiting.request.get(operation + operationId);
    assert.equal(pending.status(), 200);
    pathTaken(pending, "1", ingress);
    assert.deepEqual(await pending.json(), { operationId, kind: "open", status: "pending_confirmation" });
    const replay = await open(waiting, key);
    assert.equal(replay.status(), 202);
    pathTaken(replay, "1", ingress);
    assert.equal((await replay.json()).operationId, operationId);
    assert.equal(replay.headers().location, new URL(operation + operationId).pathname);
    assert.equal((await fetch(control + "/ready", { method: "POST" })).status, 204);
    const done = await waiting.request.get(operation + operationId);
    assert.equal(done.status(), 200);
    pathTaken(done, "1", ingress);
    assert.deepEqual(await done.json(), { operationId, kind: "open", status: "succeeded" });
    const completedAt = Date.now();
    await waiting.reload();
    const waitingFile = await boundFile(waiting, "进入 DSH");
    pathTaken(waitingFile.file, "1", ingress);
    assert.notEqual(waitingFile.fileURL, fileURL);

    for (const [stage, time] of [["entry", entryAt], ["existing workspace", fileAt], ["operation", completedAt]]) {
        assert.ok(time >= faultAt);
        console.log(`${fault}: ${stage} recovered at ${new Date(time).toISOString()} (+${time - faultAt} ms)`);
    }
} finally {
    await browser.close();
}
