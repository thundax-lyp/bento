import assert from "node:assert/strict";
import {
    mkdir,
    mkdtemp,
    readFile,
    readdir,
    realpath,
    rm,
    symlink,
    writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { uploadTo } from "./host.mjs";

const bytes = Buffer.from("%PDF-1.4\nfixture\n");
function request(name, body = bytes) {
    const query = new URLSearchParams({ name });
    return new Request(
        "https://workspace.example/api/bento/workspace-pdf?" + query,
        {
            method: "POST",
            headers: { "Content-Type": "application/pdf" },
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

test("quota counts nested user files while excluding DSH Home and staging", async (t) => {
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
        ".bento-pdf-ABC123",
        ".dsh",
        "documents",
        "fits.pdf",
    ]);
    assert.equal((await upload(request("fits.pdf"))).status, 409);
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
