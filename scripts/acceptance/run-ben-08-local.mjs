import { execFile, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { mkdtemp, readdir, readFile, stat } from "node:fs/promises";
import { createRequire } from "node:module";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { parseEnv, promisify } from "node:util";
import { startProviderFault } from "./fixtures/local-provider-fault.mjs";

const [provider] = process.argv.slice(2);
if (!["embed", "openshell"].includes(provider))
    throw new Error("Specify embed or openshell");
const embed = provider === "embed";
const execute = promisify(execFile);
const root = fileURLToPath(new URL("../../", import.meta.url));
const storage = resolve(required("BENTO_LOCAL_WORKSPACE_DATA"));
const state = await mkdtemp(join(storage, "portal-" + provider + "-"));
const socket = join(state, "bridge.sock");
required("BENTO_AUTH_TEST_DATABASE_URL");
required("BENTO_TEST_PLAYWRIGHT_MODULE");

function required(key) {
    const value = process.env[key];
    if (!value) throw new Error(key + " is required");
    return value;
}

function digest(owner) {
    return createHash("sha256").update(JSON.stringify(owner)).digest("hex");
}

async function embedKey() {
    const { stdout } = await execute(
        "limactl",
        [
            "shell",
            "--workdir",
            "/srv/e2b-embed",
            "e2b-embed",
            "docker",
            "compose",
            "exec",
            "-T",
            "ready",
            "cat",
            "/run/e2b/sdk.env",
        ],
        { timeout: 20000 },
    );
    const { E2B_API_KEY: key } = parseEnv(stdout);
    if (!key)
        throw new Error("Local Embed did not provide development credentials");
    return key;
}

const env = {
    ...process.env,
    BENTO_LOCAL_PROVIDER_SOCKET: socket,
    BENTO_ENV_DOMAIN: "env.test",
    BENTO_DSH_PORT: "3000",
    BENTO_SANDBOX_TEMPLATE: embed
        ? process.env.BENTO_TEST_EMBED_TEMPLATE || "base"
        : "openshell-local-dsh",
    BENTO_PDF_MAX_BYTES:
        process.env.BENTO_TEST_TRANSFER === "1" ? "104857600" : "131072",
    BENTO_PDF_WORKSPACE_QUOTA_BYTES:
        process.env.BENTO_TEST_TRANSFER === "1" ? "209715200" : "524288",
};
const gatewayPort = Number(
    process.env.BENTO_TEST_OPENSHELL_GATEWAY_PORT ?? 18226,
);
if (!Number.isInteger(gatewayPort) || gatewayPort < 1 || gatewayPort > 65535)
    throw new Error("Invalid local Gateway port");

if (embed) {
    required("BENTO_E2B_SDK_MODULE");
    required("BENTO_E2B_RUNTIME_ARCHIVE");
    env.E2B_API_KEY = process.env.BENTO_TEST_EMBED_KEY || (await embedKey());
    delete env.BENTO_TEST_EMBED_KEY;
    env.BENTO_E2B_WORKSPACE_DIR = state;
} else {
    required("BENTO_OPENSHELL_CLI");
    required("BENTO_OPENSHELL_IMAGE");
    env.BENTO_OPENSHELL_STATE_DIR = state;
    env.BENTO_OPENSHELL_POLICY = join(
        root,
        "deploy/images/dsh-openshell/policy.yaml",
    );
}
const apiPort = Number(process.env.BENTO_LOCAL_EMBED_API_PORT ?? 3000);
const proxyPort = Number(process.env.BENTO_LOCAL_EMBED_PROXY_PORT ?? 3002);
if (
    embed &&
    ![apiPort, proxyPort].every(
        (port) => Number.isInteger(port) && port > 0 && port <= 65535,
    )
)
    throw new Error("Invalid local Embed port");
const fault = await startProviderFault(
    embed ? proxyPort : gatewayPort,
    embed,
    apiPort,
);
Object.assign(env, fault.env);
const bridge = spawn(
    process.execPath,
    [
        embed
            ? "scripts/providers/e2b-embed.mjs"
            : "scripts/providers/openshell.mjs",
    ],
    { cwd: root, env, stdio: "inherit" },
);
const closed = once(bridge, "exit");

async function waitForSocket() {
    for (let attempt = 0; attempt < 40 && bridge.exitCode === null; attempt++) {
        if (
            await stat(socket).then(
                (value) => value.isSocket(),
                () => false,
            )
        )
            return;
        await delay(250);
    }
    throw new Error("Local Provider socket did not start");
}

async function cleanupEmbed() {
    const sdk = createRequire(import.meta.url)(
        resolve(env.BENTO_E2B_SDK_MODULE),
    );
    const options = {
        apiKey: env.E2B_API_KEY,
        apiUrl: "http://127.0.0.1:" + apiPort,
        requestTimeoutMs: 5000,
    };
    for (const directory of await readdir(state, { withFileTypes: true })) {
        if (!directory.isDirectory()) continue;
        const path = join(state, directory.name, "binding.json");
        const record = await readFile(path, "utf8").then(
            JSON.parse,
            (error) => {
                if (error.code !== "ENOENT") throw error;
                return null;
            },
        );
        if (!record) continue;
        const metadata = {
            "bento-local": "embed",
            binding: digest(record.owner),
            generation: record.generation,
        };
        const paginator = sdk.Sandbox.list({ ...options, query: { metadata } });
        while (paginator.hasNext) {
            for (const sandbox of await paginator.nextItems()) {
                if (
                    Object.entries(metadata).every(
                        ([name, value]) => sandbox.metadata[name] === value,
                    )
                ) {
                    await sdk.Sandbox.kill(sandbox.sandboxId, options);
                }
            }
        }
    }
}

async function cleanupOpenShell() {
    const flags = [
        "--gateway-endpoint",
        "http://127.0.0.1:" + gatewayPort,
        "--workspace",
        "default",
        "--color",
        "never",
    ];
    for (const file of await readdir(state)) {
        if (!file.endsWith(".json")) continue;
        const record = JSON.parse(await readFile(join(state, file), "utf8"));
        let observed;
        try {
            const { stdout } = await execute(
                env.BENTO_OPENSHELL_CLI,
                [...flags, "sandbox", "get", record.name, "-o", "json"],
                { timeout: 30000 },
            );
            observed = JSON.parse(stdout);
        } catch (error) {
            if (error.stderr?.includes("sandbox not found")) continue;
            throw error;
        }
        if (
            observed.name !== record.name ||
            observed.labels?.["bento-binding"] !==
                digest(record.owner).slice(0, 56) ||
            (record.sandbox && observed.id !== record.sandbox)
        )
            throw new Error("Probe sandbox binding changed");
        await execute(
            env.BENTO_OPENSHELL_CLI,
            [...flags, "sandbox", "delete", record.name],
            { timeout: 30000 },
        );
    }
}

try {
    await waitForSocket();
    const test = spawn(
        "go",
        [
            "-C",
            "apps/bento-server",
            "test",
            "./internal/server",
            "-run",
            "^TestLocalProviderPortalReleaseReopen$",
            "-count=1",
            "-v",
        ],
        { cwd: root, env: { ...env, E2B_API_KEY: "" }, stdio: "inherit" },
    );
    const [status] = await once(test, "exit");
    process.exitCode = status ?? 1;
} finally {
    bridge.kill("SIGTERM");
    try {
        await closed;
        if (embed) await cleanupEmbed();
        else await cleanupOpenShell();
    } finally {
        fault.close();
    }
}
