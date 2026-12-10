import { createHash } from "node:crypto";
import {
    link,
    lstat,
    mkdtemp,
    readdir,
    realpath,
    rm,
    writeFile,
} from "node:fs/promises";
import { join } from "node:path";

const endpoint = "/api/bento/workspace-pdf";
const limits = {
    maxBytes: 256 * 1024,
    workspaceQuotaBytes: 1024 * 1024,
    maxInFlight: 1,
};
const stagingName = /^\.bento-pdf-[a-zA-Z0-9]{6}$/;
export const inject = ["connection"];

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
        if (total >= limits.workspaceQuotaBytes) break;
    }
    return total;
}

const conflict = () =>
    reply(409, {
        code: "file_exists",
        error: "同名文件已存在。原文件已保留，请改名后重试。",
    });

function validName(name) {
    return /^[\p{L}\p{N}][\p{L}\p{N} _.-]*\.pdf$/iu.test(name) &&
        Buffer.byteLength(name) <= 180 && name.trim() === name;
}

async function locate(root, request) {
    const paths = new URL(request.url).searchParams.getAll("path");
    const prefix = root + "/";
    const name = paths[0]?.startsWith(prefix) ? paths[0].slice(prefix.length) : paths[0] ?? "";
    if (paths.length !== 1 || !validName(name))
        return reply(400, { error: "请输入 PDF 文件名或 Workspace 内的完整保存路径。" });
    if ((await realpath(root).catch(() => null)) !== root)
        return reply(503, { error: "Workspace 挂载不可用。" });
    const path = join(root, name);
    try {
        const info = await lstat(path);
        if (info.isFile())
            return reply(200, { path, bytes: info.size });
    } catch (error) {
        if (error.code !== "ENOENT")
            return reply(503, { error: "无法查询 Workspace，请重试。" });
    }
    return reply(404, { error: "Workspace 中未找到该 PDF。" });
}

export function uploadTo(root) {
    // One admitted member and one DSH writer process own this Workspace.
    let inFlight = false;
    return async (request) => {
        if (request.method === "GET")
            return new URL(request.url).pathname === endpoint + "/file"
                ? locate(root, request)
                : reply(200, { ...limits, inFlight });
        const params = new URL(request.url).searchParams;
        const names = params.getAll("name");
        const name = names[0] ?? "";
        if (names.length !== 1 || !validName(name)) {
            return reply(400, { error: "文件名必须是单个 PDF 文件名。" });
        }
        if (
            request.headers.get("Content-Type") !== "application/pdf" ||
            !request.body
        ) {
            return reply(415, { error: "请选择 PDF 文件。" });
        }
        if (inFlight)
            return reply(409, {
                code: "import_in_progress",
                error: "已有 PDF 正在导入，请等候完成。",
            });
        inFlight = true;
        let stage;
        try {
            const chunks = [];
            let size = 0;
            for await (const chunk of request.body) {
                size += chunk.byteLength;
                if (size > limits.maxBytes)
                    return reply(413, {
                        code: "file_too_large",
                        error: "PDF 大小上限为 256 KiB。",
                    });
                chunks.push(chunk);
            }
            const bytes = Buffer.concat(chunks, size);
            if (bytes.subarray(0, 5).toString() !== "%PDF-") {
                return reply(415, { error: "文件内容缺少 PDF 签名。" });
            }
            if (request.signal.aborted)
                return reply(400, { error: "上传已取消。" });
            if ((await realpath(root)) !== root) {
                return reply(503, { error: "Workspace 挂载不可用。" });
            }
            const path = join(root, name);
            try {
                await lstat(path);
                return conflict();
            } catch (error) {
                if (error.code !== "ENOENT") throw error;
            }
            if (
                (await workspaceBytes(root)) + size >
                limits.workspaceQuotaBytes
            ) {
                return reply(507, {
                    code: "workspace_quota_exceeded",
                    error: "Workspace 导入额度不足，上限为 1 MiB。",
                });
            }
            stage = await mkdtemp(join(root, ".bento-pdf-"));
            const temporary = join(stage, "upload");
            await writeFile(temporary, bytes, { flag: "wx", mode: 0o600 });
            if (request.signal.aborted)
                return reply(400, { error: "上传已取消。" });
            // A same-filesystem hard link publishes complete bytes and never replaces an existing leaf.
            try {
                await link(temporary, path);
            } catch (error) {
                if (error.code === "EEXIST") return conflict();
                throw error;
            }
            return reply(201, {
                path,
                bytes: size,
                sha256: createHash("sha256").update(bytes).digest("hex"),
            });
        } catch (error) {
            if (error.code === "ENOSPC")
                return reply(507, {
                    code: "workspace_storage_full",
                    error: "Workspace 存储空间不足。",
                });
            return reply(503, { error: "保存失败，请检查 Workspace 后重试。" });
        } finally {
            if (stage)
                await rm(stage, { recursive: true, force: true }).catch(
                    () => {},
                );
            inFlight = false;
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
}
