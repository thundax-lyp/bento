import { createHash } from "node:crypto";
import { constants } from "node:fs";
import {
    link,
    lstat,
    mkdtemp,
    open,
    readdir,
    realpath,
    rename,
    rm,
    unlink,
} from "node:fs/promises";
import { join } from "node:path";

const endpoint = "/api/bento/workspace-pdf";
const mutationEndpoint = endpoint + "/mutation";
function byteLimit(name, fallback) {
    const raw = process.env[name];
    if (!raw) return fallback;
    const value = Number(raw);
    if (!/^[1-9][0-9]*$/.test(raw) || !Number.isSafeInteger(value) || value >= Number.MAX_SAFE_INTEGER)
        throw new Error(`${name} must be a positive decimal byte count below 2^53-1`);
    return value;
}

const limits = {
    maxBytes: byteLimit("BENTO_PDF_MAX_BYTES", 256 * 1024),
    workspaceQuotaBytes: byteLimit("BENTO_PDF_WORKSPACE_QUOTA_BYTES", 1024 * 1024),
    maxInFlight: 1,
};
if (limits.maxBytes > limits.workspaceQuotaBytes)
    throw new Error("BENTO_PDF_MAX_BYTES must not exceed BENTO_PDF_WORKSPACE_QUOTA_BYTES");
const stagingName = /^\.bento-pdf-[a-zA-Z0-9]{6}$/;
const digestPattern = /^[a-f0-9]{64}$/;
export const inject = ["connection"];

function sha256(bytes) {
    return createHash("sha256").update(bytes).digest("hex");
}

async function readVersion(path, withIdentity = false) {
    const entry = await lstat(path);
    if (!entry.isFile() || entry.size > limits.maxBytes) return null;
    const file = await open(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
    try {
        const info = await file.stat({ bigint: true });
        if (!info.isFile() || info.size > limits.maxBytes) return null;
        const buffer = Buffer.alloc(Number(info.size) + 1);
        let size = 0;
        while (size < buffer.length) {
            const { bytesRead } = await file.read(buffer, size, buffer.length - size, size);
            if (bytesRead === 0) break;
            size += bytesRead;
        }
        const after = await file.stat({ bigint: true });
        if (size !== Number(info.size) || after.mtimeNs !== info.mtimeNs || after.ctimeNs !== info.ctimeNs)
            return null;
        const result = { path, bytes: size, sha256: sha256(buffer.subarray(0, size)) };
        if (!withIdentity) return result;
        if (buffer.subarray(0, 5).toString() !== "%PDF-") return null;
        const identity = sha256(`${info.dev}:${info.ino}:${info.birthtimeNs}:${result.sha256}`);
        return { ...result, identity, version: sha256(`${identity}:${info.ctimeNs}`) };
    } finally {
        await file.close();
    }
}

function reply(status, value) {
    const body = JSON.stringify(value);
    return new Response(body, {
        status,
        headers: {
            "Cache-Control": "no-store",
            "Content-Type": "application/json",
            "Content-Length": String(Buffer.byteLength(body)),
        },
    });
}

// Count logical user-file bytes, excluding the runtime's DSH Home and staging.
async function workspaceBytes(root, directory = root) {
    let total = 0;
    for (const name of await readdir(directory)) {
        const entry = join(directory, name);
        const info = await lstat(entry);
        if (
            directory === root &&
            info.isDirectory() &&
            (name === ".dsh" || stagingName.test(name))
        )
            continue;
        if (info.isDirectory()) total += await workspaceBytes(root, entry);
        else if (info.isFile()) total += info.size;
    }
    return total;
}

const conflict = (confirmation) =>
    reply(409, {
        code: "file_exists",
        confirmation,
        error: "同名文件已存在。原文件已保留，请改名后重试。",
    });

function validName(name) {
    return /^[\p{L}\p{N}][\p{L}\p{N} _.-]*\.pdf$/iu.test(name) &&
        Buffer.byteLength(name) <= 180 && name.trim() === name;
}

function workspaceName(root, path) {
    const prefix = root + "/";
    return path?.startsWith(prefix) ? path.slice(prefix.length) : path ?? "";
}

async function mutationEntry(path) {
    try {
        return await readVersion(path, true) ?? { kind: "other" };
    } catch (error) {
        if (error.code === "ENOENT") return null;
        throw error;
    }
}

function mutationFailed() {
    return reply(503, { code: "mutation_failed", error: "文件操作失败，请检查 Workspace 后重试。" });
}

async function fileMutation(root, request, recoverStaging) {
    const params = new URL(request.url).searchParams;
    const paths = params.getAll("path");
    const targets = params.getAll("to");
    const versions = params.getAll("version");
    const name = workspaceName(root, paths[0]);
    const changing = request.method === "POST";
    if (paths.length !== 1 || !validName(name) || targets.length > 1 ||
        (targets.length && (!validName(targets[0]) || targets[0] === name)) ||
        (changing && (versions.length !== 1 || !digestPattern.test(versions[0]))))
        return reply(400, { error: "请选择有效的源文件、版本和目标 PDF 文件名。" });

    const path = join(root, name);
    const to = targets.length ? join(root, targets[0]) : undefined;
    try {
        await recoverStaging();
        if ((await realpath(root)) !== root) return mutationFailed();
        const source = await mutationEntry(path);
        if (!changing) {
            return reply(200, to ? { source, destination: await mutationEntry(to) } : { source });
        }
        if (source?.version !== versions[0])
            return reply(409, { code: "version_mismatch", error: "源文件已变化，请重新核对。" });
        if (to && await mutationEntry(to)) return conflict();
    } catch {
        return mutationFailed();
    }
    if (request.signal.aborted) return mutationFailed();
    try {
        // All operations admitted by this extension share the same gate. With
        // an unoccupied destination, rename publishes the original inode atomically.
        if (to) await rename(path, to);
        else await unlink(path);
    } catch (error) {
        if (["EROFS", "EACCES", "EPERM", "ENOSPC"].includes(error.code))
            return mutationFailed();
        return reply(503, { code: "mutation_unconfirmed", error: "未能确认文件操作结果，请回读文件状态。" });
    }
    return reply(200, to ? { path, to, outcome: "renamed" } : { path, outcome: "deleted" });
}

async function locate(root, request) {
    const params = new URL(request.url).searchParams;
    const paths = params.getAll("path");
    const digests = params.getAll("sha256");
    const name = workspaceName(root, paths[0]);
    if (paths.length !== 1 || !validName(name))
        return reply(400, { error: "请输入 PDF 文件名或 Workspace 内的完整保存路径。" });
    if (digests.length && (digests.length !== 1 || !digestPattern.test(digests[0])))
        return reply(400, { error: "文件校验值无效。" });
    if ((await realpath(root).catch(() => null)) !== root)
        return reply(503, { error: "Workspace 挂载不可用。" });
    const path = join(root, name);
    try {
        const info = await lstat(path);
        if (info.isFile()) {
            if (!digests.length) return reply(200, { path, bytes: info.size });
            const version = await readVersion(path);
            if (version?.sha256 === digests[0]) return reply(200, version);
            return reply(409, {
                code: "version_mismatch",
                error: "同名文件内容不同，本次选择的版本未找到。",
            });
        }
    } catch (error) {
        if (error.code !== "ENOENT")
            return reply(503, { error: "无法查询 Workspace，请重试。" });
    }
    return reply(404, { error: "Workspace 中未找到该 PDF。" });
}

export function uploadTo(root) {
    // One admitted member and one DSH writer process own this Workspace.
    let active;
    let cleanup;
    function recoverStaging() {
        cleanup ??= (async () => {
            if ((await realpath(root)) !== root) throw new Error("Workspace root changed");
            for (const entry of await readdir(root, { withFileTypes: true })) {
                if (entry.isDirectory() && stagingName.test(entry.name))
                    await rm(join(root, entry.name), { recursive: true, force: true });
            }
        })().catch(error => {
            cleanup = undefined;
            throw error;
        });
        return cleanup;
    }
    return async (request) => {
        if (new URL(request.url).pathname === mutationEndpoint) {
            if (active)
                return reply(409, { code: "file_operation_in_progress", error: "已有文件操作在途，请稍后重试。" });
            active = "mutation";
            try {
                return await fileMutation(root, request, recoverStaging);
            } finally {
                active = undefined;
            }
        }
        if (request.method === "GET") {
            try {
                await recoverStaging();
            } catch {
                return reply(503, { error: "无法恢复 Workspace 导入，请重试。" });
            }
            return new URL(request.url).pathname === endpoint + "/file"
                ? locate(root, request)
                : reply(200, { ...limits, inFlight: active === "import" });
        }
        const params = new URL(request.url).searchParams;
        const names = params.getAll("name");
        const name = names[0] ?? "";
        const digests = params.getAll("sha256");
        const digest = digests[0];
        if (names.length !== 1 || !validName(name)) {
            return reply(400, { error: "文件名必须是单个 PDF 文件名。" });
        }
        if (digests.length && (digests.length !== 1 || !digestPattern.test(digest)))
            return reply(400, { error: "文件校验值无效。" });
        if (
            request.headers.get("Content-Type") !== "application/pdf" ||
            !request.body
        ) {
            return reply(415, { error: "请选择 PDF 文件。" });
        }
        if (active === "mutation")
            return reply(409, { code: "file_operation_in_progress", error: "已有文件操作在途，请稍后重试。" });
        if (active === "import")
            return reply(409, {
                code: "import_in_progress",
                error: "已有 PDF 正在导入，请等候完成。",
            });
        active = "import";
        let stage;
        try {
            await recoverStaging();
            const chunks = [];
            let size = 0;
            for await (const chunk of request.body) {
                size += chunk.byteLength;
                if (size > limits.maxBytes)
                    return reply(413, {
                        code: "file_too_large",
                        error: `PDF 大小上限为 ${limits.maxBytes} 字节。`,
                    });
                chunks.push(chunk);
            }
            // A proxy can turn a cancelled stream into a clean EOF without aborting this request.
            const length = request.headers.get("Content-Length");
            if (length === null ? !digest : !/^\d+$/.test(length) || Number(length) !== size)
                return reply(400, { code: "incomplete_upload", error: "上传内容不完整，请重试。" });
            const bytes = Buffer.concat(chunks, size);
            const checksum = sha256(bytes);
            if (digest && digest !== checksum)
                return reply(400, { code: "incomplete_upload", error: "上传内容不完整，请重试。" });
            if (bytes.subarray(0, 5).toString() !== "%PDF-") {
                return reply(415, { error: "文件内容缺少 PDF 签名。" });
            }
            if (request.signal.aborted)
                return reply(400, { error: "上传已取消。" });
            if ((await realpath(root)) !== root) {
                return reply(503, { error: "Workspace 挂载不可用。" });
            }
            const path = join(root, name);
            const confirmations = params.getAll("confirm");
            const current = await mutationEntry(path);
            if (digest && current?.sha256 === checksum)
                return reply(200, { path, bytes: size, sha256: checksum });
            // Bind the decision to both the observed file version and the chosen upload.
            const confirmation = digest && current?.version
                ? sha256(JSON.stringify([name, current.version, checksum]))
                : undefined;
            if (confirmations.length) {
                if (!confirmation || confirmations.length !== 1 || confirmations[0] !== confirmation)
                    return reply(409, { code: "version_mismatch", error: "目标文件已变化，请重新核对。" });
            } else if (current) {
                return conflict(confirmation);
            }
            if (
                (await workspaceBytes(root)) - (current?.bytes ?? 0) + size >
                limits.workspaceQuotaBytes
            ) {
                return reply(507, {
                    code: "workspace_quota_exceeded",
                    error: `Workspace 导入额度不足，上限为 ${limits.workspaceQuotaBytes} 字节。`,
                });
            }
            stage = await mkdtemp(join(root, ".bento-pdf-"));
            const temporary = join(stage, "upload");
            const file = await open(temporary, "wx", 0o600);
            try {
                await file.writeFile(bytes);
                await file.sync();
            } finally {
                await file.close();
            }
            if (request.signal.aborted)
                return reply(400, { error: "上传已取消。" });
            if (current) {
                if ((await mutationEntry(path))?.version !== current.version)
                    return reply(409, { code: "version_mismatch", error: "目标文件已变化，请重新核对。" });
                if (request.signal.aborted) return reply(400, { error: "上传已取消。" });
                await rename(temporary, path);
            } else {
                try {
                    await link(temporary, path);
                } catch (error) {
                    if (error.code === "EEXIST") return conflict();
                    throw error;
                }
            }
            return reply(201, {
                path,
                bytes: size,
                sha256: checksum,
            });
        } catch (error) {
            if (error.code === "ENOSPC")
                return reply(507, {
                    code: "workspace_storage_full",
                    error: "保存失败：Workspace 存储空间不足。",
                });
            if (error.code === "EROFS")
                return reply(503, {
                    code: "workspace_read_only",
                    error: "保存失败：Workspace 为只读。请在恢复写入后重试。",
                });
            return reply(503, {
                code: "workspace_save_failed",
                error: "保存失败，请检查 Workspace 后重试。",
            });
        } finally {
            if (stage)
                await rm(stage, { recursive: true, force: true }).catch(() => {
                    cleanup = undefined;
                });
            active = undefined;
        }
    };
}

export function apply(ctx) {
    const handler = uploadTo("/workspace");
    ctx.effect(
        () =>
            ctx.connection.fetch.register({
                path: endpoint,
                methods: ["POST"],
                requestBody: "streaming",
                fetch: handler,
            }),
        "Bento Workspace PDF import",
    );
    for (const resource of ["limits", "file"]) {
        ctx.effect(
            () =>
                ctx.connection.fetch.register({
                    path: endpoint + "/" + resource,
                    methods: ["GET"],
                    requestBody: "buffered",
                    fetch: handler,
                }),
            "Bento Workspace PDF " + resource,
        );
    }
    ctx.effect(
        () =>
            ctx.connection.fetch.register({
                path: mutationEndpoint,
                methods: ["GET", "POST"],
                requestBody: "buffered",
                fetch: handler,
            }),
        "Bento Workspace PDF mutation",
    );
}
