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
