import { createHash } from "node:crypto";
import { open, readFile, readdir, realpath } from "node:fs/promises";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

const [workspaceMount, evidencePath] = process.argv.slice(2);
if (!workspaceMount || !evidencePath || workspaceMount === "--help") {
    console.log(
        "Usage: BENTO_A02_DSH_URL=<native-launch-url> node scripts/acceptance/ben-a02-limits.mjs <empty-workspace-mount> <new-evidence.json>",
    );
    process.exit(workspaceMount === "--help" ? 0 : 2);
}

const evidence = { scenario: "BEN-05-06", result: "failed", checks: [] };
let output;
let stage = "configuration";
function check(condition, message) {
    if (!condition)
        throw Object.assign(new Error(message), { evidenceMessage: message });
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
    const workspace = await realpath(workspaceMount);
    check(
        (await readdir(workspace)).length === 0,
        "Use an empty, isolated Workspace mount",
    );
    const launch = new URL(process.env.BENTO_A02_DSH_URL);
    const local = ["127.0.0.1", "localhost", "[::1]"].includes(launch.hostname);
    check(
        (launch.protocol === "https:" ||
            (local && launch.protocol === "http:")) &&
            launch.pathname === "/" &&
            launch.searchParams.has("token") &&
            !launch.username &&
            !launch.password,
        "Use an authorized native DSH launch URL",
    );
    const session = await fetch(launch, {
        redirect: "manual",
        signal: AbortSignal.timeout(10000),
    });
    const cookie = session.headers
        .getSetCookie()
        .filter((value) => value.startsWith("dsh-auth-"))
        .map((value) => value.split(";", 1)[0])
        .join("; ");
    check(
        session.status === 303 && cookie,
        "Native login did not issue a DSH browser session",
    );
    await session.body?.cancel();
    const endpoint = launch.origin + "/api/bento/workspace-pdf";
    const get = () =>
        fetch(endpoint + "/limits", {
            headers: { Cookie: cookie, Connection: "close" },
            signal: AbortSignal.timeout(10000),
        });
    const post = (name, body) =>
        fetch(endpoint + "?" + new URLSearchParams({ name }), {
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
    }

    stage = "configured limits and single-file boundary";
    const limitsResponse = await get();
    check(limitsResponse.ok, "Could not read the server limits");
    const limits = await limitsResponse.json();
    check(
        limits.maxBytes === 256 * 1024 &&
            limits.workspaceQuotaBytes === 1024 * 1024 &&
            limits.maxInFlight === 1,
        "Unexpected small-scale acceptance limits",
    );
    evidence.limits = limits;
    const maximum = pdf(limits.maxBytes, "single-file boundary");
    const small = pdf(594, "small file");
    await accepted(
        await post("boundary.pdf", maximum),
        "boundary.pdf",
        maximum,
    );
    await rejected(
        await post(
            "over-file.pdf",
            pdf(limits.maxBytes + 1, "one byte beyond"),
        ),
        413,
        "file_too_large",
    );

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
        check(inFlight, "The first request did not reach the in-flight state");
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
    await rejected(
        await post("boundary.pdf", pdf(limits.maxBytes, "different content")),
        409,
        "file_exists",
    );

    stage = "near-quota rejection and file inventory";
    for (const name of ["fill-one.pdf", "fill-two.pdf"])
        await accepted(await post(name, maximum), name, maximum);
    const padding = pdf(
        limits.workspaceQuotaBytes - 3 * maximum.length - small.length - 1,
        "quota fill",
    );
    await accepted(
        await post("fill-three.pdf", padding),
        "fill-three.pdf",
        padding,
    );
    await rejected(
        await post("over-quota.pdf", small),
        507,
        "workspace_quota_exceeded",
    );
    const entries = (await readdir(workspace)).sort();
    check(
        JSON.stringify(entries) === JSON.stringify([...written.keys()].sort()),
        "Unexpected files or staging remain",
    );
    let used = 0;
    for (const [name, source] of written) {
        const saved = await readFile(join(workspace, name));
        check(
            digest(saved) === digest(source),
            "An original or accepted file changed",
        );
        used += saved.length;
    }
    check(
        limits.workspaceQuotaBytes - used === 1,
        "Final Workspace usage is incorrect",
    );
    const final = await get();
    check(
        final.ok && !(await final.json()).inFlight,
        "An in-flight import remained after completion",
    );
    evidence.usage = {
        bytes: used,
        remaining: 1,
        files: entries.length,
        staging: 0,
    };
    evidence.result = "passed";
    console.log(
        "PDF limits passed: boundary, over-size, in-flight, name conflict, and quota.",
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
    if (output) {
        await output.writeFile(JSON.stringify(evidence, null, 2) + "\n");
        await output.close();
    }
}
