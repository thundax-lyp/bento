import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { request } from "node:https";
import { pathToFileURL } from "node:url";
import { setTimeout as delay } from "node:timers/promises";
import { readPdf, uploadPdf } from "./ben-a02-lifecycle.mjs";

const [portal, issuer] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(process.env.BENTO_TEST_PLAYWRIGHT_MODULE).href);
const importEndpoint = "/api/bento/workspace-pdf";
const endpoint = importEndpoint + "/file";
const fileCap = 8 * 1024 ** 2;
const quota = 32 * 1024 ** 2;
const readMethod = "workspaceFiles/readBytes";
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: ["--no-proxy-server", "--ignore-certificate-errors", "--host-resolver-rules=MAP *.ben0103.localhost 127.0.0.1"],
});
console.log("Chromium", browser.version());

function check(condition, message) {
    assert.ok(condition, message);
}

function pdfFixture(member) {
    let pdf = `%PDF-1.4\n%${member}-${randomUUID()}\n`;
    const objects = [
        "<< /Type /Catalog /Pages 2 0 R >>",
        "<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
        "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
    ];
    const offsets = objects.map((object, index) => {
        const offset = pdf.length;
        pdf += `${index + 1} 0 obj\n${object}\nendobj\n`;
        return String(offset).padStart(10, "0");
    });
    const xref = pdf.length;
    pdf += "xref\n0 4\n0000000000 65535 f \n";
    for (const offset of offsets) pdf += offset + " 00000 n \n";
    return Buffer.from(pdf + `trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`);
}

async function enter(member, saved) {
    const context = await browser.newContext({ ignoreHTTPSErrors: true, locale: "en-US" });
    await context.addCookies([{ name: "test_subject", value: member, url: issuer }]);
    const page = await context.newPage();
    const callback = page.waitForResponse(res => res.url().startsWith(portal + "/auth/callback?"));
    callback.catch(() => {});
    assert.equal((await page.goto(portal)).status(), 200);
    assert.equal((await callback).status(), 303);
    // Provisioning can span multiple portal polls when DSH starts on a cold container.
    const grant = page.waitForResponse(
        res => res.request().method() === "POST" && res.url().endsWith("/access"), { timeout: 75_000 },
    );
    const entry = page.waitForResponse(res => new URL(res.url()).pathname === "/_bento/entry", { timeout: 75_000 });
    const [, access, ticket] = await Promise.all([
        page.getByRole("button", { name: saved ? "进入 DSH" : "打开 Workspace", exact: true }).click(), grant, entry,
    ]);
    assert.equal(access.status(), 200);
    assert.equal(ticket.status(), 303);
    const origin = new URL(ticket.url()).origin;
    await page.waitForURL(url => url.origin === origin && url.pathname === "/" && !url.search);
    const preview = page.getByRole("button", { name: "Continue", exact: true }).first();
    await preview.click({ timeout: 3000 }).catch(error => {
        if (error.name !== "TimeoutError") throw error;
    });
    const account = { member, page, context, origin };
    if (saved) {
        assert.equal(origin, saved.origin);
        await selectWorkspaceRoot(page);
        return { ...account, source: saved.source };
    }
    await prepareComposer(page);
    const source = await importOwnPdf(account, member + "-isolation.pdf");
    console.log(member, "OIDC callback and Gateway exchange 303; PDF import 201");
    return { ...account, source };
}

async function prepareComposer(page) {
    const workspace = page.getByText("Default workspace", { exact: true }).first();
    const importButton = page.getByRole("button", { name: "导入 PDF", exact: true });
    await importButton.or(workspace).first().waitFor();
    if (!await importButton.isVisible()) await workspace.click();
    await importButton.waitFor();
}

async function selectWorkspaceRoot(page) {
    await page.getByRole("button", { name: "Add workspace", exact: true }).click();
    const picker = page.getByRole("dialog", { name: "Select Workspace Directory" });
    await picker.getByRole("button", { name: "Edit path", exact: true }).click();
    const path = picker.getByRole("textbox", { name: "Edit path", exact: true });
    await path.fill("/workspace");
    await path.press("Enter");
    await picker.getByRole("button", { name: "Open", exact: true }).click();
    await picker.waitFor({ state: "hidden" });
    await page.getByRole("button", { name: "导入 PDF", exact: true }).waitFor();
}

async function importOwnPdf({ member, page, origin }, name) {
    const input = pdfFixture(member);
    const source = { name, path: "/workspace/" + name, bytes: input.length,
        sha256: createHash("sha256").update(input).digest("hex") };
    await uploadPdf(page, origin, source, input, code => assert.equal(code, 201), check);
    return source;
}

const lookup = (path, sha256) => endpoint + "?" + new URLSearchParams(sha256 ? { path, sha256 } : { path });

async function locateOwnPdf({ page, origin, source }) {
    const field = page.getByLabel("PDF 文件名或保存路径");
    const button = page.getByRole("button", { name: "查找 PDF", exact: true });
    for (const value of [source.name, source.path]) {
        await field.fill(value);
        const [found] = await Promise.all([
            page.waitForResponse(res => res.url() === origin + lookup(value)),
            button.click(),
        ]);
        assert.equal(found.status(), 200);
        assert.deepEqual(await found.json(), { path: source.path, bytes: source.bytes });
        await page.locator("[data-bento-pdf-find]")
            .filter({ hasText: `已找到 ${source.path}（${source.bytes} 字节）` }).waitFor();
    }
}

async function readOwnPdf({ page, origin, source, member }) {
    const result = await readPdf(page, origin, source, 15_000, check);
    console.log(member, "new DSH session RPC readback SHA-256", result.sha256);
    return result;
}

async function downloadSavedPdf(account, neighborSource) {
    const { page, source, member } = account;
    await page.getByText(/8192 KiB.*32 MiB.*1 个/).waitFor();
    await locateOwnPdf(account);
    await page.locator("[data-sidebar-right-expand]").click();
    await page.locator('[data-sidebar-right-guide-entry="files"]').click();
    const row = page.locator(`[data-files-entry="file"][data-files-path="${source.path}"]`)
        .getByRole("button", { name: source.name, exact: true });
    await row.waitFor();
    assert.equal(await page.locator('[data-files-entry="file"]').getByRole("button",
        { name: neighborSource.name, exact: true }).count(), 0);
    await row.click({ button: "right" });
    const [download] = await Promise.all([
        page.waitForEvent("download"),
        page.getByRole("menuitem", { name: /^(Download|下载)$/ }).click(),
    ]);
    assert.equal(download.suggestedFilename(), source.name);
    const bytes = await readFile(await download.path());
    const sha256 = createHash("sha256").update(bytes).digest("hex");
    assert.equal(bytes.length, source.bytes);
    assert.equal(sha256, source.sha256);
    console.log(member, "native browser download", source.path, bytes.length, "bytes; SHA-256", sha256);
}

// Use raw HTTPS for the denial assertions so CORS or a browser-side failure
// cannot mask the status, headers or payload actually returned by Gateway.
function rawHTTPS(origin, path, { method = "GET", cookies, body, contentType = "application/json", hold } = {}) {
    const url = new URL(origin);
    return new Promise((resolve, reject) => {
        const req = request({
            hostname: "127.0.0.1", port: url.port, path, method, rejectUnauthorized: false,
            headers: {
                Host: url.host, Origin: origin,
                ...(cookies && { Cookie: cookies }),
                ...(body && { "Content-Type": contentType, "Content-Length": Buffer.byteLength(body) }),
            },
        }, res => {
            const chunks = [];
            res.on("data", chunk => chunks.push(chunk));
            res.on("error", reject);
            res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body: Buffer.concat(chunks) }));
        });
        req.on("error", reject);
        req.setTimeout(10_000, () => req.destroy(new Error("Gateway HTTPS request timed out")));
        if (hold) {
            req.write(body.subarray(0, 5));
            hold.then(() => req.end(body.subarray(5)));
        } else {
            req.end(body);
        }
    });
}

async function gatewayCookies(account) {
    const jar = await account.context.cookies(account.origin);
    assert.ok(jar.some(cookie => cookie.name === "__Host-bento-env"), "Missing active Gateway cookie");
    return jar.map(({ name, value }) => name + "=" + value).join("; ");
}

const uploadPath = name => importEndpoint + "?" + new URLSearchParams({ name });
const pdfPost = body => ({ method: "POST", contentType: "application/pdf", body });

async function rejectNeighbor(alice, bob, bobRead) {
    const cookies = await gatewayCookies(alice);
    const read = {
        method: "POST",
        body: JSON.stringify({
            type: "client-request", rpcId: randomUUID(), method: readMethod,
            payload: { args: { workspaceFileScopeId: bobRead.sessionId, path: bob.source.path, options: {} } },
        }),
    };
    const requests = [
        [lookup(bob.source.name), {}],
        [lookup(bob.source.path), {}],
        [lookup(bob.source.name, bob.source.sha256), {}],
        ["/api/" + readMethod, read],
        [uploadPath("neighbor-upload.pdf"), pdfPost(pdfFixture("neighbor"))],
    ];
    const requestIds = new Set();
    for (const [path, options] of requests) {
        for (const credential of [undefined, cookies]) {
            const denied = await rawHTTPS(bob.origin, path, { ...options, cookies: credential });
            assert.equal(denied.status, 401);
            assert.equal(denied.body.length, 0, "Gateway denial disclosed a response body");
            // The Gateway contract requires a fresh audit ID even on rejected requests.
            const id = denied.headers["x-bento-request-id"];
            assert.match(id, /^[A-Z2-7]{26}$/);
            assert.ok(!requestIds.has(id), "Gateway reused an audit ID");
            requestIds.add(id);
            assert.ok(Object.keys(denied.headers).every(name =>
                ["date", "content-length", "connection", "keep-alive", "x-bento-request-id"].includes(name)),
            "Gateway denial exposed an unexpected response header");
        }
    }
    const local = await rawHTTPS(alice.origin, lookup(bob.source.name), { cookies });
    assert.equal(local.status, 404, "Alice's DSH saw Bob's file in her own Workspace");
    assert.deepEqual(JSON.parse(local.body), { error: "Workspace 中未找到该 PDF。" });
    console.log("Bob's PDF import, metadata and binary routes: 10 empty 401 denials; Alice local lookup: 404");
}

// Inspect the disposable container directories independently of the HTTP handlers.
function containerFiles(account, operation, input = "") {
    return execFileSync("docker", [
        "exec", "--interactive", process.env.BENTO_PDF_ISOLATION_PREFIX + "-" + account.member,
        "node", "--input-type=module", "-e", operation,
    ], { input, encoding: "utf8", timeout: 10_000 });
}

function seedDirectoryBoundary(account) {
    containerFiles(account, `
        import { mkdirSync, readFileSync, symlinkSync, writeFileSync } from "node:fs";
        const bytes = readFileSync(0);
        mkdirSync("/tmp/ben-05-08");
        mkdirSync("/workspace/nested");
        writeFileSync("/tmp/ben-05-08/outside.pdf", bytes, { flag: "wx" });
        writeFileSync("/workspace/nested/inside.pdf", bytes, { flag: "wx" });
        symlinkSync("/tmp/ben-05-08/outside.pdf", "/workspace/linked.pdf");
    `, pdfFixture(account.member + "-boundary"));
}

function directorySnapshot(account) {
    return JSON.parse(containerFiles(account, `
        import { createHash } from "node:crypto";
        import { existsSync, lstatSync, readFileSync, readdirSync, readlinkSync } from "node:fs";
        function list(path) {
            const stat = lstatSync(path);
            if (stat.isDirectory()) {
                return { inode: stat.ino, mtime: stat.mtimeMs, entries: Object.fromEntries(
                    readdirSync(path).sort().map(name => [name, list(path + "/" + name)]),
                ) };
            }
            if (stat.isSymbolicLink()) return { target: readlinkSync(path), inode: stat.ino };
            if (!stat.isFile()) throw new Error("Unexpected fixture entry type");
            return { inode: stat.ino, mtime: stat.mtimeMs, bytes: stat.size,
                sha256: createHash("sha256").update(readFileSync(path)).digest("hex") };
        }
        console.log(JSON.stringify({ workspace: list("/workspace"), outside: existsSync("/tmp/ben-05-08") ? list("/tmp/ben-05-08") : null }));
    `));
}

function countedBytes(entry) {
    if (entry.entries) return Object.values(entry.entries).reduce((sum, child) => sum + countedBytes(child), 0);
    return entry.bytes ?? 0;
}

async function limits(account) {
    const response = await rawHTTPS(account.origin, importEndpoint + "/limits",
        { cookies: await gatewayCookies(account) });
    assert.equal(response.status, 200);
    const value = JSON.parse(response.body);
    assert.equal(value.inFlight, false);
    return value;
}

async function rejectUnsupportedPaths(account) {
    const cookies = await gatewayCookies(account);
    const body = pdfFixture("denied");
    const unsupported = [
        "/tmp/ben-05-08/outside.pdf",
        "../tmp/ben-05-08/outside.pdf",
        "nested/inside.pdf",
        "nested\\inside.pdf",
        "/workspace/nested/inside.pdf",
    ];
    for (const path of unsupported) {
        const upload = await rawHTTPS(account.origin, uploadPath(path), { ...pdfPost(body), cookies });
        assert.equal(upload.status, 400);
        assert.deepEqual(JSON.parse(upload.body), { error: "文件名必须是单个 PDF 文件名。" });
        const found = await rawHTTPS(account.origin, lookup(path), { cookies });
        assert.equal(found.status, 400);
        assert.deepEqual(JSON.parse(found.body), { error: "请输入 PDF 文件名或 Workspace 内的完整保存路径。" });
    }
    assert.equal((await rawHTTPS(account.origin, uploadPath(account.source.path),
        { ...pdfPost(body), cookies })).status, 400, "Import only accepts a filename");
    assert.equal((await rawHTTPS(account.origin, uploadPath("linked.pdf"),
        { ...pdfPost(body), cookies })).status, 409);
    for (const path of ["linked.pdf", "/workspace/linked.pdf"]) {
        assert.equal((await rawHTTPS(account.origin, lookup(path), { cookies })).status, 404);
    }
    console.log("Workspace boundary: 6 upload 400s, 5 lookup 400s, symlink upload 409 and 2 lookup 404s");
}

const mutation = query => importEndpoint + "/mutation?" + new URLSearchParams(query);

async function observePdf(account, path) {
    const { page, origin } = account;
    const dialog = page.getByRole("dialog", { name: "管理 Workspace PDF" });
    if (!await dialog.isVisible()) await page.getByRole("button", { name: "管理 PDF", exact: true }).click();
    await dialog.getByLabel("要操作的 PDF 文件名或路径").fill(path);
    const [found] = await Promise.all([
        page.waitForResponse(res => res.url() === origin + mutation({ path })),
        dialog.getByRole("button", { name: "核对文件", exact: true }).click(),
    ]);
    assert.equal(found.status(), 200);
    const { source } = await found.json();
    await page.getByRole("button", { name: "删除 PDF", exact: true }).waitFor();
    return source;
}

function mutationStatus(page, label) {
    return page.locator("[data-bento-pdf-mutation]").filter({ hasText: label }).waitFor();
}

async function renamePdf(page, to) {
    await page.getByLabel("新 PDF 文件名").fill(to);
    await page.getByRole("button", { name: "改名 PDF", exact: true }).click();
}

async function deletePdf(page) {
    page.once("dialog", dialog => dialog.accept());
    await page.getByRole("button", { name: "删除 PDF", exact: true }).click();
}

async function dropMutationReceipt(page, action, outcome, readBack) {
    const route = "**/api/bento/workspace-pdf/mutation?*";
    let upstream;
    await page.route(route, async intercepted => {
        if (intercepted.request().method() !== "POST") return intercepted.continue();
        upstream = await intercepted.fetch({ maxRetries: 0 });
        await intercepted.abort("connectionreset");
    });
    try {
        await action();
        await mutationStatus(page, "文件操作结果待确认");
        assert.equal(upstream?.status(), 200);
        assert.equal((await upstream.json()).outcome, outcome);
        await page.getByRole("button", { name: "回读文件状态", exact: true }).click();
        await mutationStatus(page, readBack);
    } finally {
        await page.unroute(route);
    }
}

async function verifyPdfMutations(alice, bob) {
    const { page, origin, source } = alice;
    const cookies = await gatewayCookies(alice);
    const bobBefore = directorySnapshot(bob);
    const bobVersion = await observePdf(bob, bob.source.name);
    for (const to of [undefined, "neighbor-renamed.pdf"]) {
        const query = { path: bob.source.path, version: bobVersion.version, ...(to ? { to } : {}) };
        const denied = await rawHTTPS(bob.origin, mutation(query), { method: "POST", cookies });
        assert.equal(denied.status, 401);
        assert.equal(denied.body.length, 0);
    }

    const selected = await observePdf(alice, source.name);
    assert.equal(selected.sha256, source.sha256);
    const target = "race-target.pdf";
    const body = pdfFixture("race-target");
    const { promise, resolve } = Promise.withResolvers();
    const upload = rawHTTPS(origin, uploadPath(target), { ...pdfPost(body), cookies, hold: promise });
    upload.catch(() => {});
    try {
        let inFlight = false;
        for (let attempt = 0; attempt < 50 && !inFlight; attempt++) {
            const result = await rawHTTPS(origin, importEndpoint + "/limits", { cookies });
            inFlight = JSON.parse(result.body).inFlight;
            if (!inFlight) await delay(50);
        }
        assert.equal(inFlight, true, "Import must be admitted before competing for the destination");
        await renamePdf(page, target);
        await mutationStatus(page, "已有文件操作在途");
        await readOwnPdf(bob);
    } finally {
        resolve();
    }
    assert.equal((await upload).status, 201);
    await observePdf(alice, source.name);
    await renamePdf(page, "../outside.pdf");
    await mutationStatus(page, "请选择有效的源文件、版本和目标 PDF 文件名");
    await observePdf(alice, source.name);
    await renamePdf(page, target);
    await mutationStatus(page, "同名文件已存在");
    const beforeRename = directorySnapshot(alice).workspace;
    const renamed = "renamed.pdf";
    await observePdf(alice, source.name);
    await dropMutationReceipt(page, () => renamePdf(page, renamed), "renamed", "原文件现位于 /workspace/" + renamed);
    const afterRename = directorySnapshot(alice).workspace;
    assert.deepEqual(afterRename.entries, {
        ...Object.fromEntries(Object.entries(beforeRename.entries).filter(([name]) => name !== source.name)),
        [renamed]: beforeRename.entries[source.name],
    });
    assert.equal(countedBytes(afterRename), countedBytes(beforeRename));
    await readOwnPdf({ ...alice, source: { ...source, name: renamed, path: "/workspace/" + renamed } });
    console.log("PDF rename lost receipt: original SHA-256 and inode at new path, bytes unchanged");

    const remaining = (await limits(alice)).workspaceQuotaBytes - countedBytes(afterRename);
    const cap = (await limits(alice)).maxBytes;
    for (let filled = 0, index = 0; filled < remaining; index++) {
        const size = Math.min(remaining - filled, cap);
        const input = sizedPdf(pdfFixture("quota"), size);
        const added = await rawHTTPS(origin, uploadPath("quota-" + index + ".pdf"), { ...pdfPost(input), cookies });
        assert.equal(added.status, 201);
        filled += size;
    }
    const full = directorySnapshot(alice).workspace;
    assert.equal(countedBytes(full), quota);
    const overQuota = await rawHTTPS(origin, uploadPath("reuse.pdf"), { ...pdfPost(body), cookies });
    assert.equal(overQuota.status, 507);
    assert.equal(JSON.parse(overQuota.body).code, "workspace_quota_exceeded");

    const deletion = await observePdf(alice, target);
    await dropMutationReceipt(page, () => deletePdf(page), "deleted", "回读确认：/workspace/" + target + " 当前不存在");
    const afterDelete = directorySnapshot(alice).workspace;
    assert.deepEqual(afterDelete.entries, Object.fromEntries(Object.entries(full.entries).filter(([name]) => name !== target)));
    assert.equal(countedBytes(afterDelete), countedBytes(full) - body.length);
    assert.equal((await rawHTTPS(origin, uploadPath(target), { ...pdfPost(body), cookies })).status, 201);
    const stale = await rawHTTPS(origin, mutation({ path: target, version: deletion.version }), { method: "POST", cookies });
    assert.equal(stale.status, 409);
    assert.equal(JSON.parse(stale.body).code, "version_mismatch");
    const replacement = directorySnapshot(alice).workspace;
    assert.equal(replacement.entries[target].sha256, deletion.sha256);
    assert.equal(countedBytes(replacement), countedBytes(full));
    assert.deepEqual(Object.keys(replacement.entries), Object.keys(full.entries));
    await observePdf(alice, target);
    await renamePdf(page, "confirmed.pdf");
    await mutationStatus(page, "已改名为 /workspace/confirmed.pdf");
    await observePdf(alice, "confirmed.pdf");
    await deletePdf(page);
    await mutationStatus(page, "已删除 /workspace/confirmed.pdf");
    const final = directorySnapshot(alice).workspace;
    assert.deepEqual(final.entries, afterDelete.entries);
    assert.equal(Object.keys(final.entries).some(name => name.startsWith(".bento-pdf-")), false);
    assert.deepEqual(directorySnapshot(bob), bobBefore);
    await limits(alice);
    console.log("PDF delete lost receipt: released", body.length, "bytes; same-byte reimport preserved after stale delete; no staging");
}

const trailerStart = fixture => fixture.indexOf("trailer\n");

function sizedPdf(fixture, size) {
    assert.ok(size >= fixture.length);
    // Preserve the xref offsets and keep the trailer at the end of the file.
    const trailer = fixture.subarray(trailerStart(fixture));
    const input = Buffer.alloc(size, 0x20);
    fixture.copy(input, 0, 0, trailerStart(fixture));
    trailer.copy(input, size - trailer.length);
    return input;
}

async function importLargePdf(account, name, input = sizedPdf(pdfFixture(account.member), fileCap)) {
    const source = { name, path: "/workspace/" + name, bytes: input.length,
        sha256: createHash("sha256").update(input).digest("hex") };
    await uploadPdf(account.page, account.origin, source, input, status => assert.equal(status, 201), check);
    const saved = directorySnapshot(account).workspace.entries[name];
    assert.equal(saved.bytes, source.bytes);
    assert.equal(saved.sha256, source.sha256);
    console.log(account.member, source.path, source.bytes, "bytes; SHA-256", source.sha256);
}

async function startBrowserTransfer(account, name, size, interrupt = false, fixture = pdfFixture(name)) {
    const trailer = trailerStart(fixture);
    await account.page.evaluate(({ url, size, prefix, suffix, interrupt }) => {
        const controller = new AbortController();
        const bytes = new Uint8Array(size).fill(0x20);
        bytes.set(prefix);
        bytes.set(suffix, size - suffix.length);
        const body = interrupt ? new ReadableStream({
            start(stream) {
                stream.enqueue(bytes.subarray(0, 64 * 1024));
            },
        }) : bytes;
        window.bentoTestTransfer = {
            controller,
            result: fetch(url, {
                method: "POST", body, duplex: "half", signal: controller.signal,
                headers: { "Content-Type": "application/pdf" },
            }).then(async response => ({ status: response.status, code: (await response.json()).code }),
                error => ({ error: error.name })),
        };
    }, { url: uploadPath(name), size, prefix: [...fixture.subarray(0, trailer)],
        suffix: [...fixture.subarray(trailer)], interrupt });
}

async function waitForImport(account, expected) {
    const cookies = await gatewayCookies(account);
    for (let attempt = 0; attempt < 100; attempt++) {
        const result = await rawHTTPS(account.origin, importEndpoint + "/limits", { cookies });
        assert.equal(result.status, 200);
        if (JSON.parse(result.body).inFlight === expected) return;
        await delay(50);
    }
    assert.fail("Import in-flight state did not become " + expected);
}

async function verifyConcurrentImports(alice, bob) {
    const result = () => alice.page.evaluate(() => window.bentoTestTransfer.result);
    const before = directorySnapshot(alice).workspace;
    const bobBefore = directorySnapshot(bob).workspace;
    await startBrowserTransfer(alice, "oversize.pdf", fileCap + 1);
    assert.deepEqual(await result(), { status: 413, code: "file_too_large" });
    await startBrowserTransfer(alice, "concurrent-quota.pdf", fileCap);
    try {
        await waitForImport(alice, true);
        assert.equal(Object.hasOwn(directorySnapshot(alice).workspace.entries, "concurrent-quota.pdf"), false);
        await importLargePdf(bob, "during-quota.pdf");
        assert.deepEqual(await result(), { status: 507, code: "workspace_quota_exceeded" });
    } finally {
        await alice.page.evaluate(() => window.bentoTestTransfer.controller.abort());
    }
    await limits(alice);
    assert.deepEqual(directorySnapshot(alice).workspace.entries, before.entries);
    console.log("Alice rejected at", fileCap + 1, "bytes and at quota; usage remained", countedBytes(before));

    await observePdf(alice, "quota-0.pdf");
    await deletePdf(alice.page);
    await mutationStatus(alice.page, "已删除 /workspace/quota-0.pdf");
    const afterDelete = directorySnapshot(alice).workspace;
    assert.equal(countedBytes(afterDelete), countedBytes(before) - fileCap);
    const fixture = pdfFixture("interrupted");
    await startBrowserTransfer(alice, "interrupted.pdf", fileCap, true, fixture);
    try {
        await waitForImport(alice, true);
        await importLargePdf(bob, "during-interruption.pdf");
        await waitForImport(alice, true);
        assert.equal(Object.hasOwn(directorySnapshot(alice).workspace.entries, "interrupted.pdf"), false);
    } finally {
        await alice.page.evaluate(() => window.bentoTestTransfer.controller.abort());
    }
    assert.deepEqual(await result(), { error: "AbortError" });
    await waitForImport(alice, false);
    assert.deepEqual(directorySnapshot(alice).workspace.entries, afterDelete.entries);
    const absent = await rawHTTPS(alice.origin, lookup("interrupted.pdf"), { cookies: await gatewayCookies(alice) });
    assert.equal(absent.status, 404);
    await importLargePdf(alice, "interrupted.pdf", sizedPdf(fixture, fileCap));
    const finalAlice = directorySnapshot(alice).workspace;
    const finalBob = directorySnapshot(bob).workspace;
    assert.deepEqual(finalAlice.entries, { ...afterDelete.entries, "interrupted.pdf": finalAlice.entries["interrupted.pdf"] });
    assert.deepEqual(finalBob.entries, { ...bobBefore.entries, "during-quota.pdf": finalBob.entries["during-quota.pdf"],
        "during-interruption.pdf": finalBob.entries["during-interruption.pdf"] });
    assert.equal(countedBytes(finalAlice), countedBytes(before));
    assert.equal(countedBytes(finalBob) - countedBytes(bobBefore), 2 * fileCap);
    console.log("Interruption: HTTP 404, no staging; reimport 201. Final Alice and Bob Workspace bytes:",
        countedBytes(finalAlice), countedBytes(finalBob));
}

try {
    const firstAlice = await enter("alice");
    const firstBob = await enter("bob");
    const saved = [firstAlice, firstBob];
    const original = saved.map(account => directorySnapshot(account).workspace);
    const originalLimits = await Promise.all(saved.map(limits));
    for (const value of originalLimits) {
        assert.deepEqual(value, { maxBytes: fileCap, workspaceQuotaBytes: quota, maxInFlight: 1, inFlight: false });
    }
    for (const [index, { source }] of saved.entries()) {
        const entry = original[index].entries[source.name];
        assert.equal(entry?.bytes, source.bytes);
        assert.equal(entry?.sha256, source.sha256);
    }
    await Promise.all(saved.map(account => account.context.close()));
    const alice = await enter("alice", firstAlice);
    const bob = await enter("bob", firstBob);
    assert.notEqual(alice.origin, bob.origin);
    await readOwnPdf(alice);
    const bobRead = await readOwnPdf(bob);
    await downloadSavedPdf(alice, bob.source);
    await downloadSavedPdf(bob, alice.source);
    const accounts = [alice, bob];
    assert.deepEqual(accounts.map(account => directorySnapshot(account).workspace), original);
    assert.deepEqual(await Promise.all(accounts.map(limits)), originalLimits);
    for (const account of accounts) seedDirectoryBoundary(account);
    const before = accounts.map(directorySnapshot);
    const limitsBefore = await Promise.all(accounts.map(limits));
    await rejectUnsupportedPaths(alice);
    await rejectNeighbor(alice, bob, bobRead);
    assert.deepEqual(accounts.map(directorySnapshot), before);
    assert.deepEqual(await Promise.all(accounts.map(limits)), limitsBefore);
    const usage = before.map(({ workspace }) => countedBytes(workspace));
    console.log("Both Workspaces and outside fixture directories unchanged; Workspace bytes:", usage.join(", "),
        "; limits unchanged and no upload in flight");
    for (const account of accounts) {
        await locateOwnPdf(account);
        await readOwnPdf(account);
    }
    for (const account of accounts) {
        const source = await importOwnPdf(account, "after-denial.pdf");
        const saved = directorySnapshot(account).workspace.entries[source.name];
        assert.equal(saved?.bytes, source.bytes);
        assert.equal(saved?.sha256, source.sha256);
        await readPdf(account.page, account.origin, source, 15_000, check);
    }
    console.log("Both members imported and read a new PDF in native DSH after denials; on-disk SHA-256 matched");
    await verifyPdfMutations(alice, bob);
    await verifyConcurrentImports(alice, bob);
} catch (error) {
    // Navigation failures may contain ticket-bearing URLs.
    console.error(error.name, error.stack?.split("\n").filter(line => /^\s+at /.test(line)).join("\n"));
    process.exitCode = 1;
} finally {
    await browser.close();
}
