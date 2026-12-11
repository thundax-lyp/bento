import { createHash } from "node:crypto";
import { open, readFile, readdir, realpath } from "node:fs/promises";
import { pathToFileURL } from "node:url";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

const args = process.argv.slice(2);
const joint = args[0] === "--kubernetes";
if (joint) args.shift();
const [workspaceMount, evidencePath, playwrightModule] = args;
if (!workspaceMount || !evidencePath || workspaceMount === "--help") {
    console.log(
        "Usage: BENTO_A02_DSH_URL=<native-launch-url> node scripts/acceptance/ben-a02-limits.mjs <empty-workspace-mount> <new-evidence.json> [playwright-module]",
    );
    console.log(
        "Usage: node scripts/acceptance/ben-a02-limits.mjs --kubernetes <observer-config.json> <new-evidence.json> <playwright-module>",
    );
    process.exit(workspaceMount === "--help" ? 0 : 2);
}

const evidence = { scenario: "BEN-05-06", result: "failed", checks: [] };
let output;
let browser;
let kubernetes;
let stage = "configuration";
function check(condition, message) {
    if (!condition)
        throw Object.assign(new Error(message), { evidenceMessage: message });
}
function expectedBytes(name, fallback) {
    const raw = process.env[name] || String(fallback);
    const value = Number(raw);
    check(
        /^[1-9][0-9]*$/.test(raw) &&
            Number.isSafeInteger(value) &&
            value < Number.MAX_SAFE_INTEGER,
        `${name} must be a positive byte count`,
    );
    return value;
}
const digest = (bytes) => createHash("sha256").update(bytes).digest("hex");

function pdf(size, label) {
    let header = "%PDF-1.4\n";
    const offsets = [];
    const objects = [
        "<< /Type /Catalog /Pages 2 0 R >>",
        "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
    ];
    for (const [index, value] of objects.entries()) {
        offsets.push(header.length);
        header += `${index + 1} 0 obj\n${value}\nendobj\n`;
    }
    const ending = (xref) =>
        `xref\n0 4\n0000000000 65535 f \n${offsets
            .map((offset) => `${String(offset).padStart(10, "0")} 00000 n \n`)
            .join("")}` +
        `trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
    let padding = size - header.length - ending(header.length).length;
    padding = size - header.length - ending(header.length + padding).length;
    const comment = `%${label}`.padEnd(padding - 1, " ") + "\n";
    const bytes = Buffer.from(
        header + comment + ending(header.length + padding),
    );
    check(bytes.length === size, "PDF fixture has an incorrect size");
    return bytes;
}

try {
    output = await open(evidencePath, "wx", 0o600);
    kubernetes = joint
        ? await (
              await import("./ben-a02-limits-kubernetes.mjs")
          ).kubernetesLimitsConfig(workspaceMount)
        : undefined;
    check(!joint || playwrightModule, "Kubernetes mode requires Playwright");
    const workspace = joint ? undefined : await realpath(workspaceMount);
    if (!joint)
        check(
            (await readdir(workspace)).length === 0,
            "Use an empty, isolated Workspace mount",
        );
    const launch = joint ? undefined : new URL(process.env.BENTO_A02_DSH_URL);
    if (!joint) {
        const local = ["127.0.0.1", "localhost", "[::1]"].includes(
            launch.hostname,
        );
        check(
            (launch.protocol === "https:" ||
                (local && launch.protocol === "http:")) &&
                launch.pathname === "/" &&
                launch.searchParams.has("token") &&
                !launch.username &&
                !launch.password,
            "Use an authorized native DSH launch URL",
        );
    }
    let cookie;
    let connected;
    let page;
    if (playwrightModule) {
        stage = "native DSH Web login and Workspace selection";
        check(
            joint || launch.protocol === "https:",
            "Use HTTPS for browser verification",
        );
        const { chromium } = await import(
            pathToFileURL(resolve(playwrightModule)).href
        );
        const certificatePin = process.env.BENTO_A02_CHROMIUM_SPKI;
        browser = await chromium.launch({
            executablePath: process.env.BENTO_A02_CHROMIUM_PATH,
            proxy: kubernetes?.proxy,
            args: [
                ...(certificatePin
                    ? [
                          "--ignore-certificate-errors-spki-list=" +
                              certificatePin,
                      ]
                    : []),
            ],
        });
        evidence.browser = { version: browser.version() };
        const context = await browser.newContext({
            locale: "en-US",
            ignoreHTTPSErrors: joint,
        });
        page = await context.newPage();
        page.setDefaultTimeout(15_000);
        stage = joint
            ? "portal OIDC, Gateway and Kubernetes binding"
            : "native DSH Web login";
        if (joint) {
            connected = await kubernetes.enter(context, page);
            evidence.kubernetes = connected.binding;
        } else {
            await page.goto(launch.href);
            await page.waitForURL(launch.origin + "/");
        }
        const preview = page.getByRole("button", {
            name: "Continue",
            exact: true,
        });
        try {
            await preview.click({ timeout: 5000 });
        } catch (error) {
            if (error.name !== "TimeoutError" || (await preview.isVisible()))
                throw error;
        }
        stage = "wait for the import control in the native composer";
        const importButton = page.getByRole("button", {
            name: "导入 PDF",
            exact: true,
        });
        const defaultWorkspace = page
            .getByText("Default workspace", {
                exact: true,
            })
            .first();
        await importButton.or(defaultWorkspace).first().waitFor();
        if (!(await importButton.isVisible())) await defaultWorkspace.click();
        await importButton.waitFor();
        if (!joint) {
            cookie = (await context.cookies(launch.origin))
                .filter(({ name }) => name.startsWith("dsh-auth-"))
                .map(({ name, value }) => name + "=" + value)
                .join("; ");
            check(
                cookie,
                "Native login did not establish a DSH browser session",
            );
        }
    } else {
        const session = await fetch(launch, {
            redirect: "manual",
            signal: AbortSignal.timeout(10000),
        });
        cookie = session.headers
            .getSetCookie()
            .filter((value) => value.startsWith("dsh-auth-"))
            .map((value) => value.split(";", 1)[0])
            .join("; ");
        check(
            session.status === 303 && cookie,
            "Native login did not issue a DSH browser session",
        );
        await session.body?.cancel();
    }
    const endpoint =
        (connected?.origin ?? launch.origin) + "/api/bento/workspace-pdf";
    async function browserRequest(url, bytes) {
        const result = await page.evaluate(
            async ({ url, base64 }) => {
                const response = await fetch(
                    url,
                    base64 === null
                        ? {}
                        : {
                              method: "POST",
                              headers: { "Content-Type": "application/pdf" },
                              body: Uint8Array.from(atob(base64), (char) =>
                                  char.charCodeAt(0),
                              ),
                          },
                );
                return { status: response.status, text: await response.text() };
            },
            { url, base64: bytes?.toString("base64") ?? null },
        );
        return new Response(result.text, { status: result.status });
    }
    const get = () =>
        joint
            ? browserRequest(endpoint + "/limits")
            : fetch(endpoint + "/limits", {
                  headers: { Cookie: cookie, Connection: "close" },
                  signal: AbortSignal.timeout(10000),
              });
    const post = (name, body) =>
        joint
            ? browserRequest(
                  endpoint + "?" + new URLSearchParams({ name }),
                  body,
              )
            : fetch(endpoint + "?" + new URLSearchParams({ name }), {
                  method: "POST",
                  headers: {
                      Cookie: cookie,
                      Connection: "close",
                      "Content-Type": "application/pdf",
                  },
                  body,
                  duplex: "half",
                  signal: AbortSignal.timeout(10000),
              });
    async function rejected(response, status, code) {
        check(
            response.status === status && (await response.json()).code === code,
            `Expected HTTP ${status} ${code}`,
        );
        evidence.checks.push({ status, code });
    }
    async function choosePdf(name, bytes) {
        await page
            .getByRole("button", { name: "导入 PDF", exact: true })
            .and(page.locator("button:enabled"))
            .waitFor();
        await page.getByLabel("选择要导入 Workspace 的 PDF").setInputFiles({
            name,
            mimeType: "application/pdf",
            buffer: bytes,
        });
    }
    async function browserUpload(name, bytes, message) {
        const [response] = await Promise.all([
            page.waitForResponse(
                (item) =>
                    new URL(item.url()).pathname ===
                        "/api/bento/workspace-pdf" &&
                    item.request().method() === "POST" &&
                    new URL(item.url()).searchParams.get("name") === name,
            ),
            choosePdf(name, bytes),
        ]);
        await notice(message);
        return { status: response.status(), json: () => response.json() };
    }
    async function notice(message) {
        await page
            .locator("[data-bento-pdf-status]")
            .getByText(message, { exact: true })
            .waitFor();
    }
    async function inventory(directory = workspace, prefix = "") {
        if (joint) return connected.inventory();
        const entries = await readdir(directory, { withFileTypes: true });
        const records = [];
        for (const entry of entries.sort((a, b) =>
            a.name.localeCompare(b.name),
        )) {
            const path = join(directory, entry.name);
            const name = prefix + entry.name;
            if (entry.isDirectory()) {
                records.push({ name, directory: true });
                records.push(...(await inventory(path, name + "/")));
            } else {
                check(entry.isFile(), "Workspace contains a non-regular entry");
                const bytes = await readFile(path);
                records.push({
                    name,
                    bytes: bytes.length,
                    sha256: digest(bytes),
                });
            }
        }
        return records;
    }
    async function assertIdle() {
        const response = await get();
        check(
            response.ok && !(await response.json()).inFlight,
            "An in-flight import remained after completion",
        );
    }
    const written = new Map();
    async function accepted(response, name, bytes) {
        check(
            response.status === 201,
            `Expected HTTP 201, received ${response.status}`,
        );
        const receipt = await response.json();
        check(
            receipt.path === "/workspace/" + name &&
                receipt.bytes === bytes.length &&
                receipt.sha256 === digest(bytes),
            "Save receipt does not match the input PDF",
        );
        written.set(name, bytes);
        evidence.checks.push({ status: response.status, ...receipt });
    }

    stage = "configured limits and single-file boundary";
    const limitsResponse = await get();
    check(limitsResponse.ok, "Could not read the server limits");
    const limits = await limitsResponse.json();
    check(
        limits.maxBytes ===
            expectedBytes(
                "BENTO_A02_EXPECT_PDF_MAX_BYTES",
                (joint ? 512 : 256) * 1024,
            ) &&
            limits.workspaceQuotaBytes ===
                expectedBytes(
                    "BENTO_A02_EXPECT_PDF_WORKSPACE_QUOTA_BYTES",
                    (joint ? 2 : 1) * 1024 * 1024,
                ) &&
            limits.maxInFlight === 1,
        "Effective PDF limits differ from the acceptance configuration",
    );
    evidence.limits = limits;
    const baseline = await inventory();
    check(
        baseline.every(
            (entry) => entry.directory && !entry.name.startsWith(".bento-pdf-"),
        ),
        "Workspace is not empty of files or has import staging",
    );
    const maximum = pdf(limits.maxBytes, "single-file boundary");
    const small = pdf(594, "small file");
    const oversized = pdf(limits.maxBytes + 1, "one byte beyond");
    if (page) {
        const label = `单文件 ${limits.maxBytes / 1024} KiB · Workspace ${limits.workspaceQuotaBytes / 1024 ** 2} MiB · 同时 1 个`;
        await page.getByText(label, { exact: true }).waitFor();
        evidence.browser.limitsText = label;
        await accepted(
            await browserUpload(
                "boundary.pdf",
                maximum,
                "已保存到 /workspace/boundary.pdf",
            ),
            "boundary.pdf",
            maximum,
        );
        const before = await inventory();
        const oversizedRequests = [];
        page.on("request", (request) => {
            if (
                request.method() === "POST" &&
                new URL(request.url()).searchParams.get("name") ===
                    "over-file.pdf"
            )
                oversizedRequests.push(request);
        });
        await choosePdf("over-file.pdf", oversized);
        await notice("该 PDF 超出单文件导入上限。");
        check(
            oversizedRequests.length === 0,
            "Browser posted an oversized PDF",
        );
        check(
            JSON.stringify(await inventory()) === JSON.stringify(before),
            "Browser size rejection changed the Workspace",
        );
        evidence.browser.oversized = { bytes: oversized.length, posts: 0 };
    } else {
        await accepted(
            await post("boundary.pdf", maximum),
            "boundary.pdf",
            maximum,
        );
    }
    const beforeServerRejection = await inventory();
    await rejected(
        await post("over-file.pdf", oversized),
        413,
        "file_too_large",
    );

    check(
        JSON.stringify(await inventory()) ===
            JSON.stringify(beforeServerRejection),
        "Server size rejection changed the Workspace",
    );
    if (!joint) {
        stage = "second import while the first body is paused";
        let controller;
        const body = new ReadableStream({
            start(value) {
                controller = value;
                value.enqueue(small.subarray(0, 64));
            },
        });
        const first = post("held.pdf", body);
        first.catch(() => {});
        try {
            let inFlight = false;
            for (let attempt = 0; attempt < 40; attempt += 1) {
                const response = await get();
                if (response.ok && (await response.json()).inFlight) {
                    inFlight = true;
                    break;
                }
                await delay(50);
            }
            check(
                inFlight,
                "The first request did not reach the in-flight state",
            );
            evidence.inFlight = { whileBodyPaused: true };
            await rejected(
                await post("second.pdf", small),
                409,
                "import_in_progress",
            );
        } finally {
            controller.enqueue(small.subarray(64));
            controller.close();
        }
        await accepted(await first, "held.pdf", small);
    }
    stage = "same-name conflict and retry with renamed PDF";
    const different = pdf(594, "different content");
    if (page) {
        const before = await inventory();
        await rejected(
            await browserUpload(
                "boundary.pdf",
                different,
                "同名文件已存在。原文件已保留，请改名后重试。",
            ),
            409,
            "file_exists",
        );
        check(
            JSON.stringify(await inventory()) === JSON.stringify(before),
            "Conflict changed the Workspace",
        );
        await assertIdle();
        await accepted(
            await browserUpload(
                "renamed.pdf",
                different,
                "已保存到 /workspace/renamed.pdf",
            ),
            "renamed.pdf",
            different,
        );
        evidence.browser.rename = {
            original: before.find(({ name }) => name === "boundary.pdf"),
            renamed: {
                name: "renamed.pdf",
                bytes: different.length,
                sha256: digest(different),
            },
        };
    } else {
        await rejected(
            await post("boundary.pdf", different),
            409,
            "file_exists",
        );
    }

    stage = "near-quota rejection and file inventory";
    let remaining =
        limits.workspaceQuotaBytes -
        [...written.values()].reduce(
            (total, bytes) => total + bytes.length,
            0,
        ) -
        1;
    check(
        remaining >= small.length,
        "Test quota must leave room for the quota fixture after the earlier cases",
    );
    for (let index = 1; remaining > 0; index++) {
        let size = Math.min(remaining, limits.maxBytes);
        if (remaining > size && remaining - size < small.length)
            size = remaining - small.length;
        check(
            size >= small.length,
            "Test file limit must accommodate the quota fixture",
        );
        const name = `fill-${index}.pdf`;
        const fixture = pdf(size, "quota fill");
        await accepted(await post(name, fixture), name, fixture);
        remaining -= size;
    }
    const beforeQuota = await inventory();
    await rejected(
        page
            ? await browserUpload(
                  "over-quota.pdf",
                  small,
                  `Workspace 导入额度不足，上限为 ${limits.workspaceQuotaBytes} 字节。`,
              )
            : await post("over-quota.pdf", small),
        507,
        "workspace_quota_exceeded",
    );
    const afterQuota = await inventory();
    check(
        JSON.stringify(afterQuota) === JSON.stringify(beforeQuota),
        "Quota rejection changed files or left temporary data",
    );
    const directories = afterQuota.filter(({ directory }) => directory);
    check(
        JSON.stringify(directories) === JSON.stringify(baseline),
        "Unexpected directories or staging remain",
    );
    const files = afterQuota.filter(({ directory }) => !directory);
    const entries = files.map(({ name }) => name).sort();
    check(
        JSON.stringify(entries) === JSON.stringify([...written.keys()].sort()),
        "Unexpected files or staging remain",
    );
    let used = 0;
    for (const { name, bytes, sha256 } of files) {
        const source = written.get(name);
        check(
            bytes === source.length && sha256 === digest(source),
            "An original or accepted file changed",
        );
        used += bytes;
    }
    check(
        limits.workspaceQuotaBytes - used === 1,
        "Final Workspace usage is incorrect",
    );
    await assertIdle();
    evidence.inFlight ??= {};
    evidence.inFlight.afterCompletion = false;
    evidence.usage = {
        bytes: used,
        remaining: 1,
        files: entries.length,
        staging: 0,
    };
    evidence.quotaRejection = { beforeBytes: used, afterBytes: used };
    if (joint) {
        stage = "final Kubernetes binding";
        await connected.verifyBinding();
        evidence.kubernetes.bindingUnchanged = true;
    }
    evidence.result = "passed";
    console.log(
        joint
            ? "Kubernetes PDF limits passed: boundary, over-size, name conflict, and quota."
            : "PDF limits passed: boundary, over-size, in-flight, name conflict, and quota.",
    );
} catch (error) {
    evidence.failure = {
        stage,
        reason:
            error.evidenceMessage ??
            "Configuration, transport or filesystem operation failed",
    };
    console.error(`FAIL ${stage}: ${evidence.failure.reason}`);
    process.exitCode = 1;
} finally {
    await browser?.close();
    kubernetes?.close();
    if (output) {
        await output.writeFile(JSON.stringify(evidence, null, 2) + "\n");
        await output.close();
    }
}
