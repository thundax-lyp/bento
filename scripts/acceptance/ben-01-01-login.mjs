import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { workspaceFixtureProxy } from "./fixtures/workspace-browser-proxy.mjs";

const [module, portal, issuer] = process.argv.slice(2);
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
const summaryPath = "/api/v1/workspaces/default";
const sessionCookie = "__Host-bento-session";
const workspaceFile = "original Workspace file\n";

async function signIn(page) {
    const login = page.waitForResponse(
        (res) => res.url() === portal + "/login",
    );
    const callback = page.waitForResponse((res) =>
        res.url().startsWith(portal + "/auth/callback?"),
    );
    const response = await page.goto(portal + "/");
    assert.equal(response.status(), 200);
    const [start, finish] = await Promise.all([login, callback]);
    assert.equal(start.status(), 303);
    assert.equal(finish.status(), 303);
    const startReplica = await start.headerValue("x-test-replica");
    const finishReplica = await finish.headerValue("x-test-replica");
    assert.match(startReplica, /^[01]$/);
    assert.match(finishReplica, /^[01]$/);
    assert.notEqual(finishReplica, startReplica);
    await page.getByRole("heading", { name: "默认 Workspace" }).waitFor();
    console.log(
        `Login replica ${startReplica}, callback replica ${finishReplica}`,
    );
}

async function session(page) {
    const cookies = await page.context().cookies(portal);
    const cookie = cookies.find(({ name }) => name === sessionCookie);
    assert.ok(cookie?.secure && cookie.httpOnly && cookie.sameSite === "Lax");
    return cookie;
}

async function openWorkspace(page, button) {
    await page.getByRole("button", { name: button, exact: true }).click();
    await page.getByRole("heading", { name: "Test Workspace" }).waitFor();
    const href = page.url();
    const fileResponse = page.waitForResponse(
        (res) => res.url() === new URL("login-fixture.txt", href).href,
    );
    await page.getByRole("link", { name: "Read test file" }).click();
    const file = await fileResponse;
    assert.equal(file.status(), 200);
    assert.equal(await file.text(), workspaceFile);
    return href;
}

try {
    async function newPage() {
        const context = await browser.newContext({ ignoreHTTPSErrors: true });
        await context.addCookies([
            { name: "test_subject", value: "admitted", url: issuer },
        ]);
        await context.route("**/favicon.ico", (route) => route.abort());
        const page = await context.newPage();
        page.setDefaultTimeout(10_000);
        return page;
    }

    const primary = await newPage();
    await signIn(primary);
    const original = await session(primary);
    assert.equal((await primary.reload()).status(), 200);
    assert.ok(
        (await session(primary)).value === original.value,
        "refresh must keep the session",
    );
    const workspace = await openWorkspace(primary, "打开 Workspace");
    const gatewayCookie = (await primary.context().cookies(workspace)).find(
        ({ name }) => name === "__Host-bento-env",
    );
    assert.ok(
        gatewayCookie?.value,
        "Workspace entry must issue a Gateway session",
    );

    const independent = await newPage();
    await signIn(independent);
    const independentSession = await session(independent);
    assert.ok(
        independentSession.value !== original.value,
        "independent login must have its own session",
    );
    assert.equal(await openWorkspace(independent, "进入 DSH"), workspace);

    const portalPage = await primary.context().newPage();
    portalPage.setDefaultTimeout(10_000);
    await portalPage.goto(portal + "/");
    const logout = portalPage.waitForResponse(
        (res) =>
            res.url() === portal + "/logout" &&
            res.request().method() === "POST",
    );
    const authorization = (url) =>
        url.origin === issuer && url.pathname === "/authorize";
    // Pause at the sign-in screen after logout so the fixture IdP does not
    // immediately sign the same browser back in from its own cookie.
    await primary
        .context()
        .addCookies([
            { name: "test_subject", value: "logout-pause", url: issuer },
        ]);
    await portalPage.getByRole("button", { name: "登出", exact: true }).click();
    assert.equal((await logout).status(), 303);
    await portalPage.waitForURL(authorization);
    assert.ok(
        !(await portalPage.context().cookies(portal)).some(
            ({ name }) => name === sessionCookie,
        ),
    );
    await primary
        .context()
        .addCookies([{ name: "test_subject", value: "admitted", url: issuer }]);

    const replicaStatuses = new Set();
    for (let i = 0; i < 2; i++) {
        const response = await primary.request.get(portal + summaryPath, {
            headers: { Cookie: `${original.name}=${original.value}` },
        });
        assert.equal(response.status(), 401);
        replicaStatuses.add(response.headers()["x-test-replica"]);
    }
    assert.deepEqual(replicaStatuses, new Set(["0", "1"]));

    assert.ok(
        (await primary.context().cookies(workspace)).some(
            ({ name, value }) =>
                name === gatewayCookie.name && value === gatewayCookie.value,
        ),
        "test must still present the original Gateway cookie",
    );
    const gatewayStatuses = new Set();
    for (let i = 0; i < 2; i++) {
        const { status, replica } = await primary.evaluate(async () => {
            const response = await fetch(location.href, { cache: "no-store" });
            return {
                status: response.status,
                replica: response.headers.get("x-test-replica"),
            };
        });
        assert.equal(status, 401);
        gatewayStatuses.add(replica);
    }
    assert.deepEqual(gatewayStatuses, new Set(["0", "1"]));

    const independentFile = await independent.reload();
    assert.equal(independentFile.status(), 200);
    assert.equal(await independentFile.text(), workspaceFile);
    assert.ok(
        (await session(independent)).value === independentSession.value,
        "independent session changed",
    );
    assert.equal(
        (await independent.request.get(portal + summaryPath)).status(),
        200,
    );
    console.log(
        "Portal and Gateway rejected the revoked session on both replicas. Independent session and file remained accessible.",
    );

    await signIn(portalPage);
    assert.ok(
        (await session(portalPage)).value !== original.value,
        "relogin must issue a fresh session",
    );
    assert.equal(await openWorkspace(portalPage, "进入 DSH"), workspace);
    console.log(
        "Refreshed and signed back into the original Workspace. Read the same on-disk test file.",
    );
} finally {
    proxy.close();
    await browser.close();
}
