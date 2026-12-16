import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
    mkdtempSync,
    readdirSync,
    readFileSync,
    rmSync,
    writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

test("recovery cleanup continues after a failed removal and preserves the primary error", (t) => {
    const dir = mkdtempSync(join(tmpdir(), "bento-cleanup-"));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    writeFileSync(
        join(dir, "docker"),
        `#!/usr/bin/env node
const fs = require("node:fs");
const args = process.argv.slice(4);
const log = process.env.TMPDIR + "/calls";
fs.appendFileSync(log, args.join(" ") + "\\n");
if (args[0] === "network" && args[1] === "create") {
    if (process.env.FAIL_CREATE) process.exit(1);
    console.log("net");
} else if (args[0] === "run") console.log(args[args.indexOf("--name")+1].split("-").pop());
else if (args.includes("psql") || args.includes("source")) process.exit(1);
`,
        { mode: 0o700 },
    );
    for (const fail of ["1", ""]) {
        const result = spawnSync(
            process.execPath,
            [
                fileURLToPath(
                    new URL("./external-record-smoke.mjs", import.meta.url),
                ),
            ],
            {
                env: {
                    PATH: dir + ":" + process.env.PATH,
                    TMPDIR: dir,
                    DOCKER_CONTEXT: "fixture",
                    BENTO_RECOVERY_DOCKER_CONTEXT: "fixture",
                    FAIL_CREATE: fail,
                },
                encoding: "utf8",
                timeout: 15000,
            },
        );
        assert.equal(result.status, 1, result.stderr);
        assert.deepEqual(readdirSync(dir).sort(), ["calls", "docker"]);
        const calls = readFileSync(join(dir, "calls"), "utf8")
            .trim()
            .split("\n");
        if (fail) {
            assert.equal(calls.length, 1);
            assert.match(result.stderr, /network create/);
        } else {
            assert.match(result.stderr, /psql/);
            assert.match(result.stderr, /rm -fv source/);
            assert.deepEqual(calls.slice(-4), [
                "rm -fv source",
                "rm -fv ledger",
                "rm -fv target",
                "network rm net",
            ]);
        }
    }
});
