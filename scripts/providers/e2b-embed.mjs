import { createHash, randomUUID } from "node:crypto";
import { openAsBlob } from "node:fs";
import { mkdir, readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { dirname, join, resolve } from "node:path";
import {
    atomicWrite,
    BindingMismatch,
    Pending,
    serveProvider,
} from "./local-bridge.mjs";

const {
    BENTO_E2B_SDK_MODULE,
    BENTO_LOCAL_PROVIDER_SOCKET,
    BENTO_E2B_WORKSPACE_DIR,
    BENTO_ENV_DOMAIN,
    BENTO_SANDBOX_TEMPLATE,
    E2B_API_KEY,
    BENTO_E2B_RUNTIME_ARCHIVE,
} = process.env;
if (
    ![
        BENTO_E2B_SDK_MODULE,
        BENTO_LOCAL_PROVIDER_SOCKET,
        BENTO_E2B_WORKSPACE_DIR,
        BENTO_ENV_DOMAIN,
        BENTO_SANDBOX_TEMPLATE,
        E2B_API_KEY,
        BENTO_E2B_RUNTIME_ARCHIVE,
    ].every(Boolean)
) {
    throw new Error("Local E2B provider configuration is incomplete");
}
const { Sandbox, SandboxNotFoundError } = createRequire(import.meta.url)(
    resolve(BENTO_E2B_SDK_MODULE),
);
function loopbackURL(name, defaultPort) {
    const port = Number(process.env[name] ?? defaultPort);
    if (!Number.isInteger(port) || port < 1 || port > 65535)
        throw new Error("Invalid local Embed port");
    return "http://127.0.0.1:" + port;
}

const options = {
    apiKey: E2B_API_KEY,
    apiUrl: loopbackURL("BENTO_LOCAL_EMBED_API_PORT", 3000),
    sandboxUrl: loopbackURL("BENTO_LOCAL_EMBED_PROXY_PORT", 3002),
    requestTimeoutMs: 15_000,
};
const port = Number(process.env.BENTO_DSH_PORT ?? 3000);
if (!Number.isInteger(port) || port < 1 || port > 65535)
    throw new Error("Invalid DSH port");
const stateDirectory = resolve(BENTO_E2B_WORKSPACE_DIR);
const bundle = await openAsBlob(BENTO_E2B_RUNTIME_ARCHIVE);
const launches = new Map();
const allocationFields = ["WorkspaceID", "MemberID", "Key", "Template"];
const id = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;
const digest = (bytes) => createHash("sha256").update(bytes).digest("hex");
const archiveInGuest = "/opt/bento-local/workspace.tar.gz";
const guestGeneration = "/opt/bento-local/generation";
const runtimeRunner = `#!/bin/sh
set -eu
export PATH="/opt/bento-local/usr/local/bin:$PATH"
BENTO_DSH_HOST=$(hostname -I | awk '{print $1}')
test -n "$BENTO_DSH_HOST"
export BENTO_DSH_HOST
# The first JSONL session lock detects libc via a synchronous Node report.
# Skip its reverse lookups without changing application DNS retries.
export NODE_OPTIONS="\${NODE_OPTIONS:+$NODE_OPTIONS }--report-exclude-network"
cd /workspace
exec flock -n /run/bento/dsh.lock node /opt/bento/start.mjs
`;
const runtimeStopper = `#!/bin/sh
set -eu
pkill -TERM -u bento-dsh || :
for i in 1 2 3 4 5 6 7 8 9 10; do
    pgrep -u bento-dsh >/dev/null || exit 0
    sleep .2
done
pkill -KILL -u bento-dsh || :
for i in 1 2 3 4 5 6 7 8 9 10; do
    pgrep -u bento-dsh >/dev/null || exit 0
    sleep .2
done
exit 1
`;
// Bound the local bridge while allowing the 1 + 10 + 100 MiB fixture and DSH state.
const archiveLimit = 128 * 1024 * 1024;

function allocation(input) {
    const result = Object.fromEntries(
        allocationFields.map((field) => [field, input[field]]),
    );
    if (
        !id.test(result.WorkspaceID) ||
        !id.test(result.Key) ||
        typeof result.MemberID !== "string" ||
        !result.MemberID ||
        result.Template !== BENTO_SANDBOX_TEMPLATE
    )
        throw new BindingMismatch();
    return result;
}

function verifyIdentity(record, owner) {
    if (allocationFields.some((field) => record.owner[field] !== owner[field]))
        throw new BindingMismatch();
}

function statePath(owner) {
    return join(stateDirectory, owner.WorkspaceID, "binding.json");
}

function save(record) {
    return atomicWrite(statePath(record.owner), JSON.stringify(record));
}

async function readRecord(owner) {
    let value;
    try {
        value = JSON.parse(await readFile(statePath(owner), "utf8"));
    } catch (error) {
        if (error.code === "ENOENT") return null;
        throw error;
    }
    verifyIdentity(value, owner);
    return value;
}

function metadata(record) {
    return {
        "bento-local": "embed",
        binding: digest(JSON.stringify(record.owner)),
        generation: record.generation,
    };
}

function verifyInstance(record, info) {
    const expected = metadata(record);
    if (
        Object.entries(expected).some(
            ([name, value]) => info.metadata[name] !== value,
        ) ||
        (record.instance && info.sandboxId !== record.instance)
    )
        throw new BindingMismatch();
}

async function instanceInfo(record) {
    try {
        const info = await Sandbox.getInfo(record.instance, options);
        verifyInstance(record, info);
        return info;
    } catch (error) {
        if (error instanceof SandboxNotFoundError) return null;
        throw error;
    }
}

async function reconcileCreation(record) {
    const paginator = Sandbox.list({
        ...options,
        query: { metadata: metadata(record) },
    });
    const matches = [];
    while (paginator.hasNext) matches.push(...(await paginator.nextItems()));
    if (matches.length === 0) throw new Pending();
    if (matches.length !== 1) throw new BindingMismatch();
    verifyInstance(record, matches[0]);
    record.instance = matches[0].sandboxId;
    await save(record);
}

async function createOnce(record, newReservation) {
    if (record.instance) return;
    if (newReservation) {
        // Save intent before the request. A lost response is reconciled only by
        // the original generation. A zero result never authorizes a new writer.
        await save(record);
        const sandbox = await Sandbox.create(record.owner.Template, {
            ...options,
            metadata: metadata(record),
            timeoutMs: 60 * 60 * 1000,
        });
        record.instance = sandbox.sandboxId;
        await save(record);
        return;
    }
    await reconcileCreation(record);
}

function archivePath(record) {
    return join(
        stateDirectory,
        record.owner.WorkspaceID,
        record.archive.operation + ".tar.gz",
    );
}

function authority(record) {
    return record.owner.WorkspaceID + "." + BENTO_ENV_DOMAIN;
}

async function startRuntime(record) {
    if (!(await instanceInfo(record))) throw new Pending();
    const sandbox = await Sandbox.connect(record.instance, options);
    let prepared;
    try {
        prepared = await sandbox.files.read(guestGeneration);
        if (prepared !== record.volume + ":" + record.generation)
            throw new BindingMismatch();
    } catch (error) {
        if (error.name !== "FileNotFoundError") throw error;
    }
    if (!prepared) {
        await sandbox.commands.run(
            [
                "getent passwd bento-dsh >/dev/null || sudo useradd --create-home --user-group bento-dsh",
                "sudo install -d -o bento-dsh -g bento-dsh -m 0700 /workspace /run/bento",
                "sudo install -d -o user -g user -m 0755 /opt/bento-local",
            ].join(" && "),
        );
        if (record.archive) {
            const snapshot = await readFile(archivePath(record));
            if (digest(snapshot) !== record.archive.sha256)
                throw new BindingMismatch();
            await sandbox.files.write(archiveInGuest, snapshot, {
                requestTimeoutMs: 120_000,
            });
            const uploaded = await sandbox.commands.run("sha256sum " + archiveInGuest);
            if (uploaded.stdout.split(" ")[0] !== record.archive.sha256)
                throw new BindingMismatch();
            await sandbox.commands.run(
                "sudo -u bento-dsh tar --no-same-owner -xzf /opt/bento-local/workspace.tar.gz -C /workspace",
            );
        }
        await sandbox.files.write("/opt/bento-local/runtime.tar.gz", bundle, {
            requestTimeoutMs: 120_000,
        });
        await sandbox.commands.run(
            [
                "tar --no-same-owner -xzf /opt/bento-local/runtime.tar.gz -C /opt/bento-local",
                "sudo ln -sfn /opt/bento-local/opt/bento /opt/bento",
            ].join(" && "),
            { timeoutMs: 60_000 },
        );
        await sandbox.files.write("/opt/bento-local/run-dsh.sh", runtimeRunner);
        await sandbox.files.write(
            "/opt/bento-local/stop-dsh.sh",
            runtimeStopper,
        );
        await sandbox.files.write(
            guestGeneration,
            record.volume + ":" + record.generation,
        );
    }
    const envs = {
        BENTO_DSH_PORT: String(port),
        BENTO_DSH_AUTHORITY: authority(record),
        DSH_HOME: "/workspace/.dsh",
    };
    await sandbox.commands.run(
        "chmod 755 /opt/bento-local/run-dsh.sh && chmod 700 /opt/bento-local/stop-dsh.sh && " +
            "exec sudo --preserve-env=" + Object.keys(envs).join(",") +
            " -H -u bento-dsh /opt/bento-local/run-dsh.sh",
        { background: true, envs },
    );
}

async function ensure(owner, record) {
    if (!record) {
        await mkdir(dirname(statePath(owner)), { mode: 0o700 });
        record = {
            owner,
            volume: randomUUID(),
            generation: randomUUID(),
            phase: "opening",
        };
        await createOnce(record, true);
    }
    if (record.phase === "active") return;
    if (record.phase !== "opening") throw new BindingMismatch();
    await createOnce(record, false);
    await startRuntime(record);
    record.phase = "active";
    await save(record);
}

async function inspect(record) {
    if (
        !record ||
        record.phase !== "active" ||
        (await instanceInfo(record))?.state !== "running"
    )
        throw new Pending();
    try {
        const health = await fetch(options.sandboxUrl + "/", {
            headers: {
                Connection: "close",
                "E2B-Sandbox-Id": record.instance,
                "E2B-Sandbox-Port": String(port),
            },
            redirect: "manual",
            signal: AbortSignal.timeout(12_000),
        });
        await health.body?.cancel();
        if (health.status !== 200 && health.status !== 401) throw new Pending();
    } catch {
        launches.delete(record.instance);
        throw new Pending();
    }
    let observed = launches.get(record.instance);
    if (!observed) {
        const sandbox = await Sandbox.connect(record.instance, options);
        const [mounted, launch] = await Promise.all([
            sandbox.files.read(guestGeneration),
            sandbox.commands
                .run(
                    "sudo test -s /run/bento/launch-token && sudo cat /run/bento/launch-token",
                )
                .then((result) => result.stdout),
        ]).catch((error) => {
            if (
                error.name === "FileNotFoundError" ||
                error.name === "CommandExitError"
            )
                throw new Pending();
            throw error;
        });
        const [volume, generation] = mounted.split(":");
        if (
            volume !== record.volume ||
            generation !== record.generation ||
            !/^[\w-]+$/.test(launch)
        )
            throw new BindingMismatch();
        observed = { volume, token: launch };
        launches.set(record.instance, observed);
    }
    return {
        Allocation: record.owner,
        Instance: record.instance,
        Version: record.generation,
        Volume: record.volume,
        MountedVolume: observed.volume,
        DSHReady: true,
        AppURL: "https://" + authority(record),
        Target: "http://" + record.instance + ".embed.invalid",
        LaunchToken: observed.token,
    };
}

function verifyRelease(record, target) {
    if (
        !record ||
        !id.test(target.OperationID) ||
        record.instance !== target.Instance ||
        record.generation !== target.BindingVersion ||
        record.volume !== target.Volume ||
        (record.stop && record.stop !== target.OperationID)
    )
        throw new BindingMismatch();
}

async function release(record, target) {
    verifyRelease(record, target);
    if (record.phase === "released") return;
    launches.delete(record.instance);
    if (record.phase !== "active" && record.phase !== "releasing")
        throw new BindingMismatch();
    if (!record.archive || record.archive.operation !== target.OperationID) {
        if (!(await instanceInfo(record))) throw new Pending();
        const sandbox = await Sandbox.connect(record.instance, options);
        await sandbox.commands.run("sudo /opt/bento-local/stop-dsh.sh", {
            timeoutMs: 8000,
        });
        await sandbox.commands.run(
            "sudo tar -czf - -C /workspace . > /opt/bento-local/workspace.tar.gz",
        );
        const stat = await sandbox.commands.run(
            "stat -c %s /opt/bento-local/workspace.tar.gz",
        );
        const size = Number(stat.stdout.trim());
        if (!Number.isSafeInteger(size) || size < 1 || size > archiveLimit)
            throw new Pending();
        const guest = await sandbox.commands.run("sha256sum " + archiveInGuest);
        const bytes = await sandbox.files.read(archiveInGuest, {
            format: "bytes",
            requestTimeoutMs: 120_000,
        });
        const sha256 = digest(bytes);
        if (bytes.length !== size || sha256 !== guest.stdout.split(" ")[0])
            throw new Pending();
        record.archive = {
            operation: target.OperationID,
            sha256,
        };
        record.phase = "releasing";
        record.stop = target.OperationID;
        await atomicWrite(archivePath(record), bytes);
        await save(record);
    }
    if (digest(await readFile(archivePath(record))) !== record.archive.sha256)
        throw new BindingMismatch();
    if (await instanceInfo(record))
        await Sandbox.kill(record.instance, options);
    if (await instanceInfo(record)) throw new Pending();
    record.phase = "released";
    await save(record);
}

async function reopen(owner, record, request) {
    if (
        !record ||
        !id.test(request.OperationID) ||
        !id.test(request.Generation)
    )
        throw new BindingMismatch();
    if (
        record.reopen === request.OperationID &&
        record.generation === request.Generation
    ) {
        if (
            JSON.stringify(record.released) !== JSON.stringify(request.Released)
        )
            throw new BindingMismatch();
        if (record.phase === "active") return inspect(record);
    } else {
        verifyRelease(record, request.Released);
        if (record.phase !== "released") throw new Pending();
        record = {
            owner,
            volume: record.volume,
            archive: record.archive,
            generation: request.Generation,
            phase: "opening",
            reopen: request.OperationID,
            released: request.Released,
        };
        await createOnce(record, true);
    }
    await ensure(owner, record);
    return inspect(record);
}

await mkdir(stateDirectory, { mode: 0o700, recursive: true });
serveProvider(BENTO_LOCAL_PROVIDER_SOCKET, {
    allocation,
    readRecord,
    ensure: (owner, record) => ensure(owner, record),
    inspect: (_, record) => inspect(record),
    release: (_, record, input) => release(record, input),
    reopen,
});
