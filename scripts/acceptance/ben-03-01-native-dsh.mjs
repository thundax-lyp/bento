import { verifyNativeFiles } from "./native-workspace-files.mjs";
import assert from 'node:assert/strict';
import { pathToFileURL } from 'node:url';

const [module, portal, issuer, prompt, reply] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: ['--no-proxy-server', `--host-resolver-rules=MAP *.native.localhost 127.0.0.1`],
});

try {
    const context = await browser.newContext({ ignoreHTTPSErrors: true, locale: 'en-US' });
    await context.addCookies([{ name: 'test_subject', value: 'admitted', url: issuer }]);
    const page = await context.newPage();
    page.setDefaultTimeout(30_000);
    const summary = async () => {
        const portalPage = await context.newPage();
        try {
            const response = await portalPage.goto(portal + '/api/v1/workspaces/default');
            assert.equal(response.status(), 200);
            return response.json();
        } finally {
            await portalPage.close();
        }
    };
    const appURL = (response) => new URL(response.url());
    const isApp = (response) => appURL(response).origin !== portal && appURL(response).hostname.endsWith('.native.localhost');

    async function openWorkspace() {
        const entry = page.waitForResponse((res) => isApp(res) && appURL(res).pathname === '/_bento/entry');
        const document = page.waitForResponse((res) => isApp(res) && res.request().resourceType() === 'document'
            && appURL(res).pathname === '/');
        await page.locator('#open').click();
        const [redeemed, root] = await Promise.all([entry, document]);
        assert.equal(redeemed.status(), 303);
        assert.equal(await redeemed.headerValue('location'), '/');
        assert.equal(root.status(), 200);
        assert.equal(appURL(root).search, '');
        assert.equal(appURL(root).origin, appURL(redeemed).origin);
        assert.equal(root.request().redirectedFrom().url(), redeemed.url());
        return root;
    }

    await page.goto(portal + '/');
    const before = await summary();
    assert.equal(before.environmentState, 'ready');

    const assets = [];
    page.on('response', (res) => {
        if (isApp(res) && ['script', 'stylesheet'].includes(res.request().resourceType())) {
            assets.push({ status: res.status(), type: res.request().resourceType(), origin: appURL(res).origin });
        }
    });
    const cdp = await context.newCDPSession(page);
    await cdp.send('Network.enable');
    await cdp.send('Network.setCacheDisabled', { cacheDisabled: true });
    const sockets = new Map();
    cdp.on('Network.webSocketCreated', ({ requestId, url }) => {
        if (new URL(url).pathname === '/api/remote.mux') sockets.set(requestId, { url, sent: 0, received: 0 });
    });
    cdp.on('Network.webSocketHandshakeResponseReceived', ({ requestId, response }) => {
        const socket = sockets.get(requestId);
        if (socket) {
            socket.status = response.status;
            socket.replica = Object.entries(response.headers).find(([key]) => key.toLowerCase() === 'x-test-replica')?.[1];
        }
    });
    cdp.on('Network.webSocketFrameSent', ({ requestId }) => {
        if (sockets.has(requestId)) sockets.get(requestId).sent++;
    });
    cdp.on('Network.webSocketFrameReceived', ({ requestId }) => {
        if (sockets.has(requestId)) sockets.get(requestId).received++;
    });

    const root = await openWorkspace();
    const origin = new URL(before.appUrl).origin;
    assert.equal(appURL(root).origin, origin);
    assert.equal(await root.headerValue('x-test-replica'), '0');

    await page.getByRole('button', { name: 'Continue', exact: true }).click();
    await page.getByText("Default workspace",{exact:true}).first().waitFor();
    await page.getByRole("button", {name: "Add workspace", exact:true}).click();
    const picker = page.getByRole("dialog",{name:"Select Workspace Directory"});
    await picker.getByRole("button",{name:"Edit path"}).click();
    const field = picker.getByRole("textbox",{name:"Edit path"});
    await field.fill("/workspace");
    await field.press("Enter");
    await picker.getByRole("button",{name:"Open", exact:true}).click();
    await picker.waitFor({state:"hidden"});
    const composer = page.locator('[data-composer-input][contenteditable="true"]').first();
    await composer.click();
    await composer.pressSequentially(prompt);
    const socket = [...sockets.values()].find((item) => item.status === 101);
    assert.ok(socket, 'native mux must upgrade');
    assert.equal(socket.replica, '1');
    assert.equal(socket.url.replace(/^wss:/, 'https:'), origin + '/api/remote.mux');
    const { sent, received } = socket;
    await page.locator('[aria-label="Send message"]').click();
    await page.locator('[data-chat-flow-kind=assistant-step]').filter({ hasText: reply }).first().waitFor();
    assert.ok(socket.sent > sent && socket.received > received, 'conversation must exchange native mux frames');
    for (const type of ['script', 'stylesheet']) {
        assert.ok(assets.some((asset) => asset.type === type && asset.status === 200), `expected a loaded ${type}`);
    }
    assert.ok(assets.every((asset) => asset.origin === origin && asset.status === 200));
    await verifyNativeFiles(page, origin);
    const after = await summary();
    assert.equal(after.workspaceId, before.workspaceId);
    assert.equal(after.appUrl, before.appUrl);
    console.log(JSON.stringify({ entry: 303, document: 200, documentReplica: 0, assets: assets.length,
        mux: socket.status, muxReplica: 1, sent: socket.sent - sent, received: socket.received - received,
        assistantReply: true, sameWorkspace: true }));
} catch (error) {
    // Browser errors may contain URLs with transient entry credentials.
    const location = error.stack?.match(/(ben-03-01-native-dsh|native-workspace-files)\.mjs:\d+:\d+/)?.[0];
    console.error(location, error.code ?? error.name, error.message.match(/net::ERR_[A-Z_]+/)?.[0]);
    process.exitCode = 1;
} finally {
    await browser.close();
}
