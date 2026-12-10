import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const [portal, issuer] = process.argv.slice(2);
const module = pathToFileURL(process.env.BENTO_TEST_PLAYWRIGHT_MODULE);
const { chromium } = await import(module.href);
const prefix = process.env.BENTO_PDF_FAILURE_PREFIX;
const root = process.env.BENTO_PDF_FAILURE_ROOT;
const image = process.env.BENTO_PDF_FAILURE_IMAGE;
const endpoint = "/api/bento/workspace-pdf";
const volumeTool = "/ben-05-03-volume.mjs";
const fixturePath = name => resolve("scripts/acceptance/fixtures", name);
const docker = (...args) => execFileSync("docker", args, { stdio: ["ignore", "pipe", "pipe"] }).toString().trim();
const original = Buffer.from("%PDF-1.4\nconfirmed original\n");
const different = Buffer.from("%PDF-1.4\nreplacement attempt\n");
const neighbor = Buffer.from("%PDF-1.4\nunrelated file\n");
const digest = bytes => createHash("sha256").update(bytes).digest("hex");
const confirmed = "confirmed.pdf";
const target = "candidate.pdf";

function workspace(member) {
    return join(root, member, "workspace");
}

for (const member of ["alice", "bob"]) mkdirSync(workspace(member), { recursive: true });

async function until(condition, reason) {
    for (let trial = 0; trial < 120; trial++) {
        if (condition()) return;
        await delay(250);
    }
    throw new Error(reason);
}

const addresses = new Map();
const fixtureEnv = join(root, "dsh.env");
// DSH enables the composer with a synthetic key. No model request is issued.
writeFileSync(fixtureEnv, "DEEPSEEK_API_KEY=ben0503-fixture\n", { mode: 0o600 });

async function start(member, mode) {
    const dir = join(root, member);
    const name = prefix + "-" + member;
    const authority = join(dir, "authority");
    await until(() => existsSync(authority), "Portal did not allocate the Workspace");
    const flags = mode === "full"
        ? ["--tmpfs", "/workspace:size=8m"]
        : ["--volume", workspace(member) + ":/workspace" + (mode === "read-only" ? ":ro" : "")];
    if (mode === "interrupt") {
        flags.push(
            "--volume", dir + ":/fixture",
            "--volume", fixturePath("ben-05-03-interrupt.mjs") + ":/interrupt.mjs:ro",
            "--env", "NODE_OPTIONS=--import=/interrupt.mjs",
        );
    }
    docker("run", "--detach", "--name", name, "--publish", (addresses.get(member) ?? "127.0.0.1:") + ":3000",
        ...flags, "--env-file", fixtureEnv, "--env", "BENTO_DSH_PORT=3000", "--env", "DSH_HOME=/tmp/dsh",
        "--env", "BENTO_DSH_AUTHORITY=" + readFileSync(authority, "utf8"),
        "--volume", fixturePath("ben-05-03-volume.mjs") + ":" + volumeTool + ":ro",
        "--entrypoint", "node", image, volumeTool, "boot");
    addresses.set(member, docker("port", name, "3000/tcp"));
    await until(() => {
        try {
            docker("exec", name, "test", "-s", "/run/bento/launch-token");
            return true;
        } catch {
            return false;
        }
    }, "Native DSH launch token unavailable");
}

const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
    args: ["--no-proxy-server", "--ignore-certificate-errors", "--host-resolver-rules=MAP *.ben0503.localhost 127.0.0.1"],
});

async function enter(member, startMode) {
    const context = await browser.newContext({ ignoreHTTPSErrors: true, locale: "en-US" });
    await context.addCookies([{ name: "test_subject", value: member, url: issuer }]);
    const page = await context.newPage();
    page.setDefaultTimeout(30_000);
    const cdp = await context.newCDPSession(page);
    await cdp.send("Network.enable");
    const upgrade = new Promise(resolve => {
        cdp.on("Network.webSocketHandshakeResponseReceived", event => resolve(event.response.status));
    });
    const callback = page.waitForResponse(res => res.url().startsWith(portal + "/auth/callback?"));
    assert.equal((await page.goto(portal)).status(), 200);
    assert.equal((await callback).status(), 303);
    const access = page.waitForResponse(res => res.request().method() === "POST" && res.url().endsWith("/access"));
    const exchange = page.waitForResponse(res => new URL(res.url()).pathname === "/_bento/entry");
    const click = page.getByRole("button", { name: startMode ? "打开 Workspace" : "进入 DSH", exact: true }).click();
    const [, grant, ticket] = await Promise.all([
        click, access, exchange, startMode && start(member, startMode),
    ]);
    assert.equal(grant.status(), 200);
    assert.equal(ticket.status(), 303);
    const targetOrigin = new URL(ticket.url()).origin;
    await page.waitForURL(url => url.origin === targetOrigin && url.pathname === "/" && !url.search);
    const preview = page.locator('button:has-text("Continue")').first();
    await preview.click({ timeout: 3000 }).catch(error => {
        if (error.name !== "TimeoutError") throw error;
    });
    const workspace = page.getByText("Default workspace", { exact: true }).first();
    const importButton = page.getByRole("button", { name: "导入 PDF", exact: true });
    await importButton.or(workspace).first().waitFor();
    if (!await importButton.isVisible()) await workspace.click();
    await importButton.waitFor();
    assert.equal(await Promise.race([upgrade, delay(5000, 0, { ref: false })]), 101);
    console.log("Portal entry", member, "OIDC 303, access 200, Gateway 303, DSH WebSocket 101");
    return page;
}

async function choosePdf(page, button, label, name, buffer) {
    await page.getByRole("button", { name: button, exact: true })
        .and(page.locator("button:enabled")).waitFor();
    await page.getByLabel(label).setInputFiles({ name, mimeType: "application/pdf", buffer });
}

async function upload(page, name, buffer, { status, code, ui, interrupt } = {}) {
    const response = page.waitForResponse(res => new URL(res.url()).pathname === endpoint &&
        res.request().method() === "POST");
    response.catch(() => {});
    await choosePdf(page, "导入 PDF", "选择要导入 Workspace 的 PDF", name, buffer);
    if (interrupt) await interrupt();
    const reply = await response;
    assert.equal(reply.status(), status);
    if (code) assert.equal((await reply.json()).code, code);
    if (status === 201) {
        assert.deepEqual(await reply.json(), { path: "/workspace/" + name, bytes: buffer.length, sha256: digest(buffer) });
    }
    await page.locator("[data-bento-pdf-status]").filter({ hasText: ui }).waitFor();
    console.log("Import HTTP", status, code ?? "", String(ui));
}

async function lookup(page, name, buffer, status) {
    const response = page.waitForResponse(res => new URL(res.url()).pathname === endpoint + "/file");
    response.catch(() => {});
    await choosePdf(page, "核对 PDF 版本", "选择要核对版本的原始 PDF", name, buffer);
    const reply = await response;
    assert.equal(reply.status(), status);
    const ui = page.locator("[data-bento-pdf-find]");
    if (status === 200) {
        assert.deepEqual(await reply.json(), { path: "/workspace/" + name, bytes: buffer.length, sha256: digest(buffer) });
        await ui.filter({ hasText: digest(buffer) }).waitFor();
    } else {
        await ui.filter({ hasText: status === 404 ? "未找到所选 PDF" : "同名文件内容不同" }).waitFor();
    }
}

const execAlice = (...args) => docker("exec", prefix + "-alice", ...args);
const saved = { status: 201, ui: /已保存到 \/workspace\// };
async function seed(page) {
    await upload(page, confirmed, original, saved);
    await upload(page, "neighbor.pdf", neighbor, saved);
}

function disk(member, expected) {
    const files = JSON.parse(docker("exec", prefix + "-" + member, "node", volumeTool, "snapshot"));
    assert.deepEqual(files, Object.fromEntries(Object.entries(expected).map(([name, bytes]) => [name, digest(bytes)])));
}

const before = { [confirmed]: original, "neighbor.pdf": neighbor };
const large = Buffer.alloc(128 * 1024, 65);
large.write("%PDF-1.4\n");
const interrupted = Buffer.from("%PDF-1.4\nBEN-05-03 interrupt\n");

async function preserve(page, attempted, bob) {
    await lookup(page, confirmed, original, 200);
    await lookup(page, confirmed, different, 409);
    await lookup(page, target, attempted, 404);
    disk("alice", before);
    await lookup(bob, confirmed, neighbor, 200);
    disk("bob", { [confirmed]: neighbor });
}

async function runFaults(bob) {
    let alice = await enter("alice", "full");
    await seed(alice);
    execAlice("node", volumeTool, "fill");
    await upload(alice, confirmed, different, { status: 409, code: "file_exists", ui: "原文件已保留" });
    await upload(alice, target, large, { status: 507, code: "workspace_storage_full", ui: "保存失败：Workspace 存储空间不足" });
    await alice.context().close();
    alice = await enter("alice");
    await preserve(alice, large, bob);
    execAlice("rm", "/workspace/.dsh/fill");
    await upload(alice, target, large, saved);
    disk("alice", { ...before, [target]: large });

    await alice.context().close();
    docker("rm", "-fv", prefix + "-alice");
    await start("alice", "regular");
    alice = await enter("alice");
    await seed(alice);
    await alice.context().close();
    docker("rm", "-fv", prefix + "-alice");
    await start("alice", "read-only");
    alice = await enter("alice");
    await upload(alice, confirmed, different, { status: 409, code: "file_exists", ui: "原文件已保留" });
    await upload(alice, target, different, { status: 503, code: "workspace_read_only", ui: "保存失败：Workspace 为只读" });
    await alice.context().close();
    alice = await enter("alice");
    await preserve(alice, different, bob);
    await alice.context().close();

    docker("rm", "-fv", prefix + "-alice");
    await start("alice", "regular");
    alice = await enter("alice");
    await upload(alice, target, different, saved);
    disk("alice", { ...before, [target]: different });
    await alice.context().close();
    rmSync(join(workspace("alice"), target));

    docker("rm", "-fv", prefix + "-alice");
    await start("alice", "interrupt");
    alice = await enter("alice");
    await upload(alice, confirmed, different, { status: 409, code: "file_exists", ui: "原文件已保留" });
    await upload(alice, target, interrupted, {
        status: 502, ui: "未收到导入回执",
        async interrupt() {
            await until(() => existsSync(join(root, "alice", "partial-write")), "No staged write to interrupt");
            execAlice("node", volumeTool, "partial");
            assert.equal(existsSync(join(workspace("alice"), target)), false);
            docker("kill", prefix + "-alice");
        },
    });
    await alice.context().close();
    docker("rm", "-fv", prefix + "-alice");
    await start("alice", "interrupt");
    alice = await enter("alice");
    await preserve(alice, interrupted, bob);
    await upload(alice, target, interrupted, saved);
    disk("alice", { ...before, [target]: interrupted });
    console.log("BEN-05-03: three fault responses, original/neighbor/Bob hashes, no staging after reopen, and successful retries verified");
}

try {
    const bob = await enter("bob", "regular");
    await upload(bob, confirmed, neighbor, saved);
    await lookup(bob, confirmed, neighbor, 200);
    disk("bob", { [confirmed]: neighbor });
    console.log("Single-member native import smoke passed");
    if (process.env.BENTO_PDF_FAILURE_SMOKE !== "1") await runFaults(bob);
} catch (error) {
    // Playwright failures may contain ticket-bearing navigation URLs.
    console.error(error.name, error.stack?.split("\n").filter(line => /^\s+at /.test(line)).join("\n"));
    process.exitCode = 1;
} finally {
    await browser.close();
}
