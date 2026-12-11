import assert from "node:assert/strict";
import { createHash, randomUUID } from "node:crypto";
import { request } from "node:https";
import { pathToFileURL } from "node:url";
import { readPdf, uploadPdf } from "./ben-a02-lifecycle.mjs";

const [portal, issuer] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(process.env.BENTO_TEST_PLAYWRIGHT_MODULE).href);
const endpoint = "/api/bento/workspace-pdf/file";
const readMethod = "workspaceFiles/readBytes";
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: ["--no-proxy-server", "--ignore-certificate-errors", "--host-resolver-rules=MAP *.ben0103.localhost 127.0.0.1"],
});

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

async function enter(member) {
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    await context.addCookies([{ name: "test_subject", value: member, url: issuer }]);
    const page = await context.newPage();
    const callback = page.waitForResponse(res => res.url().startsWith(portal + "/auth/callback?"));
    callback.catch(() => {});
    assert.equal((await page.goto(portal)).status(), 200);
    assert.equal((await callback).status(), 303);
    const grant = page.waitForResponse(res => res.request().method() === "POST" && res.url().endsWith("/access"));
    const entry = page.waitForResponse(res => new URL(res.url()).pathname === "/_bento/entry");
    const [, access, ticket] = await Promise.all([
        page.getByRole("button", { name: "打开 Workspace", exact: true }).click(), grant, entry,
    ]);
    assert.equal(access.status(), 200);
    assert.equal(ticket.status(), 303);
    const origin = new URL(ticket.url()).origin;
    await page.waitForURL(url => url.origin === origin && url.pathname === "/" && !url.search);
    const preview = page.getByRole("button", { name: "Continue", exact: true }).first();
    await preview.click({ timeout: 3000 }).catch(error => {
        if (error.name !== "TimeoutError") throw error;
    });
    const workspace = page.getByText("Default workspace", { exact: true }).first();
    const importButton = page.getByRole("button", { name: "导入 PDF", exact: true });
    await importButton.or(workspace).first().waitFor();
    if (!await importButton.isVisible()) await workspace.click();
    await importButton.waitFor();

    const name = member + "-isolation.pdf";
    const input = pdfFixture(member);
    const source = { name, path: "/workspace/" + name, bytes: input.length,
        sha256: createHash("sha256").update(input).digest("hex") };
    await uploadPdf(page, origin, source, input, code => assert.equal(code, 201), check);
    console.log(member, "OIDC callback and Gateway exchange 303; PDF import 201");
    return { member, page, context, origin, source };
}

const lookup = (path, sha256) => endpoint + "?" + new URLSearchParams(sha256 ? { path, sha256 } : { path });

async function ownFile({ page, origin, source, member }) {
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
    const result = await readPdf(page, origin, source, 15_000, check);
    console.log(member, "lookup filename/path 200; native RPC readback SHA-256 matched");
    return result;
}

// Use raw HTTPS for the denial assertions so CORS or a browser-side failure
// cannot mask the status, headers or payload actually returned by Gateway.
function rawHTTPS(origin, path, { method = "GET", cookies, body } = {}) {
    const url = new URL(origin);
    return new Promise((resolve, reject) => {
        const req = request({
            hostname: "127.0.0.1", port: url.port, path, method, rejectUnauthorized: false,
            headers: {
                Host: url.host, Origin: origin,
                ...(cookies && { Cookie: cookies }),
                ...(body && { "Content-Type": "application/json" }),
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

async function rejectNeighbor(alice, bob, bobRead) {
    const jar = await alice.context.cookies(alice.origin);
    assert.ok(jar.some(cookie => cookie.name === "__Host-bento-env"), "Alice lacks an active Gateway cookie");
    const cookies = jar.map(({ name, value }) => name + "=" + value).join("; ");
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
    console.log("Bob's metadata and binary routes: 8 empty 401 denials; Alice local lookup: 404");
}

try {
    const alice = await enter("alice");
    const bob = await enter("bob");
    assert.notEqual(alice.origin, bob.origin);
    await ownFile(alice);
    const bobRead = await ownFile(bob);
    await rejectNeighbor(alice, bob, bobRead);
    await ownFile(bob);
    await ownFile(alice);
} catch (error) {
    // Navigation failures may contain ticket-bearing URLs.
    console.error(error.name, error.stack?.split("\n").filter(line => /^\s+at /.test(line)).join("\n"));
    process.exitCode = 1;
} finally {
    await browser.close();
}
