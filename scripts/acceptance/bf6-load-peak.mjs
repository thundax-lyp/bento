// Read one BF6 peak log and its simultaneous database slot samples.
// The two browser uploads and downloads must overlap the third member's open.
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const [logPath, slotsPath] = process.argv.slice(2);
const log = readFileSync(logPath, "utf8").split("\n");
function record(tag) {
    const token = " " + tag + " ";
    const rows = log.filter((line) => line.includes(token));
    assert.equal(rows.length, 1, tag);
    return JSON.parse(rows[0].split(token)[1]);
}
const peer = record("peer");
const wave = record("wave");
assert.equal(peer.j, wave.j);
assert.equal(wave.results.length, 4);
const slots = readFileSync(slotsPath, "utf8").trim().split("\n");
const trigger = log
    .find((line) => line.includes(" TRIGGER "))
    ?.split(" TRIGGER ")[1];
assert.ok(
    trigger && slots.includes(trigger),
    "missing trigger or wrong slot file",
);
const from = Math.max(peer.start, ...wave.results.map((r) => r.start));
const to = Math.min(
    peer.start + peer.openMs,
    ...wave.results.map((r) => r.end),
);
const overlap = slots.filter((row) => {
    const [time, up, down, senders, readers] = row.split("|").map(Number);
    return (
        time >= from &&
        time < to &&
        up === 2 &&
        down === 2 &&
        senders === 2 &&
        readers === 2
    );
});
console.log({
    loginMs: peer.loginMs,
    queryMs: peer.queryMs,
    openMs: peer.openMs,
    samples: overlap.length,
});
assert.ok(overlap.length, "no server-side overlap");
for (const kind of ["up", "down"]) {
    const rows = wave.results.filter((r) => r.kind === kind);
    assert.deepEqual(rows.map((r) => r.i).sort(), [1, 2]);
    for (const r of rows) {
        assert.equal(r.size, (kind === "up" ? 72 : 32) * 1048576);
        assert.equal(r.status, 200);
        assert.equal(r.ok, true);
        assert.ok(r.end - r.start > 0 && r.end - r.start <= 60000);
    }
}
for (const [key, limit] of Object.entries({
    loginMs: 3000,
    queryMs: 1000,
    openMs: 3000,
})) {
    assert.ok(peer[key] >= 0 && peer[key] <= limit, key);
}
