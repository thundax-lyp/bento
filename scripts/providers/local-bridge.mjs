import { chmod, open, rename } from "node:fs/promises";
import { createServer } from "node:http";
import { dirname } from "node:path";

export class BindingMismatch extends Error {}
export class Pending extends Error {}

export async function atomicWrite(path, bytes) {
    const temporary = path + ".part";
    const file = await open(temporary, "w", 0o600);
    try {
        await file.writeFile(bytes);
        await file.sync();
    } finally {
        await file.close();
    }
    await rename(temporary, path);
    const directory = await open(dirname(path), "r");
    try {
        await directory.sync();
    } finally {
        await directory.close();
    }
}

export function serveProvider(socket, provider) {
    const active = new Set();
    const inspections = new Map();
    const server = createServer(async (req, res) => {
        if (
            req.method !== "POST" ||
            !["/ensure", "/inspect", "/release", "/reopen"].includes(req.url)
        ) {
            res.writeHead(404).end();
            return;
        }
        let key;
        try {
            const data = [];
            let size = 0;
            for await (const chunk of req) {
                size += chunk.length;
                if (size > 8192) throw new BindingMismatch();
                data.push(chunk);
            }
            const input = JSON.parse(Buffer.concat(data).toString());
            const owner = provider.allocation(
                req.url === "/reopen" ? input.Released : input,
            );
            if (req.url !== "/inspect") {
                if (active.has(owner.WorkspaceID)) throw new Pending();
                key = owner.WorkspaceID;
                active.add(key);
            }
            const record = await provider.readRecord(owner);
            let result;
            if (req.url === "/inspect") {
                const inspectionKey = JSON.stringify([owner, record]);
                let inspection = inspections.get(inspectionKey);
                if (!inspection) {
                    inspection = provider
                        .inspect(owner, record)
                        .finally(() => inspections.delete(inspectionKey));
                    inspections.set(inspectionKey, inspection);
                }
                result = await inspection;
            } else {
                result = await provider[req.url.slice(1)](owner, record, input);
            }
            if (result)
                res.writeHead(200, {
                    "Content-Type": "application/json",
                    "Cache-Control": "no-store",
                }).end(JSON.stringify(result));
            else res.writeHead(204).end();
        } catch (error) {
            if (
                !(error instanceof Pending) &&
                !(error instanceof BindingMismatch)
            ) {
                console.error(
                    "Local provider operation failed:",
                    req.url,
                    error.name,
                    error.code ?? "",
                );
            }
            res.writeHead(error instanceof BindingMismatch ? 409 : 503).end();
        } finally {
            if (key) active.delete(key);
        }
    });
    server.on("error", (error) => {
        console.error("Local provider listen failed:", error.code);
        process.exitCode = 1;
    });
    process.umask(0o077);
    server.listen(socket, async () => {
        await chmod(socket, 0o600);
        console.log("Local provider listening");
    });
    process.on("SIGTERM", () => server.close(provider.shutdown));
}
export function pdfLimitEnvironment(env = process.env) {
    return Object.fromEntries(
        ["BENTO_PDF_MAX_BYTES", "BENTO_PDF_WORKSPACE_QUOTA_BYTES"]
            .filter((name) => env[name])
            .map((name) => [name, env[name]]),
    );
}
