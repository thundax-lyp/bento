import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
    copyFileSync,
    mkdirSync,
    mkdtempSync,
    readFileSync,
    realpathSync,
    rmSync,
    symlinkSync,
    writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

test("apply_patch formats only edited code and supported documents", (t) => {
    const root = realpathSync(mkdtempSync(join(tmpdir(), "bento-hook-")));
    t.after(() => rmSync(root, { recursive: true, force: true }));
    mkdirSync(join(root, "scripts/hooks"), { recursive: true });
    mkdirSync(join(root, "docs"));
    symlinkSync(
        realpathSync(new URL("../../node_modules", import.meta.url)),
        join(root, "node_modules"),
        "dir",
    );
    const hook = join(root, "scripts/hooks/prettier.mjs");
    copyFileSync(new URL("./prettier.mjs", import.meta.url), hook);
    const sources = {
        "sample.go": "package sample\nfunc f(){}",
        "sample.js": "let x=1",
        "sample.mjs": "let y=2",
        "sample.html": "<p>Hello</p>",
        "docs/sample.md": "# Title",
        "docs/sample.json": '{"a":1}',
        "docs/sample.yaml": "a:   1",
        "scripts/ignored.json": '{"a":1}',
        "unchanged.js": "let z=3",
    };
    for (const [name, source] of Object.entries(sources))
        writeFileSync(join(root, name), source);
    const patch = Object.keys(sources)
        .filter((name) => name !== "unchanged.js")
        .map((name) => "*** Update File: " + name)
        .join("\n");
    const apply = (success) =>
        execFileSync(process.execPath, [hook], {
            cwd: root,
            input: JSON.stringify({
                tool_name: "apply_patch",
                cwd: root,
                tool_input: { patch },
                tool_response: { success },
            }),
        });
    const read = (name) => readFileSync(join(root, name), "utf8");
    apply(false);
    for (const [name, source] of Object.entries(sources))
        assert.equal(read(name), source);
    apply(true);
    for (const [name, source] of Object.entries(sources)) {
        if (name === "unchanged.js" || name === "scripts/ignored.json")
            assert.equal(read(name), source);
        else assert.notEqual(read(name), source, name);
    }
    assert.equal(read("sample.go"), "package sample\n\nfunc f() {}\n");
    assert.match(read("sample.js"), /let x = 1/);
});
