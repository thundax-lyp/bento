import { fixtureName } from "./fixtures/name.mjs";
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { realpathSync } from "node:fs";
import { resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

const [module, chromium] = process.argv.slice(2);
if (!module || !chromium) {
    process.stderr.write("Usage: node scripts/acceptance/ben-01-03.mjs <playwright-core/index.mjs> <Chromium executable>\n");
    process.exit(2);
}
const prefix = fixtureName("ben0103") + "-" + randomBytes(6).toString("hex");
const image = prefix + ":dsh";
const db = prefix + "-db";
const dbPassword = randomBytes(24).toString("hex");
const docker = (...args) => execFileSync("docker", args, { stdio: ["ignore", "pipe", "pipe"] }).toString().trim();
try {
    execFileSync("docker", ["build", "--tag", image, "deploy/images/dsh"], { stdio: "inherit" });
    const imageID = docker("image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", image);
    console.log("Native DSH image:", imageID);
    // The disposable test database listens on loopback and has no persistent volume.
    docker("run", "--detach", "--name", db, "--publish", "127.0.0.1::5432",
        "--tmpfs", "/var/lib/postgresql/data", "--env", "POSTGRES_PASSWORD=" + dbPassword, "postgres:17");
    const address = docker("port", db, "5432/tcp");
    for (let trial = 0; ; trial++) {
        try {
            docker("exec", db, "pg_isready", "-h", "127.0.0.1", "-U", "postgres");
            break;
        } catch (error) {
            if (trial === 60) throw error;
            await delay(250);
        }
    }
    execFileSync("go", ["-C", "apps/bento-server", "test", "-race", "-count=1", "-v", "-run", "^TestSavedPDFIsolationBrowser$", "./internal/server"], {
        env: {
            ...process.env,
            BENTO_AUTH_TEST_DATABASE_URL: "postgres://postgres:" + dbPassword + "@" + address + "/postgres?sslmode=disable",
            BENTO_PDF_ISOLATION_PREFIX: prefix,
            BENTO_PDF_ISOLATION_IMAGE: image,
            BENTO_TEST_PLAYWRIGHT_MODULE: realpathSync(module),
            BENTO_TEST_CHROMIUM: resolve(chromium),
        },
        stdio: "inherit",
    });
} catch (error) {
    process.stderr.write("BEN-01-03 runner failed: " + (error.status ?? error.code ?? "unknown") + "\n");
    process.exitCode = 1;
} finally {
    for (const name of [prefix + "-alice", prefix + "-bob", db]) {
        if (!docker("ps", "-aq", "--filter", "name=^/" + name + "$")) continue;
        docker("rm", "-fv", name);
    }
    if (docker("image", "ls", "-q", image)) docker("image", "rm", image);
}
