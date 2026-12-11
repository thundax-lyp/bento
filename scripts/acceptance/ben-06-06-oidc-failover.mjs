import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

const [module, portal, issuer, control] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: ["--no-proxy-server"],
});
const summary = portal + "/api/v1/workspaces/default";
const sessionName = "__Host-bento-session";

async function newPage(subject) {
    // The isolated HTTPS portal uses the standard Go test certificate.
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    await context.addCookies([
        { name: "test_subject", value: subject, url: issuer },
    ]);
    // The Provider records allocation and binding. The synthetic app host
    // has no DSH server in this identity acceptance.
    await context.route("https://*.env.test/**", (route) => route.abort());
    const page = await context.newPage();
    page.setDefaultTimeout(10_000);
    page.setDefaultNavigationTimeout(10_000);
    return page;
}

async function login(page, instance, callbackStatus, message) {
    const [start, authorize, callback, landing] = await Promise.all([
        page.waitForResponse((res) => res.url() === portal + "/login"),
        page.waitForResponse((res) =>
            res.url().startsWith(issuer + "/authorize?"),
        ),
        page.waitForResponse((res) =>
            res.url().startsWith(portal + "/auth/callback?"),
        ),
        page.goto(portal + "/"),
    ]);
    assert.equal(start.status(), 303);
    assert.equal(authorize.status(), 303);
    assert.equal(await authorize.headerValue("x-test-oidc-instance"), instance);
    assert.equal(callback.status(), callbackStatus);
    assert.equal(landing.status(), message ? callbackStatus : 200);
    if (message) {
        assert.ok((await landing.text()).includes(message));
        assert.equal(await session(page), undefined);
        assert.equal((await page.request.get(summary)).status(), 401);
        assert.equal(
            (
                await page.request.post(summary + "/open", {
                    headers: {
                        Origin: portal,
                        "Idempotency-Key": "denied-fixture",
                    },
                })
            ).status(),
            401,
        );
    } else {
        await page.getByRole("heading", { name: "默认 Workspace" }).waitFor();
        assert.ok(await session(page), "successful login must issue a session");
    }
    console.log(
        `OIDC ${instance} authorize 303, Bento callback ${callbackStatus}`,
    );
}

async function session(page) {
    return (await page.context().cookies(portal)).find(
        ({ name }) => name === sessionName,
    )?.value;
}

async function workspaceEntry(page, button) {
    const match = portal + "/api/v1/workspaces/*/access";
    let payload;
    // Read the actual access response before Chromium follows the app link.
    const capture = async (route) => {
        const response = await route.fetch({ maxRedirects: 0 });
        if (response.ok()) payload = await response.json();
        await route.fulfill({ response });
    };
    await page.route(match, capture);
    try {
        const [response] = await Promise.all([
            page.waitForResponse(
                (res) =>
                    res.url().startsWith(portal + "/api/v1/workspaces/") &&
                    new URL(res.url()).pathname.endsWith("/access") &&
                    res.request().method() === "POST",
            ),
            page.getByRole("button", { name: button, exact: true }).click(),
        ]);
        assert.equal(response.status(), 200);
    } finally {
        await page.unroute(match, capture);
    }
    const entry = new URL(payload.entryUrl);
    assert.equal(entry.protocol, "https:");
    assert.equal(entry.pathname, "/_bento/entry");
    assert.ok(entry.searchParams.get("ticket"));
    return entry.hostname;
}

async function state() {
    const response = await fetch(control + "/state");
    assert.equal(response.status, 200);
    return response.json();
}

try {
    const holder = await newPage("admitted");
    await login(holder, "A", 303);
    const originalSession = await session(holder);
    const appHost = await workspaceEntry(holder, "打开 Workspace");
    const original = await state();
    assert.equal(original.sessions, 1);
    assert.equal(original.allocations, 1);
    assert.equal(original.bindings.length, 1);
    const [binding] = original.bindings;
    assert.deepEqual(original.admissions, [
        { issuer, subject: "admitted", member: binding.member_id },
    ]);
    assert.equal(appHost, binding.workspace_id + ".env.test");
    for (const key of [
        "member_id",
        "workspace_id",
        "allocation_key",
        "volume",
        "instance",
        "version",
    ]) {
        assert.ok(binding[key], `original binding has no ${key}`);
    }

    const retry = await newPage("admitted");
    assert.equal(
        (await fetch(control + "/arm", { method: "POST" })).status,
        204,
    );
    await login(
        retry,
        "A",
        503,
        "Identity service unavailable. Start a new login and try again.",
    );
    assert.deepEqual(await state(), original);

    // A is already dead and the test router still points at A.
    assert.equal((await holder.request.get(summary)).status(), 200);
    assert.equal((await holder.goto(portal + "/")).status(), 200);
    assert.equal(await workspaceEntry(holder, "进入 DSH"), appHost);
    assert.equal(await session(holder), originalSession);
    console.log(
        "Existing portal session retained Workspace access before rerouting",
    );

    const routed = await fetch(control + "/switch", { method: "POST" });
    assert.equal(routed.status, 200);
    const faultAt = await routed.json();
    await login(retry, "B", 303);
    const observed = Date.now() - faultAt;
    assert.ok(observed >= 0);
    assert.notEqual(await session(retry), originalSession);
    assert.equal(await workspaceEntry(retry, "进入 DSH"), appHost);
    const recovered = { ...original, sessions: 2 };
    assert.deepEqual(await state(), recovered);
    console.log(
        `Fault to browser login on B: ${observed} ms (includes explicit test routing and browser checks)`,
    );

    const uninvited = await newPage("uninvited");
    await login(uninvited, "B", 403, "Member access required");
    assert.deepEqual(await state(), recovered);
    console.log(
        "PostgreSQL and Provider: original binding, two admitted sessions, one allocation, no write from denied login",
    );
} finally {
    await browser.close();
}
