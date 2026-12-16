import { execFile, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { mkdtemp, readdir, readFile, rm, stat } from "node:fs/promises";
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
            required("BENTO_TEST_EMBED_WORKDIR"),
            required("BENTO_TEST_EMBED_VM"),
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
    BENTO_ENV_DOMAIN: "env.test",
    BENTO_DSH_PORT: "3000",
    BENTO_SANDBOX_TEMPLATE: embed
        ? process.env.BENTO_TEST_EMBED_TEMPLATE || "base"
        : "openshell-local-dsh",
};
const gatewayPort = Number(
    embed ? 0 : required("BENTO_TEST_OPENSHELL_GATEWAY_PORT"),
);
if (
    !embed &&
    (!Number.isInteger(gatewayPort) || gatewayPort < 1 || gatewayPort > 65535)
)
    throw new Error("Invalid local Gateway port");

if (embed) {
    required("BENTO_E2B_SDK_MODULE");
    required("BENTO_E2B_RUNTIME_ARCHIVE");
    env.E2B_API_KEY = process.env.BENTO_TEST_EMBED_KEY || (await embedKey());
    delete env.BENTO_TEST_EMBED_KEY;
} else {
    required("BENTO_OPENSHELL_CLI");
    required("BENTO_OPENSHELL_IMAGE");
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
const state = await mkdtemp(join(storage, "portal-" + provider + "-"));
const socket = join(state, "bridge.sock");
env.BENTO_LOCAL_PROVIDER_SOCKET = socket;
env[embed ? "BENTO_E2B_WORKSPACE_DIR" : "BENTO_OPENSHELL_STATE_DIR"] = state;
let bridge, closed, fault;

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

const errors = [];
try {
    fault = await startProviderFault(
        embed ? proxyPort : gatewayPort,
        embed,
        apiPort,
    );
    Object.assign(env, fault.env);
    bridge = spawn(
        process.execPath,
        [
            embed
                ? "scripts/providers/e2b-embed.mjs"
                : "scripts/providers/openshell.mjs",
        ],
        { cwd: root, env, stdio: "inherit" },
    );
    closed = once(bridge, "close");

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
} catch (error) {
    errors.push(error);
} finally {
    try {
        if (bridge) {
            bridge.kill("SIGTERM");
            await closed;
            if (embed) await cleanupEmbed();
            else await cleanupOpenShell();
        }
        await rm(state, { recursive: true, force: true });
    } catch (error) {
        errors.push(
            new Error("Provider cleanup failed, inspect " + state, {
                cause: error,
            }),
        );
    }
    try {
        fault?.close();
    } catch (error) {
        errors.push(error);
    }
}
if (errors.length === 1) throw errors[0];
if (errors.length)
    throw new AggregateError(errors, "Provider test and cleanup failed");
