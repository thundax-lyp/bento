import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { request } from "node:https";
import { pathToFileURL } from "node:url";
import { readPdf, uploadPdf } from "./ben-a02-lifecycle.mjs";

const [portal, issuer] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(process.env.BENTO_TEST_PLAYWRIGHT_MODULE).href);
const importEndpoint = "/api/bento/workspace-pdf";
const endpoint = importEndpoint + "/file";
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
        const response = page.waitForResponse(res => res.url() === origin + lookup(value));
        await button.click();
        const found = await response;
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
    await page.getByText(/256 KiB.*1 MiB.*1 个/).waitFor();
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
function rawHTTPS(origin, path, { method = "GET", cookies, body, contentType = "application/json" } = {}) {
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
        req.end(body);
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
    for (const [path, options] of requests) {
        for (const credential of [undefined, cookies]) {
            const denied = await rawHTTPS(bob.origin, path, { ...options, cookies: credential });
            assert.equal(denied.status, 401);
            assert.equal(denied.body.length, 0, "Gateway denial disclosed a response body");
            // Gateway emits only standard HTTP framing headers for this denial.
            assert.ok(Object.keys(denied.headers).every(name =>
                ["date", "content-length", "connection", "keep-alive"].includes(name)),
            "Gateway denial exposed a non-framing response header");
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

try {
    const firstAlice = await enter("alice");
    const firstBob = await enter("bob");
    const saved = [firstAlice, firstBob];
    const original = saved.map(account => directorySnapshot(account).workspace);
    const originalLimits = await Promise.all(saved.map(limits));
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
} catch (error) {
    // Navigation failures may contain ticket-bearing URLs.
    console.error(error.name, error.stack?.split("\n").filter(line => /^\s+at /.test(line)).join("\n"));
    process.exitCode = 1;
} finally {
    await browser.close();
}
