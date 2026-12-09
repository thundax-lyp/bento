import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
    mkdir,
    mkdtemp,
    readFile,
    rm,
    symlink,
    writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("./ben-a02-pdf.mjs", import.meta.url));
const bytes = Buffer.from("%PDF-fixture-readback");
const digest = createHash("sha256").update(bytes).digest("hex");

async function run(t, modify = async () => {}) {
    const temp = await mkdtemp(join(tmpdir(), "bento-a02-test-"));
    t.after(() => rm(temp, { recursive: true, force: true }));
    const root = join(temp, "workspace");
    await mkdir(root);
    await writeFile(join(root, "sample.pdf"), bytes);
    const prior = {
        scenario: "BEN-A02",
        result: "passed",
        source: { bytes: bytes.length, sha256: digest },
        workspaceImport: {
            result: "passed",
            relativePath: "sample.pdf",
            sha256: digest,
        },
        binding: { workspaceId: "space", pvcUid: "pvc", instanceId: "old" },
    };
    const config = {
        workspaceMount: root,
        importEvidence: join(temp, "import.json"),
        lifecycle: "stop",
        binding: { ...prior.binding, instanceId: "new" },
    };
    await modify({ prior, config, root, temp });
    await writeFile(config.importEvidence, JSON.stringify(prior));
    const configPath = join(temp, "config.json");
    await writeFile(configPath, JSON.stringify(config));
    const outputPath = join(temp, "evidence.json");
    const result = spawnSync(
        process.execPath,
        [script, "verify-readback", configPath, outputPath],
        { encoding: "utf8" },
    );
    assert.ifError(result.error);
    return { result, evidence: JSON.parse(await readFile(outputPath, "utf8")) };
}

test("checks the original path and digest after stop or release", async (t) => {
    for (const lifecycle of ["stop", "release"]) {
        const { result, evidence } = await run(t, ({ config }) => {
            config.lifecycle = lifecycle;
        });
        assert.equal(result.status, 0, result.stderr);
        assert.equal(evidence.readback.relativePath, "sample.pdf");
        assert.equal(evidence.readback.sha256, digest);
        assert.equal(evidence.readback.lifecycle, lifecycle);
    }
});

test("a session attachment is insufficient as original Workspace import evidence", async (t) => {
    const { result, evidence } = await run(t, ({ prior }) => {
        prior.workspaceImport.result = "blocked";
    });
    assert.equal(result.status, 1);
    assert.match(evidence.failure.reason, /Workspace import is required/);
});

test("rejects a different PVC and reuse of the old instance", async (t) => {
    for (const [key, value, reason] of [
        ["pvcUid", "different", /PVC identity changed/],
        ["instanceId", "old", /new environment instance/],
    ]) {
        const { result, evidence } = await run(t, ({ config }) => {
            config.binding[key] = value;
        });
        assert.equal(result.status, 1);
        assert.match(evidence.failure.reason, reason);
    }
});

test("rejects same-size changes and symlink readback", async (t) => {
    const changed = await run(t, ({ root }) =>
        writeFile(join(root, "sample.pdf"), Buffer.alloc(bytes.length)),
    );
    assert.equal(changed.result.status, 1);
    assert.match(changed.evidence.failure.reason, /digest differs/);
    const linked = await run(t, async ({ prior, root, temp }) => {
        await writeFile(join(temp, "outside.pdf"), bytes);
        await symlink(join(temp, "outside.pdf"), join(root, "link.pdf"));
        prior.workspaceImport.relativePath = "link.pdf";
    });
    assert.equal(linked.result.status, 1);
    assert.match(linked.evidence.failure.reason, /crosses a symlink/);
});
