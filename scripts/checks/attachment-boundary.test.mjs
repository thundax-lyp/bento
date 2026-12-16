// Run inside a fresh, disposable OpenShell image, without a Workspace mount.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import fs from "node:fs/promises";
import { syncBuiltinESMExports } from "node:module";
import test from "node:test";

test("attachment publication syncs Workspace and propagates failures", async (t) => {
    const { LocalAttachmentStore } = await import(
        "/usr/local/lib/node_modules/@deepseek-ai/dsh/node_modules/@deepseek-ai/dsh-attachment-local/lib/index.js"
    );
    const save = (home) => LocalAttachmentStore.prototype.saveFileStream.call(
        { root: home + "/attachments/v1" },
        { name: "sample.txt", data: [Buffer.from("sample")] },
    );
    const original = fs.open;
    const opened = [];
    let fail = true;
    t.mock.method(fs, "open", async (path, ...args) => {
        opened.push(path);
        if (path === "/" || (path === "/workspace" && fail))
            throw Object.assign(new Error("denied"), { code: "EACCES", path });
        return original(path, ...args);
    });
    syncBuiltinESMExports();
    try {
        const home = "/workspace/.dsh";
        await assert.rejects(save(home), { code: "EACCES", path: "/workspace" });
        fail = false;
        opened.length = 0;
        const [a, b] = await Promise.all([save(home), save(home)]);
        assert.deepEqual(a, b);
        assert.equal(a.attachmentId, "sha256:" + createHash("sha256").update("sample").digest("hex"));
        assert.ok(opened.includes("/workspace"));
        assert.ok(!opened.includes("/"));
        await assert.rejects(save("/tmp/other-home"), { code: "EACCES", path: "/" });
    } finally {
        t.mock.restoreAll();
        syncBuiltinESMExports();
    }
});
