import { randomUUID } from "node:crypto";
import { link, readFile, unlink, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

export async function waitForReceipt(directory, target, workspaceId, timeout) {
    const runId = randomUUID();
    const payload = JSON.stringify({ runId, target, workspaceId });
    const temporary = join(directory, runId + ".tmp");
    const ready = join(directory, target + ".ready");
    const done = join(directory, target + ".done");
    const deadline = Date.now() + timeout;
    await writeFile(temporary, payload, { flag: "wx", mode: 0o600 });
    try {
        await link(temporary, ready);
    } finally {
        await unlink(temporary);
    }
    try {
        while (Date.now() < deadline) {
            let receipt;
            try {
                receipt = await readFile(done, "utf8");
            } catch (error) {
                if (error.code !== "ENOENT") throw error;
                await delay(250);
                continue;
            }
            if (receipt !== payload)
                throw new Error("Mismatched receipt: " + target);
            await unlink(done);
            return;
        }
        throw new Error("Receipt timeout: " + target);
    } finally {
        await unlink(ready);
    }
}
