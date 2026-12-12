import { execFile } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';
import { promisify } from 'node:util';

import { fixtureBrowser } from './ben-a03-fixture.mjs';
import { runDispositionExit, runOperationsExit } from './ben-a03-exit.mjs';
import { runRejoin } from './ben-09-05-rejoin.mjs';
import { runLifecycle } from './ben-a02-lifecycle.mjs';

const execute = promisify(execFile);
const bindingKeys = ['workspaceId', 'pvcUid', 'pvUid', 'instanceId'];
const usage = `Usage: node scripts/acceptance/ben-a01.mjs <config.json> <new-evidence.json>

For BEN-A01, set bindingCommand to the read-only observer command array.
It receives the Workspace ID as its final argument and emits JSON with
workspaceId, pvcUid, pvUid and instanceId. Set isolated to true for an
isolated deployment so its evidence is labeled separately from the target.

Add --native-dsh before the paths for BEN-03-01 with the fixed Messages fixture.
Set isolated to true and use two dedicated admitted accounts.

Add --lifecycle before the paths to exercise BEN-A02 using only Alice.
Set lifecycle.pdf and lifecycle.bindingCommand in the same config. The command
receives the Workspace ID as its final argument and emits JSON with workspaceId,
pvcUid, pvUid and instanceId from the active binding. Use a dedicated test Workspace.
An optional lifecycle.fenceCommand receives Workspace ID, close operation ID,
old instance ID, PVC UID and PV UID after close succeeds and before reopen.
The ben-a02-kubernetes.mjs observer provides both commands with a read-only
Kubernetes identity. See ben-a02-kubernetes.example.json.
By default both closures are exercised. Set lifecycle.kinds to ["stop"] or
["release"] to reproduce one path on its own dedicated Workspace.
Use --normal-path for BEN-A02 HTTPS acceptance with both closures, independent
Kubernetes binding and fence evidence, and a second admitted account.
Use --release-reopen for BEN-04-04 via the portal release button.
Use --stop-reopen for BEN-04-01 and BEN-05-01 via the portal stop button.
Use --browser-reuse for both members to upload, stop, reopen, and locate PDFs.
Also set lifecycle.neighborPdf to a PDF distinct from lifecycle.pdf.

Use --operations-exit with ben-a03-exit.example.json to run BEN-09-03.

Copy ben-a01.example.json outside the repository and set the target origins,
Playwright module, IdP selectors and account environment-variable names.
Use two admitted test accounts and one valid IdP account without Bento admission.
Portal and environment origins must share an HTTPS site for the DSH session cookie.
Use a fresh Bob Workspace or supply bobOperationPath for an owned operation.
Set chromiumPath only when using an external Chromium executable.
Set dsh.continueSelector only when the DSH preview dialog may be shown.
Set dsh.workspaceSelector when DSH requires selecting its default Workspace
before composing the first message.
Set dsh.sendSelector to use the native send control instead of Enter.
The evidence file contains check outcomes and status codes. Keep credentials,
browser traces and target infrastructure records outside the repository.
`;
if (process.argv[2] === '--help') {
    process.stdout.write(usage);
    process.exit(0);
}
const nativeDSH = process.argv[2] === '--native-dsh';
const browserReuse = process.argv[2] === '--browser-reuse';
const portalCloseKinds = new Map([['--stop-reopen', 'stop'], ['--release-reopen', 'release']]);
const portalCloseKind = portalCloseKinds.get(process.argv[2]);
const normalPath = Boolean(portalCloseKind) || browserReuse || process.argv[2] === '--normal-path';
const lifecycle = normalPath || process.argv[2] === '--lifecycle';
const operationsExit = process.argv[2] === '--operations-exit';
const [configPath, evidencePath] = process.argv.slice(lifecycle || operationsExit || nativeDSH ? 3 : 2);
if (!configPath || !evidencePath) {
    process.stderr.write(usage);
    process.exit(2);
}

const evidence = { scenario: operationsExit ? 'BEN-A03 / BEN-09-03' : lifecycle ? 'BEN-A02' : nativeDSH ? 'BEN-03-01' : 'BEN-A01', startedAt: new Date().toISOString(), result: 'failed', checks: [] };
if (normalPath) evidence.profile = portalCloseKind ? portalCloseKind + '-reopen' : browserReuse ? 'browser-reuse' : 'normal-path';
let browser, fixture, reserved, stage = 'configuration';

function check(condition, message) {
    if (!condition) {
        const error = new Error(message);
        error.acceptanceMessage = message;
        throw error;
    }
}

function origin(value) {
    const url = new URL(value);
    check(url.protocol === 'https:' && url.href === url.origin + '/', 'Expected an HTTPS origin');
    return url.origin;
}

function status(actual, expected) {
    check(expected.includes(actual), `HTTP ${actual}, expected ${expected.join('/')}`);
}

async function step(name, run) {
    stage = name;
    const started = Date.now();
    const detail = await run();
    evidence.checks.push({ name, result: 'passed', elapsedMs: Date.now() - started, ...detail });
    process.stdout.write(`PASS ${name}\n`);
    return detail;
}

function matches(response, targetOrigin, path, method) {
    const url = new URL(response.url());
    return url.origin === targetOrigin && url.pathname === path && response.request().method() === method;
}

function muxOrigin(value) {
    return new URL(value.replace(/^wss:/, 'https:')).origin;
}

async function observeMux(page) {
    const cdp = await page.context().newCDPSession(page);
    const sockets = new Map();
    await cdp.send('Network.enable');
    cdp.on('Network.webSocketCreated', ({ requestId, url }) => {
        if (new URL(url).pathname === '/api/remote.mux') sockets.set(requestId, { origin: muxOrigin(url), frames: 0 });
    });
    cdp.on('Network.webSocketWillSendHandshakeRequest', ({ requestId }) => {
        if (sockets.has(requestId)) sockets.get(requestId).sent = true;
    });
    cdp.on('Network.webSocketHandshakeResponseReceived', ({ requestId, response }) => {
        if (sockets.has(requestId)) sockets.get(requestId).status = response.status;
    });
    cdp.on('Network.webSocketFrameSent', ({ requestId }) => {
        const socket = sockets.get(requestId);
        if (socket) socket.framesSent = (socket.framesSent ?? 0) + 1;
    });
    cdp.on('Network.webSocketFrameReceived', ({ requestId }) => {
        if (sockets.has(requestId)) sockets.get(requestId).frames += 1;
    });
    cdp.on('Network.webSocketFrameError', ({ requestId, errorMessage }) => {
        const code = /unexpected response code: (\d{3})/i.exec(errorMessage);
        if (code && sockets.has(requestId)) sockets.get(requestId).status ??= Number(code[1]);
    });
    cdp.on('Network.webSocketClosed', ({ requestId }) => {
        const socket = sockets.get(requestId);
        if (socket) {
            socket.closed = true;
            socket.closedAt = performance.now();
        }
    });
    return sockets;
}

async function until(condition, timeoutMs, message) {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        const result = condition();
        if (result) return result;
        await delay(50);
    }
    check(false, message);
}

async function observeBinding(command, workspaceId, timeout) {
    const [file, ...args] = command;
    const { stdout } = await execute(file, [...args, workspaceId], { timeout, maxBuffer: 8192 });
    const observed = JSON.parse(stdout);
    check(observed?.workspaceId === workspaceId, 'Observer returned a different Workspace');
    for (const key of bindingKeys) {
        check(typeof observed[key] === 'string' && /^[A-Za-z0-9_-]{1,128}$/.test(observed[key]), 'Invalid binding ' + key);
    }
    return Object.fromEntries(bindingKeys.map(key => [key, observed[key]]));
}

try {
    // Reserve the destination before interacting with the target. Never overwrite evidence.
    await writeFile(evidencePath, JSON.stringify(evidence), { flag: 'wx', mode: 0o600 });
    reserved = true;
    const config = JSON.parse(await readFile(configPath, 'utf8'));
    if (operationsExit && config.operationsExit?.rejoin) evidence.scenario = 'BEN-09-05';
    if (operationsExit && config.operationsExit?.destruction === true) {
        check(!config.operationsExit.dispositionAudit, 'Select one BEN-A03/BEN-A04 acceptance path');
        evidence.scenario = 'BEN-A03 / BEN-10-01';
    }
    check(config.isolated === undefined || typeof config.isolated === 'boolean', 'Invalid isolated flag');
    if (operationsExit && config.operationsExit?.dispositionAudit) evidence.scenario = 'BEN-A04 / BEN-07-01';
    if (operationsExit && config.operationsExit?.retrieval) evidence.scenario = 'BEN-A03 / BEN-09-06';
    if (operationsExit && config.operationsExit?.retrieval && config.operationsExit?.destruction) {
        evidence.scenario = 'BEN-A03 / BEN-09-06 / BEN-10-01';
        evidence.profile = 'retrieval-then-destruction';
    }
    evidence.mode = config.localFixture === true ? 'local-fixture' : config.isolated ? 'isolated' : 'target';
    if (nativeDSH) check(config.isolated === true && config.localFixture !== true,
        'Native DSH profile requires an isolated HTTPS deployment');
    if (normalPath) {
        check(Object.hasOwn(config, 'isolated') && config.localFixture !== true,
            'Normal path requires explicit isolated or target HTTPS configuration');
        check(config.lifecycle?.kinds === undefined, 'Use the selected profile’s closure selection');
        for (const name of ['bindingCommand', 'fenceCommand']) {
            const command = config.lifecycle?.[name];
            check(Array.isArray(command) && command.length && command.every(arg => typeof arg === 'string' && arg),
                'Normal path requires lifecycle.' + name);
        }
    }
    const portal = origin(config.portalOrigin);
    const fixtureSubjects = operationsExit && config.localFixture === true ? config.fixtureSubjects : undefined;
    const idp = fixtureSubjects ? new URL(config.idpOrigin).origin : origin(config.idpOrigin);
    const timeout = config.timeoutMs ?? 120_000;
    check(Number.isSafeInteger(timeout) && timeout > 0, 'Invalid timeoutMs');
    check(lifecycle || (Array.isArray(config.bindingCommand) && config.bindingCommand.length > 0 &&
        config.bindingCommand.every(arg => typeof arg === 'string' && arg)), 'Configure a read-only bindingCommand');
    check(lifecycle || operationsExit || typeof config.dsh?.assistant === 'string' && config.dsh.assistant.length > 0,
        'Configure a selector scoped to DSH assistant messages');
    check(typeof config.environmentSuffix === 'string' && config.environmentSuffix.startsWith('.'),
        'Configure an environment DNS suffix beginning with a dot');
    const loginSteps = fixtureSubjects ? [] : config.loginSteps;
    check(fixtureSubjects || (Array.isArray(loginSteps) && loginSteps.length > 0), 'Configure IdP login steps');
    const operationPattern = /^\/api\/v1\/operations\/[A-Za-z0-9_-]+$/;
    const httpsOptions = { ignoreHTTPSErrors: config.localFixture === true };
    if (config.localFixture === true && !fixtureSubjects) {
        check([portal, idp].every(value => {
            const host = new URL(value).hostname;
            return host === 'localhost' || host === '127.0.0.1' || host.endsWith('.localhost');
        }) && config.environmentSuffix.endsWith('.localhost'), 'Fixture TLS exception requires localhost origins');
    }
    const { chromium } = await import(pathToFileURL(resolve(config.playwrightModule)).href);
    if (fixtureSubjects) fixture = await fixtureBrowser(config, portal, idp, check);
    const loopbackProxy = process.env.BENTO_A03_BROWSER_PROXY;
    if (loopbackProxy) {
        check(operationsExit && config.isolated === true && !fixture &&
            /^http:\/\/127\.0\.0\.1:[1-9][0-9]{0,4}$/.test(loopbackProxy),
        'An explicit browser proxy requires an isolated operations exit run and a loopback HTTP proxy');
    }
    browser = await chromium.launch({
        executablePath: config.chromiumPath, headless: config.headless ?? true,
        proxy: loopbackProxy ? { server: loopbackProxy } : fixture?.proxy,
    });
    const route = {
        summary: '/api/v1/workspaces/default',
        open: '/api/v1/workspaces/default/open',
        access: id => `/api/v1/workspaces/${encodeURIComponent(id)}/access`,
    };

    function environment(value) {
        const url = new URL(value);
        check(url.protocol === 'https:' && !url.username && !url.password &&
            url.hostname.endsWith(config.environmentSuffix) && url.origin !== portal,
            'Unexpected environment origin');
        return url;
    }

    async function login(label, admitted) {
        const context = await browser.newContext({ ...httpsOptions, locale: config.locale ?? 'en-US' });
        if (fixtureSubjects) {
            const subject = fixtureSubjects[label];
            check(typeof subject === 'string' && subject, 'Missing signed fixture subject');
            await context.addCookies([{ name: 'test_subject', value: subject, url: idp }]);
        }
        const page = await context.newPage();
        page.setDefaultTimeout(timeout);
        page.setDefaultNavigationTimeout(timeout);
        const callback = page.waitForResponse(response => matches(response, portal, '/auth/callback', 'GET'));
        callback.catch(() => {});
        await page.goto(portal + '/login');
        for (const { selector, field } of loginSteps) {
            const control = page.locator(selector);
            await control.waitFor();
            check(new URL(page.url()).origin === idp, 'Login form is outside the configured identity provider');
            if (field) {
                const value = process.env[config.accounts[label]?.[field]];
                check(value, 'Missing account environment variable');
                // Evaluate the origin again with the element to guard against navigation.
                await control.evaluate((element, expected) => {
                    if (element.ownerDocument.location.origin !== expected) throw new Error('Unexpected IdP');
                }, idp);
                await control.fill(value);
            } else {
                await control.click();
            }
        }
        const callbackStatus = (await callback).status();
        status(callbackStatus, admitted ? [302, 303] : [403]);
        if (admitted) {
            await page.waitForURL(value => value.origin === portal && value.pathname === '/');
        } else {
            status((await context.request.get(portal + route.summary, { maxRedirects: 0 })).status(), [401, 403]);
            status((await context.request.post(portal + route.open, {
                headers: { Origin: portal, 'Idempotency-Key': randomUUID() }, maxRedirects: 0,
            })).status(), [401, 403]);
        }
        return { context, page, callbackStatus };
    }

    async function ownerSummary(context) {
        if (!nativeDSH) {
            const response = await context.request.get(portal + route.summary, { maxRedirects: 0 });
            status(response.status(), [200]);
            return response.json();
        }
        // Use the browser's HTTPS trust and DNS routing for the isolated deployment.
        const tab = await context.newPage();
        try {
            const response = await tab.goto(portal + route.summary, { timeout });
            status(response.status(), [200]);
            check(response.url() === portal + route.summary, 'Owner summary redirected');
            return await response.json();
        } finally {
            await tab.close();
        }
    }

    async function openWorkspace(account, requireOpen = false) {
        const { context, page } = account;
        const sockets = await observeMux(page);
        const documents = new Map();
        const assets = [];
        if (nativeDSH) {
            page.on('response', response => {
                const url = new URL(response.url());
                if (!url.hostname.endsWith(config.environmentSuffix) || url.origin === portal) return;
                const type = response.request().resourceType();
                if (type === 'document' && url.pathname === '/' && !url.search) {
                    documents.set(url.origin, response);
                }
                if (type === 'script' || type === 'stylesheet') {
                    assets.push({ origin: url.origin, type, status: response.status() });
                }
            });
        }
        let operationPath;
        page.on('response', response => {
            if (matches(response, portal, route.open, 'POST') && response.status() === 202) {
                operationPath = response.headers().location;
            }
        });
        const issued = page.waitForResponse(response => {
            const url = new URL(response.url());
            return url.origin === portal && /^\/api\/v1\/workspaces\/[^/]+\/access$/.test(url.pathname)
                && response.request().method() === 'POST';
        });
        const redeemed = page.waitForResponse(response => {
            const url = new URL(response.url());
            return url.pathname === '/_bento/entry' && response.request().isNavigationRequest()
                && response.request().method() === 'GET';
        });
        issued.catch(() => {});
        redeemed.catch(() => {});
        const opened = requireOpen ? page.waitForResponse(response => matches(response, portal, route.open, 'POST')) : null;
        opened?.catch(() => {});
        await page.locator(config.openSelector ?? '#open').click();
        if (opened) status((await opened).status(), [200, 202]);
        status((await issued).status(), [200]);
        const exchange = await redeemed;
        status(exchange.status(), [303]);
        const entry = environment(exchange.url());
        check(entry.searchParams.has('ticket'), 'Expected one-time entry');
        await page.waitForURL(value => value.origin === entry.origin && value.pathname === '/' && !value.search);
        const workspace = await ownerSummary(context);
        check(workspace.environmentState === 'ready' && typeof workspace.workspaceId === 'string' &&
            workspace.workspaceId && environment(workspace.appUrl).origin === entry.origin, 'Invalid ready Workspace summary');
        const activeSocket = previous => until(
            () => [...sockets.values()].find(item =>
                item !== previous && item.origin === entry.origin && item.status === 101 && !item.closed),
            timeout, 'Native DSH WebSocket did not open',
        );
        const socket = await activeSocket();
        let http;
        if (nativeDSH) {
            const document = documents.get(entry.origin);
            check(document?.request().redirectedFrom()?.url() === exchange.url(), 'Native root did not follow entry exchange');
            status(document.status(), [200]);
            check(await exchange.headerValue('location') === '/', 'Entry exchange did not redirect to the native root');
            const nativeAssets = assets.filter(asset => asset.origin === entry.origin);
            for (const type of ['script', 'stylesheet']) {
                check(nativeAssets.some(asset => asset.type === type && asset.status === 200), 'Missing loaded native ' + type);
            }
            http = { access: 200, exchange: exchange.status(), document: document.status(), assets: nativeAssets.length };
        }
        return { workspaceId: workspace.workspaceId, operationPath, entry, socket, activeSocket, http };
    }

    async function deniedSocket(page, target) {
        const observed = await observeMux(page);
        // The denied document has the target's own origin. Chromium supplies that
        // origin for the WebSocket without importing any of the owner's cookies.
        const outcome = await page.evaluate(url => new Promise(resolveResult => {
            const ws = new WebSocket(url);
            ws.onopen = () => { ws.close(); resolveResult('opened'); };
            ws.onerror = () => resolveResult('rejected');
            setTimeout(() => { ws.close(); resolveResult('timeout'); }, 10_000);
        }), target.replace('https:', 'wss:') + '/api/remote.mux');
        check(outcome === 'rejected', 'Unauthorized WebSocket was not rejected');
        const socket = [...observed.values()].find(item => item.origin === target);
        check(socket?.sent, 'Chromium did not attempt the unauthorized handshake');
        // Chromium may omit the rejected handshake status from CDP.
        if (socket?.status !== undefined) status(socket.status, [401, 403, 404]);
        return { outcome, ...(socket.status === undefined ? {} : { status: socket.status }) };
    }

    async function runA01() {
        let alice, bob, a, b;
        let aliceBinding, bobBinding;
        if (!nativeDSH) {
            await step('unadmitted account cannot enter or open', async () => {
                const denied = await login('unadmitted', false);
                await denied.context.close();
                return { callbackStatus: denied.callbackStatus };
            });
        }
        await step('two browser accounts open separate ready Workspaces', async () => {
            alice = await login('alice', true);
            bob = await login('bob', true);
            [a, b] = await Promise.all([openWorkspace(alice), openWorkspace(bob)]);
            check(a.workspaceId !== b.workspaceId && a.entry.origin !== b.entry.origin, 'Accounts share a Workspace or environment');
            return { aliceMux: a.socket.status, bobMux: b.socket.status, ...(nativeDSH && { aliceHTTP: a.http, bobHTTP: b.http }) };
        });
        if (nativeDSH) {
            await step('two owners reopen already-ready native DSH from the portal', async () => {
                async function reopen(account, original) {
                    await account.page.close();
                    account.page = await account.context.newPage();
                    account.page.setDefaultTimeout(timeout);
                    account.page.setDefaultNavigationTimeout(timeout);
                    await account.page.goto(portal + '/');
                    const summary = await ownerSummary(account.context);
                    check(summary.environmentState === 'ready' && summary.workspaceId === original.workspaceId,
                        'Owner Workspace is not already ready');
                    const reopened = await openWorkspace(account);
                    check(reopened.workspaceId === original.workspaceId && reopened.entry.origin === original.entry.origin,
                        'Ready Workspace entry changed the owner binding');
                    return reopened;
                }
                [a, b] = await Promise.all([reopen(alice, a), reopen(bob, b)]);
                return { aliceMux: a.socket.status, bobMux: b.socket.status, aliceHTTP: a.http, bobHTTP: b.http };
            });
        }
        await step('two Workspaces have separate live PVCs, PVs and instances', async () => {
            [aliceBinding, bobBinding] = await Promise.all([a, b].map(({ workspaceId }) =>
                observeBinding(config.bindingCommand, workspaceId, timeout)));
            check(bindingKeys.every(key => aliceBinding[key] !== bobBinding[key]), 'Accounts share a Workspace, volume or instance');
            return { alice: aliceBinding, bob: bobBinding };
        });
        async function converse(page, socket) {
            await page.bringToFront();
            if (config.dsh.continueSelector) {
                const preview = page.locator(config.dsh.continueSelector);
                try {
                    await preview.click({ timeout: Math.min(timeout, 5_000) });
                } catch (error) {
                    if (error.name !== 'TimeoutError' || await preview.isVisible()) throw error;
                }
            }
            const marker = `BENTO_A01_${randomUUID()}`;
            const composer = page.locator(config.dsh.composer ?? '[data-composer-input][contenteditable="true"]').first();
            if (config.dsh.workspaceSelector && !await composer.isVisible()) {
                await page.locator(config.dsh.workspaceSelector).first().click();
            }
            await composer.click();
            await composer.pressSequentially(`Reply with exactly this plain text and no other text: ${marker}`);
            const receivedBefore = socket.frames;
            const sentBefore = socket.framesSent ?? 0;
            if (config.dsh.sendSelector) {
                await page.locator(config.dsh.sendSelector).click();
            } else {
                await composer.press('Enter');
            }
            const reply = nativeDSH ? new RegExp(`^\\s*Fixture reply ${marker} is complete\\.\\s*$`) : marker;
            await page.locator(config.dsh.assistant).filter({ hasText: reply }).first().waitFor();
            if (nativeDSH) {
                await page.getByRole('button', { name: 'Stop generating', exact: true }).waitFor({ state: 'hidden' });
                const received = socket.frames - receivedBefore;
                const sent = (socket.framesSent ?? 0) - sentBefore;
                check(sent > 0 && received > 0 && !socket.closed, 'Conversation did not exchange frames on the upgraded socket');
                return { sent, received, completeAssistantReply: true };
            }
            check(socket.frames > 0 && !socket.closed, 'Native WebSocket did not carry traffic');
        }
        for (const [label, page, socket] of [['Alice', alice.page, a.socket], ['Bob', bob.page, b.socket]]) {
            await step(label + ' native DSH conversation returns assistant output', async () => {
                return await converse(page, socket) ?? { muxFrames: socket.frames };
            });
        }
        if (nativeDSH) {
            await step('conversation preserves each authenticated Workspace binding', async () => {
                for (const [account, opened, before] of [[alice, a, aliceBinding], [bob, b, bobBinding]]) {
                    const summary = await ownerSummary(account.context);
                    check(summary.workspaceId === opened.workspaceId && summary.environmentState === 'ready' &&
                        environment(summary.appUrl).origin === opened.entry.origin, 'Conversation changed the member Workspace');
                    const after = await observeBinding(config.bindingCommand, summary.workspaceId, timeout);
                    check(bindingKeys.every(key => after[key] === before[key]), 'Conversation changed the runtime binding');
                }
                return { bindingsUnchanged: true };
            });
            return;
        }
        await step('cross-account access, operation, replay and WebSocket are rejected', async () => {
            const request = alice.context.request;
            const cross = await request.post(portal + route.access(b.workspaceId), {
                headers: { Origin: portal }, maxRedirects: 0,
            });
            status(cross.status(), [403, 404]);
            const unknown = await request.post(portal + route.access('missing-' + randomUUID()), {
                headers: { Origin: portal }, maxRedirects: 0,
            });
            check(cross.status() === unknown.status() && await cross.text() === await unknown.text(),
                'Cross-account access exposes an existence distinction');
            const location = b.operationPath ?? config.bobOperationPath;
            check(typeof location === 'string' && operationPattern.test(location), 'Provide Bob operation path when already ready');
            status((await bob.context.request.get(portal + location, { maxRedirects: 0 })).status(), [200]);
            const foreignOperation = await request.get(portal + location, { maxRedirects: 0 });
            const missingOperation = await request.get(portal + '/api/v1/operations/missing-' + randomUUID(), { maxRedirects: 0 });
            status(foreignOperation.status(), [403, 404]);
            check(foreignOperation.status() === missingOperation.status() && await foreignOperation.text() === await missingOperation.text(),
                'Cross-account operation exposes an existence distinction');
            status((await request.get(b.entry.href, { maxRedirects: 0 })).status(), [404]);
            const deniedPage = await alice.context.newPage();
            const deniedResponse = await deniedPage.goto(b.entry.origin + '/', { timeout });
            status(deniedResponse.status(), [401, 403, 404]);
            const websocket = await deniedSocket(deniedPage, b.entry.origin);
            await deniedPage.close();
            return { accessStatus: cross.status(), operationStatus: foreignOperation.status(), websocket };
        });
        await step('logout revokes old credentials and closes only that account connection', async () => {
            const portalPage = await alice.context.newPage();
            await portalPage.goto(portal + '/', { timeout });
            const portalCookies = await alice.context.cookies(portal);
            const previousCookie = portalCookies.map(({ name, value }) => name + '=' + value).join('; ');
            check(previousCookie, 'Portal Cookie missing before logout');
            const pendingStarted = Date.now();
            const entryResponse = await alice.context.request.post(portal + route.access(a.workspaceId), {
                headers: { Origin: portal }, maxRedirects: 0,
            });
            status(entryResponse.status(), [200]);
            const pending = environment((await entryResponse.json()).entryUrl);
            check(pending.origin === a.entry.origin && pending.pathname === '/_bento/entry'
                && pending.searchParams.has('ticket'), 'Pending entry changed origin or path');
            check(!a.socket.closed && !b.socket.closed, 'Expected active browser connections before logout');
            const observed = portalPage.waitForResponse(response => matches(response, portal, '/logout', 'POST'), { timeout });
            observed.catch(() => {});
            const logoutStarted = performance.now();
            await portalPage.locator('form[action="/logout"] button').click();
            const logoutStatus = (await observed).status();
            status(logoutStatus, [303]);
            const request = alice.context.request;
            const oldSessionStatus = (await request.get(portal + route.summary, {
                headers: { Cookie: previousCookie }, maxRedirects: 0,
            })).status();
            status(oldSessionStatus, [401, 403]);
            const pendingEntryStatus = (await request.get(pending.href, { maxRedirects: 0, timeout: 10_000 })).status();
            status(pendingEntryStatus, [404]);
            check(Date.now() - pendingStarted < 45_000, 'Pending entry denial could be due to expiry');
            await until(() => a.socket.closed, Math.min(timeout, 30_000), 'Logout did not close the active DSH WebSocket');
            const disconnectMs = Math.ceil(a.socket.closedAt - logoutStarted);
            check(disconnectMs <= 30_000, 'Logout took more than 30 seconds to disconnect DSH');
            const aliceDshStatus = (await request.get(a.entry.origin + '/', { maxRedirects: 0 })).status();
            const bobDshStatus = (await bob.context.request.get(b.entry.origin + '/', { maxRedirects: 0 })).status();
            status(aliceDshStatus, [401, 403, 404]);
            status(bobDshStatus, [200]);
            check(!b.socket.closed, 'Logout also closed the other account WebSocket');
            return { logoutStatus, oldSessionStatus, pendingEntryStatus, disconnectMs, aliceDshStatus, bobDshStatus };
        });
        await step('fresh login reuses the same Workspace and DSH environment', async () => {
            const repeated = await login('alice', true);
            const restored = await openWorkspace(repeated);
            check(restored.workspaceId === a.workspaceId && restored.entry.origin === a.entry.origin,
                'Re-login changed the ready Workspace or environment');
            const [repeatedBinding, retainedBinding] = await Promise.all([restored, b].map(({ workspaceId }) =>
                observeBinding(config.bindingCommand, workspaceId, timeout)));
            check(bindingKeys.every(key => repeatedBinding[key] === aliceBinding[key] && retainedBinding[key] === bobBinding[key]),
                'Re-login changed a Workspace, volume or instance binding');
            return { alice: repeatedBinding, bob: retainedBinding, muxStatus: restored.socket.status };
        });
    }

    if (operationsExit) {
        let runExit = runOperationsExit;
        if (config.operationsExit?.dispositionAudit) runExit = runDispositionExit;
        if (config.operationsExit?.rejoin) runExit = runRejoin;
        await runExit({ config, portal, route, operationPattern, environment, login, openWorkspace,
            step, status, check, until, timeout, observeBinding });
    } else if (lifecycle) {
        await runLifecycle({ config, normalPath, browserReuse, portalCloseKind, portal, route, operationPattern, environment, login, openWorkspace, step, status, check, until, timeout });
    } else {
        await runA01();
    }
    evidence.result = 'passed';
} catch (error) {
    evidence.failure = { stage, reason: error?.acceptanceMessage ?? 'Browser, configuration or transport operation failed' };
    process.stderr.write(`FAIL ${stage}: ${evidence.failure.reason}\n`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    fixture?.close();
    evidence.finishedAt = new Date().toISOString();
    // A conflicting output path was never reserved and must remain untouched.
    if (reserved) {
        await writeFile(evidencePath, JSON.stringify(evidence, null, 2) + '\n');
    }
}
