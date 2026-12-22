// Single-use BF6 rehearsal. Host adapters are private (node routes and identities).
// Injection and subsequent readmission are deliberately outside the controller.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { closeSync, openSync, appendFileSync, readFileSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import { createHash } from "node:crypto";

export async function recover(run, wait, record) {
    for (const name of [
        "guard",
        "pending",
        "retire",
        "suspended",
        "detach",
        "evidence",
        "committed",
        "next",
        "live",
    ]) {
        record(name, "begin");
        const attempts = ["pending", "suspended", "committed"].includes(name)
            ? 24
            : 1;
        for (let i = 0; i < attempts; i++) {
            if (await run(name)) break;
            if (i + 1 === attempts) throw Error("Hold isolation: " + name);
            await wait(1500);
        }
        record(name, "done");
    }
}

if (
    process.argv[1] &&
    import.meta.url === pathToFileURL(process.argv[1]).href
) {
    const dir = "run39";
    const manifest = readFileSync(dir + "/adapters.sha");
    assert.equal(
        createHash("sha256").update(manifest).digest("hex"),
        process.argv[2],
    );
    execFileSync("sha256sum", ["--check", "--strict", dir + "/adapters.sha"]);
    const fd = openSync(dir + "/journal", "wx", 0o600);
    const record = (name, status) =>
        appendFileSync(
            fd,
            JSON.stringify({ at: new Date().toISOString(), name, status }) +
                "\n",
        );
    await recover(
        (name) => {
            const output = openSync(dir + "/" + name + ".result", "a", 0o600);
            try {
                execFileSync("bash", [dir + "/" + name], {
                    stdio: ["ignore", output, output],
                    timeout:
                        name === "guard" || name === "next" || name === "live"
                            ? 215000
                            : 75000,
                });
                return true;
            } catch (e) {
                if (e.status === 75) return false;
                record(name, "blocked");
                throw e;
            } finally {
                closeSync(output);
            }
        },
        sleep,
        record,
    );
}

// Isolated raw image only. The host adapter verifies image and client identity.
// A failed step leaves the peer barrier or the bounded drain watchdog armed.
export async function rehearseRevocation(step) {
    for (const name of [
        "fence",
        "degraded",
        "restart",
        "switch",
        "expired",
        "oldWrite",
        "restart",
        "read",
        "retire",
        "mon",
        "readOnly",
        "drain",
        "exited",
        "deleteIdentity",
        "finish",
    ]) {
        if ((await step(name)) !== true) throw Error("Hold isolation: " + name);
    }
}
