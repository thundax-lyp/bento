import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../..", import.meta.url));
const server = "apps/bento-server";

function run(program, args, capture = false) {
    const result = spawnSync(program, args, {
        cwd: root,
        encoding: "utf8",
        stdio: ["ignore", capture ? "pipe" : "inherit", "inherit"],
    });
    if (result.error) throw result.error;
    if (result.status !== 0) process.exit(result.status ?? 1);
    return result.stdout;
}

const unformatted = run("gofmt", ["-l", server], true).trim();
if (unformatted) {
    console.error(`Go files need formatting:\n${unformatted}`);
    process.exit(1);
}

run("go", ["-C", server, "vet", "./..."]);
run("go", ["-C", server, "test", "./..."]);
if (!process.argv.includes("--go-only")) {
    run(process.execPath, [
        "--test",
        "deploy/images/dsh/capacity.test.mjs",
        "scripts/recovery/fixtures.test.mjs",
        "scripts/recovery/retention.test.mjs",
        "scripts/recovery/external-record-smoke.test.mjs",
        "scripts/acceptance/fixtures/provider-signal.test.mjs",
        "scripts/hooks/prettier.test.mjs",
        "scripts/acceptance/ben-10-01-capacity.test.mjs",
        "scripts/acceptance/bf6-postgres.test.mjs",
        "scripts/acceptance/bf6-rbd.test.mjs",
        "scripts/acceptance/bf6-rbd-recovery.test.mjs",
        "scripts/acceptance/bf6-writer.test.mjs",
        "scripts/acceptance/gateway-audit.test.mjs",
    ]);
    const npm = process.env.npm_execpath;
    if (npm) {
        run(process.execPath, [npm, "run", "format:check"]);
    } else {
        run("npm", ["run", "format:check"]);
    }
}
