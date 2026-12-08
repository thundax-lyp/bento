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
if (run("go", ["-C", server, "run", "."], true).trimEnd() !== "Bento") {
    console.error("Bento Server startup check failed");
    process.exit(1);
}

if (!process.argv.includes("--go-only")) {
    const npm = process.env.npm_execpath;
    if (npm) {
        run(process.execPath, [npm, "run", "format:check"]);
    } else {
        run("npm", ["run", "format:check"]);
    }
}
