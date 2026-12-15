import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import {
    mkdir,
    mkdtemp,
    readFile,
    readdir,
    realpath,
    rm,
    stat,
    symlink,
    writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { uploadTo } from "./host.mjs";

const bytes = Buffer.from("%PDF-1.4\nfixture\n");
const endpoint = "https://workspace.example/api/bento/workspace-pdf";
const sha256 = (body) => createHash("sha256").update(body).digest("hex");
function request(name, body = bytes, digest) {
    const query = new URLSearchParams({ name });
    if (digest) query.set("sha256", digest);
    return new Request(
        endpoint + "?" + query,
        {
            method: "POST",
            headers: { "Content-Type": "application/pdf", "Content-Length": String(Buffer.byteLength(body)) },
            body,
        },
    );
}

async function workspace(t) {
    const root = await realpath(await mkdtemp(join(tmpdir(), "bento-pdf-")));
    t.after(() => rm(root, { recursive: true, force: true }));
    return root;
}

test("publishes one complete file when same-name uploads race", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const other = Buffer.from("%PDF-1.4\nreplacement\n");
    const responses = await Promise.all([
        upload(request("样例.pdf")),
        upload(request("样例.pdf", other)),
    ]);
    assert.deepEqual(
        responses.map((response) => response.status).sort(),
        [201, 409],
    );
    const winner = responses.findIndex((response) => response.status === 201);
    assert.equal((await responses[winner].json()).path, join(root, "样例.pdf"));
    assert.deepEqual(
        await readFile(join(root, "样例.pdf")),
        winner === 0 ? bytes : other,
    );
    assert.deepEqual(await readdir(root), ["样例.pdf"]);
});

test("rejects path names and preserves an existing symlink leaf", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const sibling = await workspace(t);
    const original = join(sibling, "target.pdf");
    await writeFile(original, "original");
    await symlink(original, join(root, "link.pdf"));
    for (const name of ["../target.pdf", "sub/file.pdf", "C:\\target.pdf"]) {
        assert.equal((await upload(request(name))).status, 400);
    }
    assert.equal((await upload(request("link.pdf"))).status, 409);
    assert.equal(await readFile(original, "utf8"), "original");
    assert.deepEqual(await readdir(root), ["link.pdf"]);
});

test("refuses redirected Workspace roots and unsupported bytes", async (t) => {
    const root = await workspace(t);
    const actual = join(root, "storage");
    await mkdir(actual);
    const alias = join(root, "workspace");
    await symlink(actual, alias);
    assert.equal((await uploadTo(alias)(request("valid.pdf"))).status, 503);
    assert.equal(
        (await uploadTo(actual)(request("invalid.pdf", Buffer.from("not PDF"))))
            .status,
        415,
    );
    assert.deepEqual(await readdir(actual), []);
});

test("enforces the byte ceiling before publishing", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const candidate = Buffer.alloc(256 * 1024 + 1, 0x20);
    bytes.copy(candidate);
    assert.equal(
        (await upload(request("too-large.pdf", candidate))).status,
        413,
    );
    assert.deepEqual(await readdir(root), []);
    assert.equal(
        (await upload(request("limit.pdf", candidate.subarray(0, -1)))).status,
        201,
    );
    assert.deepEqual(await readdir(root), ["limit.pdf"]);
});

test("holds one admission across an incomplete body and releases it after cancellation", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const abort = new AbortController();
    let stream;
    const first = upload(
        new Request(
            "https://workspace.example/api/bento/workspace-pdf?name=held.pdf",
            {
                method: "POST",
                headers: { "Content-Type": "application/pdf" },
                body: new ReadableStream({
                    start(controller) {
                        stream = controller;
                        controller.enqueue(bytes);
                    },
                }),
                duplex: "half",
                signal: abort.signal,
            },
        ),
    );
    const competing = await upload(request("second.pdf"));
    assert.equal(competing.status, 409);
    assert.equal((await competing.json()).code, "import_in_progress");
    abort.abort();
    stream.close();
    assert.equal((await first).status, 400);
    assert.deepEqual(await readdir(root), []);
    assert.equal((await upload(request("second.pdf"))).status, 201);
});

test("quota counts nested user files while excluding DSH Home and recovering stale staging", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    for (const dir of ["documents", ".dsh", ".bento-pdf-ABC123"]) {
        await mkdir(join(root, dir));
    }
    await writeFile(join(root, ".dsh", "history"), Buffer.alloc(1024 * 1024));
    await writeFile(
        join(root, ".bento-pdf-ABC123", "upload"),
        Buffer.alloc(256 * 1024),
    );
    await writeFile(
        join(root, "documents", "existing"),
        Buffer.alloc(1024 * 1024 - bytes.length),
    );
    assert.equal((await upload(request("fits.pdf"))).status, 201);
    const rejected = await upload(request("over.pdf"));
    assert.equal(rejected.status, 507);
    assert.equal((await rejected.json()).code, "workspace_quota_exceeded");
    assert.deepEqual(await readFile(join(root, "fits.pdf")), bytes);
    assert.deepEqual((await readdir(root)).sort(), [
        ".dsh",
        "documents",
        "fits.pdf",
    ]);
    assert.equal((await upload(request("fits.pdf"))).status, 409);
});

function verifyVersion(upload, path, body = bytes) {
    const query = new URLSearchParams({ path, sha256: sha256(body) });
    return upload(new Request(endpoint + "/file?" + query));
}

function mutation(upload, query, method = "GET") {
    return upload(new Request(endpoint + "/mutation?" + new URLSearchParams(query), { method }));
}

test("rename and delete contend on the observed file without double application", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const path = "source.pdf";
    const to = "renamed.pdf";
    assert.equal((await upload(request(path))).status, 201);
    const { source } = await (await mutation(upload, { path })).json();
    const [renamed, removed] = await Promise.all([
        mutation(upload, { path, to, version: source.version }, "POST"),
        mutation(upload, { path, version: source.version }, "POST"),
    ]);
    assert.equal(renamed.status, 200);
    assert.equal(removed.status, 409);
    assert.equal((await removed.json()).code, "file_operation_in_progress");
    const state = await (await mutation(upload, { path, to })).json();
    assert.equal(state.source, null);
    assert.equal(state.destination.identity, source.identity);
    assert.deepEqual(await readFile(join(root, to)), bytes);
    assert.deepEqual(await readdir(root), [to]);
});

test("mutations reject invalid paths, symlink sources and occupied targets", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const path = "original.pdf";
    const alias = "alias.pdf";
    assert.equal((await upload(request(path))).status, 201);
    await symlink(join(root, path), join(root, alias));
    const { source } = await (await mutation(upload, { path: join(root, path) })).json();
    const version = source.version;
    assert.equal((await mutation(upload, { path, to: "../outside.pdf", version }, "POST")).status, 400);
    const sourceAlias = await mutation(upload, { path: alias, version }, "POST");
    assert.equal(sourceAlias.status, 409);
    assert.equal((await sourceAlias.json()).code, "version_mismatch");
    const targetAlias = await mutation(upload, { path, to: alias, version }, "POST");
    assert.equal(targetAlias.status, 409);
    assert.equal((await targetAlias.json()).code, "file_exists");
    assert.deepEqual(await readFile(join(root, path)), bytes);
    assert.deepEqual(await readFile(join(root, alias)), bytes);
});

test("an interrupted transfer with a valid PDF prefix cannot publish", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const name = "interrupted.pdf";
    const prefix = bytes.subarray(0, 7);
    const truncated = await upload(request(name, prefix, sha256(bytes)));
    assert.equal(truncated.status, 400);
    assert.equal((await truncated.json()).code, "incomplete_upload");
    const query = new URLSearchParams({ name, sha256: sha256(bytes) });
    let controller;
    const transfer = upload(new Request(endpoint + "?" + query, {
        method: "POST",
        headers: { "Content-Type": "application/pdf" },
        body: new ReadableStream({
            start(stream) {
                controller = stream;
                stream.enqueue(prefix);
            },
        }),
        duplex: "half",
    }));
    assert.equal((await upload(request(name, bytes, sha256(bytes)))).status, 409);
    controller.error(new Error("transport disconnected"));
    assert.equal((await transfer).status, 503);
    const reopened = uploadTo(root);
    assert.equal((await verifyVersion(reopened, name)).status, 404);
    assert.deepEqual(await readdir(root), []);
    assert.equal((await reopened(request(name, bytes, sha256(bytes)))).status, 201);
});

test("a killed writer leaves only staging, which the first lookup after reopen removes", { timeout: 10000 }, async (t) => {
    const root = await workspace(t);
    const name = "interrupted.pdf";
    const script = `
        import fs from "node:fs/promises";
        import { syncBuiltinESMExports } from "node:module";
        const open = fs.open;
        fs.open = async (...args) => {
            const file = await open(...args);
            if (args[1] === "wx") {
                const write = file.writeFile.bind(file);
                file.writeFile = async bytes => {
                    await write(bytes.subarray(0, 7));
                    process.stdout.write("partial write\\n");
                    await new Promise(() => {});
                };
            }
            return file;
        };
        syncBuiltinESMExports();
        const { uploadTo } = await import(${JSON.stringify(new URL("./host.mjs", import.meta.url).href)});
        setInterval(() => {}, 1000);
        await uploadTo(process.argv[1])(new Request(${JSON.stringify(endpoint + "?name=" + name + "&sha256=" + sha256(bytes))}, {
            method: "POST",
            headers: { "Content-Type": "application/pdf" },
            body: ${JSON.stringify(bytes.toString())},
        }));
        process.exit(1);
    `;
    const child = spawn(process.execPath, ["--input-type=module", "--eval", script, root]);
    const exit = once(child, "exit");
    t.after(() => child.kill("SIGKILL"));
    const marker = await Promise.race([
        once(child.stdout, "data").then(([chunk]) => chunk.toString()),
        exit.then(() => "writer exited early"),
    ]);
    assert.equal(marker, "partial write\n");
    const [stage] = await readdir(root);
    assert.match(stage, /^\.bento-pdf-/);
    assert.deepEqual(await readFile(join(root, stage, "upload")), bytes.subarray(0, 7));
    child.kill("SIGKILL");
    assert.deepEqual(await exit, [null, "SIGKILL"]);
    const reopened = uploadTo(root);
    assert.equal((await verifyVersion(reopened, name)).status, 404);
    assert.deepEqual(await readdir(root), []);
    assert.equal((await reopened(request(name, bytes, sha256(bytes)))).status, 201);
});

test("a lost success receipt can be reconciled and retried across a reopen", async (t) => {
    const root = await workspace(t);
    const name = "receipt.pdf";
    const path = join(root, name);
    const digest = sha256(bytes);
    assert.equal((await uploadTo(root)(request(name, bytes, digest))).status, 201);
    const original = await stat(path);
    const reopened = uploadTo(root);
    const version = { path, bytes: bytes.length, sha256: digest };
    for (const lookup of [name, path]) {
        const found = await verifyVersion(reopened, lookup);
        assert.equal(found.status, 200);
        assert.deepEqual(await found.json(), version);
    }
    const other = Buffer.from("%PDF-1.4\nchanged\n");
    const mismatch = await verifyVersion(reopened, name, other);
    assert.equal(mismatch.status, 409);
    assert.equal((await mismatch.json()).code, "version_mismatch");
    assert.equal((await reopened(request(name, other, sha256(other)))).status, 409);
    const retry = await reopened(request(name, bytes, digest));
    assert.equal(retry.status, 200);
    assert.deepEqual(await retry.json(), version);
    const after = await stat(path);
    assert.equal(after.ino, original.ino);
    assert.equal(after.mtimeMs, original.mtimeMs);
    assert.deepEqual(await readFile(path), bytes);
    assert.deepEqual(await readdir(root), [name]);
});

test("two uploads cannot both claim the last quota bytes", async (t) => {
    const root = await workspace(t);
    await writeFile(
        join(root, "existing"),
        Buffer.alloc(1024 * 1024 - bytes.length),
    );
    const upload = uploadTo(root);
    const [first, second] = await Promise.all([
        upload(request("first.pdf")),
        upload(request("second.pdf")),
    ]);
    assert.equal(first.status, 201);
    assert.equal(second.status, 409);
    assert.equal((await second.json()).code, "import_in_progress");
    assert.equal((await upload(request("second.pdf"))).status, 507);
    assert.deepEqual((await readdir(root)).sort(), ["existing", "first.pdf"]);
});

test("locates a saved PDF after recreating the Workspace handler", async (t) => {
    const root = await workspace(t);
    const name = "会议 记录.pdf";
    const path = join(root, name);
    assert.equal((await uploadTo(root)(request(name))).status, 201);
    const reopened = uploadTo(root);
    const find = (value) =>
        reopened(
            new Request(
                "https://workspace.example/api/bento/workspace-pdf/file?" +
                    new URLSearchParams({ path: value }),
            ),
        );

    for (const value of [name, path]) {
        const result = await find(value);
        assert.equal(result.status, 200);
        assert.deepEqual(await result.json(), { path, bytes: bytes.length });
    }
    await symlink(path, join(root, "alias.pdf"));
    await mkdir(join(root, "directory.pdf"));
    for (const value of ["missing.pdf", "alias.pdf", "directory.pdf"]) {
        assert.equal((await find(value)).status, 404);
    }
    for (const value of ["../会议 记录.pdf", "/elsewhere/会议 记录.pdf"]) {
        assert.equal((await find(value)).status, 400);
    }
    assert.deepEqual(await readFile(path), bytes);
});

test("configured byte limits control the status endpoint and uploads", async (t) => {
    const keys = ["BENTO_PDF_MAX_BYTES", "BENTO_PDF_WORKSPACE_QUOTA_BYTES"];
    const previous = keys.map((key) => process.env[key]);
    let configuredUploadTo;
    try {
        process.env[keys[0]] = "32";
        process.env[keys[1]] = "63";
        ({ uploadTo: configuredUploadTo } = await import("./host.mjs?configured-byte-limits"));
    } finally {
        keys.forEach((key, index) => {
            if (previous[index] === undefined) delete process.env[key];
            else process.env[key] = previous[index];
        });
    }
    const memberRoot = await workspace(t);
    const otherRoot = await workspace(t);
    const upload = configuredUploadTo(memberRoot);
    const otherUpload = configuredUploadTo(otherRoot);
    const limits = await (await upload(new Request(endpoint + "/limits"))).json();
    assert.deepEqual(limits, { maxBytes: 32, workspaceQuotaBytes: 63, maxInFlight: 1, inFlight: false });
    const atLimit = Buffer.from("%PDF-".padEnd(32, " "));
    assert.equal((await upload(request("boundary.pdf", atLimit))).status, 201);
    assert.equal((await upload(request("oversized.pdf", Buffer.concat([atLimit, Buffer.from(" ")])))).status, 413);
    const [overQuota, otherSaved] = await Promise.all([
        upload(request("over-quota.pdf", atLimit)),
        otherUpload(request("boundary.pdf", bytes)),
    ]);
    assert.equal(overQuota.status, 507);
    assert.equal((await overQuota.json()).code, "workspace_quota_exceeded");
    assert.equal(otherSaved.status, 201);
    assert.deepEqual(await readFile(join(memberRoot, "boundary.pdf")), atLimit);
    assert.deepEqual(await readFile(join(otherRoot, "boundary.pdf")), bytes);
    assert.deepEqual(await readdir(memberRoot), ["boundary.pdf"]);
    const { source } = await (await mutation(upload, { path: "boundary.pdf" })).json();
    assert.equal((await mutation(upload, { path: "boundary.pdf", version: source.version }, "POST")).status, 200);
    assert.equal((await upload(request("over-quota.pdf", atLimit))).status, 201);
    assert.deepEqual(await readdir(memberRoot), ["over-quota.pdf"]);
    assert.deepEqual(await readFile(join(memberRoot, "over-quota.pdf")), atLimit);
    assert.deepEqual(await readFile(join(otherRoot, "boundary.pdf")), bytes);
});

test("replacement requires the same target version and upload, and replay preserves the receipt", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const name = "replace.pdf";
    const path = join(root, name);
    const next = Buffer.from("%PDF-new");
    await writeFile(path, bytes);
    async function offer() {
        const response = await upload(request(name, next, sha256(next)));
        assert.equal(response.status, 409);
        const { confirmation } = await response.json();
        assert.match(confirmation, /^[a-f0-9]{64}$/);
        return confirmation;
    }
    function confirm(token, body = next, signal) {
        const original = request(name, body, sha256(body));
        return upload(new Request(original.url + "&confirm=" + token, {
            method: "POST", headers: original.headers, body, signal,
        }));
    }
    const first = await offer();
    assert.equal((await confirm(first, Buffer.from("%PDF-another"))).status, 409);
    assert.equal((await confirm(first, next, AbortSignal.abort())).status, 400);
    assert.deepEqual(await readFile(path), bytes);
    await writeFile(path, Buffer.from("%PDF-changed"));
    assert.equal((await confirm(first)).status, 409);
    const second = await offer();
    const saved = await confirm(second);
    assert.equal(saved.status, 201);
    const replay = await confirm(second);
    assert.equal(replay.status, 200);
    assert.deepEqual(await replay.json(), await saved.json());
    assert.deepEqual(await readFile(path), next);
    await rm(path);
    assert.equal((await confirm(second)).status, 409);
    assert.deepEqual(await readdir(root), []);
});

test("replacement charges only the size delta and leaves a full workspace untouched on rejection", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const name = "full.pdf";
    const path = join(root, name);
    await writeFile(path, bytes);
    await writeFile(join(root, "other"), Buffer.alloc(1024 * 1024 - bytes.length));
    async function replace(body) {
        const original = request(name, body, sha256(body));
        const { confirmation } = await (await upload(original)).json();
        return upload(new Request(original.url + "&confirm=" + confirmation, {
            method: "POST", headers: original.headers, body,
        }));
    }
    const larger = Buffer.concat([bytes, Buffer.from(" ")]);
    assert.equal((await replace(larger)).status, 507);
    assert.deepEqual(await readFile(path), bytes);
    const sameSize = Buffer.from(bytes.toString().replace("fixture", "changed"));
    assert.equal((await replace(sameSize)).status, 201);
    assert.deepEqual(await readFile(path), sameSize);
    assert.deepEqual((await readdir(root)).sort(), [name, "other"]);
});

test("a smaller confirmed replacement frees its size delta exactly once across a retry", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const before = Buffer.concat([bytes, bytes]);
    await writeFile(join(root, "original.pdf"), before);
    await writeFile(join(root, "other"), Buffer.alloc(1024 * 1024 - before.length));

    const original = request("original.pdf", bytes, sha256(bytes));
    const conflict = await upload(original);
    assert.equal(conflict.status, 409);
    const { confirmation } = await conflict.json();
    assert.equal((await upload(request("extra.pdf"))).status, 507);

    const replace = () => upload(new Request(original.url + "&confirm=" + confirmation, {
        method: "POST", headers: original.headers, body: bytes,
    }));
    assert.equal((await replace()).status, 201);
    assert.equal((await replace()).status, 200);
    assert.equal((await upload(request("extra.pdf"))).status, 201);
    assert.equal((await upload(request("excess.pdf"))).status, 507);
    for (const name of ["original.pdf", "extra.pdf"]) {
        assert.deepEqual(await readFile(join(root, name)), bytes);
    }
    assert.deepEqual((await readdir(root)).sort(), ["extra.pdf", "original.pdf", "other"]);
});

for (const action of ["rename", "delete"]) {
    test(`${action} rejects an active replacement and the stale version after publication`, async (t) => {
        const root = await workspace(t);
        const upload = uploadTo(root);
        const path = "source.pdf";
        const next = Buffer.from("%PDF-new-content");
        assert.equal((await upload(request(path))).status, 201);
        const { source } = await (await mutation(upload, { path })).json();
        const query = { path, version: source.version };
        if (action === "rename") query.to = "destination.pdf";
        const offer = request(path, next, sha256(next));
        const conflict = await upload(offer);
        assert.equal(conflict.status, 409);
        const { confirmation } = await conflict.json();
        const { readable, writable } = new TransformStream();
        const writer = writable.getWriter();
        const saving = upload(new Request(offer.url + "&confirm=" + confirmation, {
            method: "POST", headers: offer.headers, body: readable, duplex: "half",
        }));
        await writer.write(next);
        const busy = await mutation(upload, query, "POST");
        assert.equal(busy.status, 409);
        assert.equal((await busy.json()).code, "file_operation_in_progress");
        assert.deepEqual(await readdir(root), [path]);
        assert.deepEqual(await readFile(join(root, path)), bytes);
        await writer.close();
        assert.equal((await saving).status, 201);
        const stale = await mutation(upload, query, "POST");
        assert.equal(stale.status, 409);
        assert.equal((await stale.json()).code, "version_mismatch");
        assert.deepEqual(await readdir(root), [path]);
        assert.deepEqual(await readFile(join(root, path)), next);
        const { source: current } = await (await mutation(upload, { path })).json();
        assert.equal(current.bytes, next.length);
        assert.equal(current.sha256, sha256(next));
    });
}

test("clean EOF without a matching length or digest cannot publish a prefix", async (t) => {
    const root = await workspace(t);
    const upload = uploadTo(root);
    const prefix = bytes.subarray(0, 7);
    assert.equal((await upload(request("old.pdf"))).status, 201);
    for (const name of ["old.pdf", "retry.pdf"]) {
        for (const length of [null, String(bytes.length), "7x", "7, 7"]) {
            const partial = request(name, prefix);
            if (length === null) partial.headers.delete("Content-Length");
            else partial.headers.set("Content-Length", length);
            const response = await upload(partial);
            assert.equal(response.status, 400);
            assert.equal((await response.json()).code, "incomplete_upload");
        }
    }
    assert.deepEqual(await readdir(root), ["old.pdf"]);
    assert.deepEqual(await readFile(join(root, "old.pdf")), bytes);
    const complete = request("retry.pdf", bytes, sha256(bytes));
    complete.headers.delete("Content-Length");
    assert.equal((await upload(complete)).status, 201);
    assert.deepEqual(await readFile(join(root, "retry.pdf")), bytes);
});
