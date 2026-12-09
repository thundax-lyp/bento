import { createHash } from "node:crypto";
import { lstat, open, readFile, readdir, realpath } from "node:fs/promises";
import { basename, isAbsolute, join, relative, resolve, sep } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const usage = `Usage:
  node scripts/acceptance/ben-a02-pdf.mjs probe <config.json> <new-evidence.json>
  node scripts/acceptance/ben-a02-pdf.mjs import <config.json> <new-evidence.json>
  node scripts/acceptance/ben-a02-pdf.mjs verify-readback <config.json> <new-evidence.json>

Probe uses a dedicated DSH 0.2.2-rc.5 Web instance with fresh DSH Home and Workspace.
Supply the native launch URL via BENTO_A02_DSH_URL, never in the config.
Mount the DSH Home and /workspace for local read-only observation by this script.
Use the parent process or container logs to establish the exact DSH version.
Probe success records what the browser uploaded and where the bytes landed.
A Workspace import is marked blocked if only the attachment store receives the PDF.
Import uses the Bento sandbox PDF control. Set conflictingPdf to a second small
PDF to verify same-name rejection and preservation of the original.

Readback uses importEvidence from a successful Workspace import and a fresh,
independently observed reopened mount. Provide the same workspaceId and pvcUid,
a new instanceId, and lifecycle set to stop or release. It verifies the saved
relative path and SHA-256. The caller collects operation and write-fencing evidence.
`;

const [mode, configPath, evidencePath] = process.argv.slice(2);
if (mode === "--help") {
    process.stdout.write(usage);
    process.exit(0);
}
if (
    !["probe", "import", "verify-readback"].includes(mode) ||
    !configPath ||
    !evidencePath
) {
    process.stderr.write(usage);
    process.exit(2);
}

const evidence = {
    scenario: "BEN-A02",
    mode,
    startedAt: new Date().toISOString(),
    result: "failed",
};
let stage = "configuration";
let output;

function assert(condition, reason) {
    if (!condition)
        throw Object.assign(new Error(reason), { acceptanceReason: reason });
}

function sha256(bytes) {
    return createHash("sha256").update(bytes).digest("hex");
}

function within(root, path) {
    const name = relative(root, path);
    return (
        name !== "" &&
        name !== ".." &&
        !name.startsWith(".." + sep) &&
        !isAbsolute(name)
    );
}

async function matchingFiles(root, bytes, digest, dir = root) {
    const matches = [];
    for (const entry of await readdir(dir, { withFileTypes: true })) {
        const path = join(dir, entry.name);
        if (entry.isDirectory()) {
            matches.push(...(await matchingFiles(root, bytes, digest, path)));
        } else if (
            entry.isFile() &&
            (await lstat(path)).size === bytes &&
            sha256(await readFile(path)) === digest
        ) {
            matches.push(relative(root, path));
        }
    }
    return matches.sort();
}

async function waitForCopies(root, bytes, digest) {
    for (let trial = 0; trial < 50; trial += 1) {
        const paths = await matchingFiles(root, bytes, digest);
        if (paths.length) return paths;
        await delay(100);
    }
    return [];
}

function binding(value) {
    for (const key of ["workspaceId", "pvcUid", "instanceId"]) {
        assert(
            typeof value?.[key] === "string" &&
                /^[A-Za-z0-9_-]+$/.test(value[key]),
            `Missing or invalid ${key}`,
        );
    }
    return {
        workspaceId: value.workspaceId,
        pvcUid: value.pvcUid,
        instanceId: value.instanceId,
    };
}

async function probe(config) {
    const workspace = await realpath(config.workspaceMount);
    const home = await realpath(config.dshHomeMount);
    assert(
        workspace !== home &&
            !within(workspace, home) &&
            !within(home, workspace),
        "Use separate observation mounts for the Workspace and DSH Home",
    );
    const inputPath = await realpath(config.pdf);
    assert(
        !within(workspace, inputPath) && !within(home, inputPath),
        "Keep the source PDF outside both mounts",
    );
    const file = await lstat(inputPath);
    assert(
        file.isFile() && file.size > 0 && file.size <= 64 * 1024,
        "Use a small PDF of at most 64 KiB",
    );
    const input = await readFile(inputPath);
    const name = basename(inputPath);
    assert(
        name.endsWith(".pdf") && input.subarray(0, 5).toString() === "%PDF-",
        "Use a PDF fixture",
    );
    const source = { name, bytes: input.length, sha256: sha256(input) };
    evidence.source = source;
    assert(
        (await readdir(workspace)).length === 0,
        "Start with an empty Workspace",
    );
    assert(
        (await matchingFiles(home, source.bytes, source.sha256)).length === 0,
        "The DSH Home already contains this test PDF",
    );

    const launch = new URL(process.env.BENTO_A02_DSH_URL);
    const loopback = ["127.0.0.1", "localhost", "[::1]"].includes(
        launch.hostname,
    );
    assert(
        (launch.protocol === "https:" ||
            (launch.protocol === "http:" && loopback)) &&
            launch.pathname === "/" &&
            launch.searchParams.has("token") &&
            !launch.username &&
            !launch.password,
        "Use the trusted native DSH launch URL",
    );
    const { chromium } = await import(
        pathToFileURL(resolve(config.playwrightModule)).href
    );
    const browser = await chromium.launch({
        executablePath: config.chromiumPath,
        headless: config.headless ?? true,
    });
    try {
        const context = await browser.newContext({ locale: "en-US" });
        const page = await context.newPage();
        page.setDefaultTimeout(config.timeoutMs ?? 30_000);
        stage = "native DSH Web login";
        await page.goto(launch.href);
        await page.waitForURL(
            (url) =>
                url.origin === launch.origin &&
                !url.search &&
                url.pathname === "/",
        );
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

        stage = "select /workspace in the native directory picker";
        await page
            .getByRole("button", { name: "Add workspace", exact: true })
            .click();
        const picker = page.getByRole("dialog", {
            name: "Select Workspace Directory",
        });
        await picker.getByRole("button", { name: "Edit path" }).click();
        await picker
            .getByRole("textbox", { name: "Edit path" })
            .fill("/workspace");
        await page.keyboard.press("Enter");
        await picker.getByRole("button", { name: "Open", exact: true }).click();
        await picker.waitFor({ state: "hidden" });
        stage = "confirm persisted /workspace and ready composer";
        await page
            .locator('[data-composer-input][contenteditable="true"]')
            .first()
            .waitFor();
        const registry = JSON.parse(
            await readFile(join(home, "storages", "workspace.json"), "utf8"),
        );
        assert(
            Object.values(registry.tables.workspaces).some(
                (item) =>
                    item.cwd === "/workspace" || item.path === "/workspace",
            ),
            "DSH did not persist the selected /workspace directory",
        );
        evidence.selectedWorkspace = "/workspace";
        if (mode === "import") {
            await importPdf(page, config, workspace, source, input);
            return;
        }

        stage = "upload PDF from native browser composer";
        let uploadStatus;
        context.on("response", (response) => {
            if (
                new URL(response.url()).pathname ===
                    "/api/session/uploadFileBinary" &&
                response.request().method() === "POST"
            )
                uploadStatus = response.status();
        });
        await page.locator("input[type=file]").setInputFiles({
            name,
            mimeType: "application/pdf",
            buffer: input,
        });
        await page
            .getByRole("group", { name: "Pending attachments" })
            .getByTitle(name, { exact: true })
            .waitFor();
        evidence.browser = { stagedAttachmentVisible: true };

        stage = "compare uploaded bytes with mounted files";
        const [attachmentCopies, workspaceCopies] = await Promise.all([
            waitForCopies(home, source.bytes, source.sha256),
            waitForCopies(workspace, source.bytes, source.sha256),
        ]);
        assert(
            attachmentCopies.length > 0 || workspaceCopies.length > 0,
            "No saved copy matches the PDF",
        );
        if (uploadStatus !== undefined) {
            assert(
                uploadStatus === 200,
                "Native upload returned a failing HTTP status",
            );
            evidence.browser.uploadHttpStatus = uploadStatus;
        }
        evidence.dshHomeCopies = attachmentCopies.map((path) => ({
            relativePath: path,
            sha256: source.sha256,
        }));
        evidence.workspaceImport =
            workspaceCopies.length === 1
                ? {
                      result: "passed",
                      relativePath: workspaceCopies[0],
                      sha256: source.sha256,
                  }
                : {
                      result: "blocked",
                      reason: "No unique matching file under /workspace",
                  };
        if (evidence.workspaceImport.result === "passed" && config.binding)
            evidence.binding = binding(config.binding);
    } finally {
        await browser.close();
    }
}

async function importPdf(page, config, workspace, source, input) {
    stage = "import PDF using Bento Workspace control";
    const field = page.getByLabel("选择要导入 Workspace 的 PDF");
    const notice = page.locator("[data-bento-pdf-status]");
    async function submit(bytes) {
        const response = page.waitForResponse(
            (item) =>
                new URL(item.url()).pathname === "/api/bento/workspace-pdf" &&
                item.request().method() === "POST",
        );
        response.catch(() => {});
        await field.setInputFiles({
            name: source.name,
            mimeType: "application/pdf",
            buffer: bytes,
        });
        return response;
    }
    const response = await submit(input);
    assert(
        response.status() === 201,
        `Workspace import returned HTTP ${response.status()}`,
    );
    const receipt = await response.json();
    const expectedPath = "/workspace/" + source.name;
    assert(
        receipt.path === expectedPath &&
            receipt.sha256 === source.sha256 &&
            receipt.bytes === source.bytes,
        "Import receipt differs from the selected PDF",
    );
    await notice.filter({ hasText: expectedPath }).waitFor();
    const saved = join(workspace, source.name);
    assert(
        (await realpath(saved)) === saved &&
            sha256(await readFile(saved)) === source.sha256,
        "The saved Workspace PDF differs from the source",
    );
    evidence.workspaceImport = {
        result: "passed",
        relativePath: source.name,
        sha256: source.sha256,
    };
    evidence.browser = {
        uploadHttpStatus: response.status(),
        savedPath: receipt.path,
    };
    if (config.binding) evidence.binding = binding(config.binding);
    if (!config.conflictingPdf) return;
    stage = "reject conflicting PDF name and preserve original";
    const conflict = await readFile(config.conflictingPdf);
    assert(
        conflict.length <= 64 * 1024 &&
            conflict.subarray(0, 5).toString() === "%PDF-" &&
            sha256(conflict) !== source.sha256,
        "Supply a different small PDF for the conflict check",
    );
    const rejected = await submit(conflict);
    assert(
        rejected.status() === 409,
        "Expected HTTP 409 for the same file name",
    );
    await notice.filter({ hasText: "原文件已保留" }).waitFor();
    assert(
        sha256(await readFile(saved)) === source.sha256,
        "The existing PDF changed after conflict",
    );
    evidence.conflict = {
        uploadHttpStatus: rejected.status(),
        originalSha256: source.sha256,
    };
}

async function verifyReadback(config) {
    stage = "check original import and reopened binding";
    const prior = JSON.parse(await readFile(config.importEvidence, "utf8"));
    assert(
        prior.scenario === "BEN-A02" &&
            prior.result === "passed" &&
            prior.workspaceImport?.result === "passed",
        "An observed Workspace import is required for readback",
    );
    assert(
        ["stop", "release"].includes(config.lifecycle),
        "Specify the completed stop or release operation",
    );
    const original = binding(prior.binding);
    const reopened = binding(config.binding);
    assert(
        original.workspaceId === reopened.workspaceId &&
            original.pvcUid === reopened.pvcUid,
        "Workspace or PVC identity changed after reopening",
    );
    assert(
        original.instanceId !== reopened.instanceId,
        "Readback requires a new environment instance",
    );

    stage = "read and hash original path on reopened mount";
    const root = await realpath(config.workspaceMount);
    const saved = prior.workspaceImport.relativePath;
    assert(
        typeof saved === "string" && !isAbsolute(saved),
        "Expected a Workspace-relative path",
    );
    const file = resolve(root, saved);
    assert(
        within(root, file) && (await realpath(file)) === file,
        "Saved path escapes the mount or crosses a symlink",
    );
    const info = await lstat(file);
    assert(
        info.isFile() &&
            info.size === prior.source.bytes &&
            info.size <= 64 * 1024,
        "Reopened file size differs",
    );
    const digest = sha256(await readFile(file));
    assert(
        digest === prior.source.sha256 &&
            digest === prior.workspaceImport.sha256,
        "Reopened file digest differs",
    );
    evidence.readback = {
        lifecycle: config.lifecycle,
        relativePath: saved,
        sha256: digest,
        binding: reopened,
    };
}

try {
    output = await open(evidencePath, "wx", 0o600);
    const config = JSON.parse(await readFile(configPath, "utf8"));
    if (mode === "probe" || mode === "import") await probe(config);
    else await verifyReadback(config);
    evidence.result = "passed";
    process.stdout.write(
        mode !== "verify-readback"
            ? `PDF browser check passed; Workspace import ${evidence.workspaceImport.result}\n`
            : "Reopened Workspace path and PDF digest match\n",
    );
} catch (error) {
    evidence.failure = {
        stage,
        reason:
            error?.acceptanceReason ??
            "Browser, configuration or filesystem operation failed",
    };
    process.stderr.write(`FAIL ${stage}: ${evidence.failure.reason}\n`);
    process.exitCode = 1;
} finally {
    evidence.finishedAt = new Date().toISOString();
    if (output) {
        try {
            await output.writeFile(JSON.stringify(evidence, null, 2) + "\n");
        } finally {
            await output.close();
        }
    }
}
