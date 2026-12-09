import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";
import { fileURLToPath } from "node:url";

const directory = mkdtempSync(join(tmpdir(), "bento-pr-title-"));
const eventPath = join(directory, "event.json");
const script = fileURLToPath(new URL("pr-title.mjs", import.meta.url));
after(() => rmSync(directory, { recursive: true, force: true }));

function run(event) {
    writeFileSync(eventPath, event);
    const result = spawnSync(process.execPath, [script], {
        env: { ...process.env, GITHUB_EVENT_PATH: eventPath },
        encoding: "utf8",
    });
    assert.ifError(result.error);
    return result;
}

const cases = [
    [
        "PR #6 previous title",
        "feat(workspace): 持久化默认 Workspace 并分配 Kubernetes 沙盒",
        "Type(scope/module)",
    ],
    [
        "PR #7 previous title",
        "fix(workspace): 核对当前沙盒就绪状态与 Pod 地址",
        "Type(scope/module)",
    ],
    [
        "PR #6 current title",
        "Feat(apps/bento-server): 持久化默认 Workspace 并分配 Kubernetes 沙盒",
    ],
    [
        "PR #7 current title",
        "Fix(apps/bento-server): 核对当前沙盒就绪状态与 Pod 地址",
    ],
    [
        "lowercase Type",
        "fix(apps/bento-server): Workspace",
        "case-sensitive Type",
    ],
    [
        "unknown Type",
        "Feature(apps/bento-server): Workspace",
        "case-sensitive Type",
    ],
    [
        "unregistered scope/module",
        "Fix(apps/workspace): Workspace",
        "registered scope/module",
    ],
    [
        "missing separator space",
        "Fix(apps/bento-server):Workspace",
        "one space after the colon",
    ],
    [
        "duplicate separator space",
        "Fix(apps/bento-server):  Workspace",
        "one space after the colon",
    ],
    ["empty description", "Fix(apps/bento-server): ", "non-empty description"],
    [
        "multiline description",
        "Fix(apps/bento-server): Workspace\n::warning::invalid",
        "non-empty description",
    ],
    ["missing title", undefined, "Type(scope/module)"],
    ["shell syntax remains text", "CI(repo/ci): 检查$(printf ok)与`echo test`"],
];

for (const [name, title, expectedError] of cases) {
    test(name, () => {
        const result = run(JSON.stringify({ pull_request: { title } }));
        assert.equal(result.status, expectedError ? 1 : 0, result.stderr);
        if (expectedError) {
            assert.ok(result.stderr.includes(expectedError), result.stderr);
            assert.ok(result.stderr.includes("Edit the PR title"));
        } else {
            assert.equal(
                result.stdout.trim(),
                "Bento PR title matches the repository rules.",
            );
            assert.equal(result.stderr, "");
        }
    });
}

test("malformed event JSON fails with a safe diagnostic", () => {
    const result = run("not JSON");
    assert.equal(result.status, 1);
    assert.match(result.stderr, /Could not read the pull request event JSON/);
});
