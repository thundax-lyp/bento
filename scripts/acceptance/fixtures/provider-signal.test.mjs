import assert from "node:assert/strict";
import {
    mkdtemp,
    readdir,
    readFile,
    rm,
    writeFile,
    link,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { setTimeout as delay } from "node:timers/promises";
import { waitForReceipt } from "./provider-signal.mjs";

test("provider receipt is scoped to one run and one workspace", async (t) => {
    const dir = await mkdtemp(join(tmpdir(), "bento-signal-"));
    t.after(() => rm(dir, { recursive: true, force: true }));
    const ready = join(dir, "gateway.ready");
    const done = join(dir, "gateway.done");
    const run = () => waitForReceipt(dir, "gateway", "workspace-id", 3000);
    const [, payload] = await Promise.all([
        run(),
        (async () => {
            for (let n = 0; n < 100; n++) {
                if ((await readdir(dir)).includes("gateway.ready")) {
                    const contents = await readFile(ready, "utf8");
                    await link(ready, done);
                    return contents;
                }
                await delay(10);
            }
            assert.fail("no ready signal");
        })(),
    ]);
    assert.equal(JSON.parse(payload).workspaceId, "workspace-id");
    assert.deepEqual(await readdir(dir), []);
    await writeFile(done, payload);
    await assert.rejects(run(), /Mismatched receipt/);
    assert.deepEqual(await readdir(dir), ["gateway.done"]);
    await writeFile(ready, "other run");
    await assert.rejects(run(), { code: "EEXIST" });
    assert.equal(await readFile(ready, "utf8"), "other run");
});
