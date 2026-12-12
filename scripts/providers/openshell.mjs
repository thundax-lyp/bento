import { execFile, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdir, readFile } from "node:fs/promises";
import { createServer } from "node:net";
import { join, resolve } from "node:path";
import { promisify } from "node:util";
import {
    atomicWrite,
    BindingMismatch,
    Pending,
    pdfLimitEnvironment,
    serveProvider,
} from "./local-bridge.mjs";

const {
    BENTO_LOCAL_PROVIDER_SOCKET,
    BENTO_OPENSHELL_CLI,
    BENTO_OPENSHELL_ENDPOINT,
    BENTO_OPENSHELL_STATE_DIR,
    BENTO_OPENSHELL_IMAGE,
    BENTO_OPENSHELL_POLICY,
    BENTO_ENV_DOMAIN,
    BENTO_SANDBOX_TEMPLATE,
} = process.env;
if (
    ![
        BENTO_LOCAL_PROVIDER_SOCKET,
        BENTO_OPENSHELL_CLI,
        BENTO_OPENSHELL_ENDPOINT,
        BENTO_OPENSHELL_STATE_DIR,
        BENTO_OPENSHELL_IMAGE,
        BENTO_OPENSHELL_POLICY,
        BENTO_ENV_DOMAIN,
        BENTO_SANDBOX_TEMPLATE,
    ].every(Boolean) ||
    !/^http:\/\/127\.0\.0\.1:[0-9]{1,5}$/.test(BENTO_OPENSHELL_ENDPOINT)
) {
    throw new Error("Local OpenShell provider configuration is incomplete");
}
const appPort = Number(process.env.BENTO_DSH_PORT ?? 3000);
if (!Number.isInteger(appPort) || appPort < 1 || appPort > 65535)
    throw new Error("Invalid DSH port");
const stateDirectory = resolve(BENTO_OPENSHELL_STATE_DIR);
const flags = [
    "--gateway-endpoint",
    BENTO_OPENSHELL_ENDPOINT,
    "--workspace",
    "default",
    "--color",
    "never",
];
const fields = ["WorkspaceID", "MemberID", "Key", "Template"];
const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;
const execute = promisify(execFile);
const tunnels = new Map();
const launchTokens = new Map();
const generation = "internal.openshell.ai/runtime-generation";

function allocation(input) {
    const owner = Object.fromEntries(
        fields.map((field) => [field, input[field]]),
    );
    if (
        !uuid.test(owner.WorkspaceID) ||
        !uuid.test(owner.Key) ||
        typeof owner.MemberID !== "string" ||
        !owner.MemberID ||
        owner.Template !== BENTO_SANDBOX_TEMPLATE
    )
        throw new BindingMismatch();
    return owner;
}

function nameFor(owner) {
    return "bc-" + bindingDigest(owner).slice(0, 16);
}

function bindingDigest(owner) {
    return createHash("sha256")
        .update(JSON.stringify(owner))
        .digest("hex")
        .slice(0, 56);
}

function pathFor(owner) {
    return join(stateDirectory, owner.WorkspaceID + ".json");
}

function save(record) {
    return atomicWrite(pathFor(record.owner), JSON.stringify(record));
}

async function readRecord(owner) {
    let record;
    try {
        record = JSON.parse(await readFile(pathFor(owner), "utf8"));
    } catch (error) {
        if (error.code === "ENOENT") return null;
        throw error;
    }
    if (
        record.endpoint !== BENTO_OPENSHELL_ENDPOINT ||
        fields.some((field) => record.owner[field] !== owner[field])
    )
        throw new BindingMismatch();
    return record;
}

async function cli(args, timeout = 15_000) {
    const { stdout } = await execute(BENTO_OPENSHELL_CLI, [...flags, ...args], {
        timeout,
        maxBuffer: 128 * 1024,
        encoding: "utf8",
    });
    return stdout;
}

async function get(record) {
    let raw;
    try {
        raw = await cli(["sandbox", "get", record.name, "-o", "json"]);
    } catch (error) {
        if (
            error.stderr?.includes("Some requested entity was not found") &&
            error.stderr?.includes("sandbox not found")
        )
            return null;
        throw error;
    }
    const info = JSON.parse(raw);
    if (
        info.name !== record.name ||
        info.workspace !== "default" ||
        info.labels?.["bento-binding"] !== bindingDigest(record.owner) ||
        (record.sandbox && info.id !== record.sandbox) ||
        !uuid.test(info.id)
    )
        throw new BindingMismatch();
    return info;
}

async function localPort() {
    const socket = createServer();
    return new Promise((done, fail) => {
        socket.once("error", fail);
        socket.listen(0, "127.0.0.1", () => {
            const { port } = socket.address();
            socket.close((error) => (error ? fail(error) : done(port)));
        });
    });
}

function authority(owner) {
    return owner.WorkspaceID + "." + BENTO_ENV_DOMAIN;
}

function instance(info) {
    const id = info?.main_process_instance_id;
    const version = info?.annotations?.[generation];
    if (!uuid.test(id) || !uuid.test(version)) throw new Pending();
    return { id, version };
}

function verifyRuntime(record, info) {
    const current = instance(info);
    if (record.instance !== current.id || record.version !== current.version)
        throw new BindingMismatch();
}

async function ensure(owner, record) {
    if (!record) {
        record = {
            owner,
            name: nameFor(owner),
            endpoint: BENTO_OPENSHELL_ENDPOINT,
            localPort: await localPort(),
            phase: "opening",
        };
        const info = await get(record);
        if (info) throw new BindingMismatch();
        await save(record);
        await cli(
            [
                "sandbox",
                "create",
                "--name",
                record.name,
                "--from",
                BENTO_OPENSHELL_IMAGE,
                "--label",
                "bento-binding=" + bindingDigest(owner),
                "--policy",
                BENTO_OPENSHELL_POLICY,
                "--no-auto-providers",
                "--detach",
                "--env",
                "DSH_HOME=/workspace/.dsh",
                "--env",
                "BENTO_DSH_RUN_DIR=/tmp/bento",
                "--env",
                "BENTO_DSH_PORT=" + appPort,
                "--env",
                "BENTO_DSH_HOST=127.0.0.1",
                "--env",
                "BENTO_DSH_AUTHORITY=" + authority(owner),
                ...Object.entries(pdfLimitEnvironment()).flatMap(([name, value]) => [
                    "--env",
                    name + "=" + value,
                ]),
                "--",
                "node",
                "/opt/bento/start.mjs",
            ],
            90_000,
        );
    }
    if (record.phase === "active") return;
    if (record.phase !== "opening") throw new BindingMismatch();
    const info = await get(record);
    if (info?.phase !== "Ready") throw new Pending();
    const marker = await cli([
        "sandbox",
        "exec",
        "--timeout",
        "10",
        "--no-login-shell",
        record.name,
        "--",
        "sh",
        "-eu",
        "-c",
        'test "$(cd /workspace && pwd -P)" = /workspace; cd /workspace; umask 077; ' +
            'if test ! -f .bento-volume; then set -C; printf "%s" "$1" > .bento-volume; fi; cat .bento-volume',
        "sh",
        info.id,
    ]);
    if (marker.trim() !== info.id) throw new BindingMismatch();
    record.sandbox = info.id;
    const current = instance(info);
    record.instance = current.id;
    record.version = current.version;
    record.phase = "active";
    await save(record);
}

function closeTunnel(record) {
    const tunnel = tunnels.get(record.name);
    if (tunnel) {
        tunnels.delete(record.name);
        tunnel.kill("SIGTERM");
    }
}

function forward(record) {
    if (tunnels.has(record.name)) return;
    const child = spawn(
        BENTO_OPENSHELL_CLI,
        [
            ...flags,
            "forward",
            "service",
            record.name,
            "--target-port",
            String(appPort),
            "--local",
            "127.0.0.1:" + record.localPort,
        ],
        { stdio: "ignore" },
    );
    tunnels.set(record.name, child);
    const remove = () => {
        if (tunnels.get(record.name) === child) tunnels.delete(record.name);
    };
    child.once("exit", remove);
    child.once("error", remove);
}

async function inspect(owner, record) {
    if (record?.phase !== "active") throw new Pending();
    let info;
    try {
        info = await get(record);
    } catch (error) {
        launchTokens.delete(record.instance);
        closeTunnel(record);
        throw error;
    }
    if (info?.phase !== "Ready") throw new Pending();
    verifyRuntime(record, info);
    forward(record);
    const target = "http://127.0.0.1:" + record.localPort;
    let health;
    try {
        health = await fetch(target + "/", {
            headers: { Connection: "close" },
            redirect: "manual",
            signal: AbortSignal.timeout(12_000),
        });
        await health.body?.cancel();
    } catch {
        throw new Pending();
    }
    if (
        !tunnels.has(record.name) ||
        (health.status !== 200 && health.status !== 401)
    )
        throw new Pending();
    let token = launchTokens.get(record.instance);
    if (!token) {
        let mountAndToken;
        try {
            mountAndToken = await cli([
                "sandbox",
                "exec",
                "--timeout",
                "8",
                "--no-login-shell",
                record.name,
                "--",
                "sh",
                "-eu",
                "-c",
                "cat /workspace/.bento-volume; echo; test -s /tmp/bento/launch-token; cat /tmp/bento/launch-token",
            ]);
        } catch {
            throw new Pending();
        }
        const [mounted, launch] = mountAndToken.trim().split("\n");
        if (mounted !== info.id || !/^[\w-]+$/.test(launch))
            throw new BindingMismatch();
        token = launch;
        launchTokens.set(record.instance, token);
    }
    return {
        Allocation: owner,
        Instance: record.instance,
        Version: record.version,
        Volume: record.sandbox,
        MountedVolume: record.sandbox,
        DSHReady: true,
        AppURL: "https://" + authority(owner),
        Target: target,
        LaunchToken: token,
    };
}

function verifyRelease(record, target) {
    if (
        !record ||
        !uuid.test(target.OperationID) ||
        record.sandbox !== target.Volume ||
        record.instance !== target.Instance ||
        record.version !== target.BindingVersion ||
        (record.stop && record.stop !== target.OperationID)
    )
        throw new BindingMismatch();
}

async function release(_, record, target) {
    verifyRelease(record, target);
    if (record.phase === "released") {
        const original = await get(record);
        if (original?.phase !== "Stopped") throw new Pending();
        verifyRuntime(record, original);
        return;
    }
    if (record.phase !== "active" && record.phase !== "releasing")
        throw new BindingMismatch();
    let info = await get(record);
    if (!info) throw new Pending();
    if (record.phase === "active") {
        if (info.phase !== "Ready") throw new Pending();
        verifyRuntime(record, info);
        record.phase = "releasing";
        record.stop = target.OperationID;
        await save(record);
    }
    launchTokens.delete(record.instance);
    closeTunnel(record);
    if (info.phase === "Ready") {
        verifyRuntime(record, info);
        await cli(["sandbox", "stop", record.name], 30_000);
        info = await get(record);
    }
    if (info?.phase !== "Stopped") throw new Pending();
    verifyRuntime(record, info);
    record.phase = "released";
    await save(record);
}

async function reopen(owner, record, request) {
    if (
        !record ||
        !uuid.test(request.OperationID) ||
        !uuid.test(request.Generation)
    )
        throw new BindingMismatch();
    if (record.reopen === request.OperationID) {
        if (
            record.reservation !== request.Generation ||
            JSON.stringify(record.released) !== JSON.stringify(request.Released)
        )
            throw new BindingMismatch();
        if (record.phase === "active") return inspect(owner, record);
    } else {
        verifyRelease(record, request.Released);
        if (record.phase !== "released") throw new Pending();
        const observed = await get(record);
        if (observed?.phase !== "Stopped") throw new Pending();
        verifyRuntime(record, observed);
        record.phase = "reopening";
        record.reopen = request.OperationID;
        record.reservation = request.Generation;
        record.released = request.Released;
        await save(record);
    }
    let info = await get(record);
    if (info?.phase === "Stopped") {
        verifyRuntime(record, info);
        await cli(["sandbox", "start", record.name], 90_000);
        info = await get(record);
    }
    if (info?.phase !== "Ready") throw new Pending();
    const current = instance(info);
    if (
        current.id === request.Released.Instance ||
        current.version === request.Released.BindingVersion
    ) {
        throw new Pending();
    }
    record.instance = current.id;
    record.version = current.version;
    record.phase = "active";
    delete record.stop;
    await save(record);
    return inspect(owner, record);
}

await mkdir(stateDirectory, { mode: 0o700, recursive: true });
serveProvider(BENTO_LOCAL_PROVIDER_SOCKET, {
    allocation,
    readRecord,
    ensure,
    inspect,
    release,
    reopen,
    shutdown: () => {
        for (const child of tunnels.values()) child.kill("SIGTERM");
    },
});
