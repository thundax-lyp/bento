// Historical run24 observation only. Quorum and OSD loss do not revoke writes.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

export function eligible(before, now) {
    assert.deepEqual(before.mon, ["s1", "s2", "s3"]);
    assert.deepEqual(before.up, [0, 1, 2]);
    assert.equal(before.fsid, now.fsid);
    assert.equal(before.id, now.id);
    assert.deepEqual(before.lock, now.lock);
    assert(/^([0-9]+\.){3}[0-9]+:0\/[0-9]+$/.test(before.lock.address));
    return now.mon.join() === "s1,s3" && now.up.join() === "0,2";
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
    throw new Error("Retired run24 takeover. See BF6-ACCEPTANCE.md.");
