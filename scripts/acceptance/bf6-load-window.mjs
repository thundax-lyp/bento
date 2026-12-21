// Replay a BF6 hour.log without printing member IDs, hostnames or file names.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const lines = readFileSync(process.argv[2], "utf8").trim().split("\n");
const parsed = (tag) =>
    lines
        .filter((line) => line.includes(tag))
        .map((line) => JSON.parse(line.slice(line.indexOf("{"))));
const start = lines.find((line) => line.includes(" START "));
const end = lines.find((line) => line.includes(" END "));
assert.ok(start && end, "missing window boundary");
const elapsed = Date.parse(end.split(" ")[0]) - Date.parse(start.split(" ")[0]);
assert.ok(elapsed >= 3600000, "short window");
const frames = lines
    .filter((line) => line.includes(" FRAMES "))
    .map((line, j) => {
        const [, index, snapshot] = line.match(/ FRAMES (\d+) (.*)$/);
        assert.equal(Number(index), j);
        return JSON.parse(snapshot);
    });
assert.equal(frames.length, 101);
for (const [j, snapshot] of frames.entries()) {
    assert.equal(snapshot.length, 9);
    for (const member of [1, 2, 3])
        assert.equal(snapshot.filter((row) => row[0] === member).length, 3);
    snapshot.forEach(([member, tx, rx, closed], k) => {
        assert.equal(closed, false);
        if (!j) return;
        const prev = frames[j - 1][k];
        assert.ok(
            member === prev[0] && tx > prev[1] && rx > prev[2],
            `interval ${j} channel ${k}`,
        );
    });
}
const files = parsed(" file {"),
    portal = parsed(' {"i":'),
    chats = parsed(" interval {");
for (const rows of [files, portal, chats]) {
    assert.equal(rows.length, 100);
    rows.forEach((r, j) => assert.equal(r.j, j));
}
assert.ok(chats.every((x) => x.replies === 9));
console.log({
    elapsed,
    intervals: chats.length,
    replies: chats.reduce((n, x) => n + x.replies, 0),
});
function report(name, rows, key, target, valid) {
    const times = rows
        .filter((x) => valid(x) && Number.isFinite(x[key]) && x[key] >= 0)
        .map((x) => x[key])
        .sort((a, b) => a - b);
    const p95 = times[Math.ceil(times.length * 0.95) - 1];
    console.log(name, {
        total: rows.length,
        success: times.length,
        p95,
        max: times.at(-1),
    });
    if (times.length < rows.length * 0.99 || !(p95 <= target))
        process.exitCode = 1;
}
for (const [key, target] of Object.entries({
    loginMs: 3000,
    queryMs: 1000,
    openMs: 3000,
})) {
    report(
        key,
        portal,
        key,
        target,
        (x) =>
            x[key] <= 10000 &&
            (key !== "openMs" || (!x.error && x.state === "ready")),
    );
}
for (const [size, count, target] of [
    [1, 80, 3000],
    [10, 15, 10000],
    [32, 5, 60000],
]) {
    const rows = files.filter((r) => r.size === size * 1048576);
    assert.equal(rows.length, count);
    for (const key of ["up", "down"])
        report(
            size + " MiB " + key,
            rows,
            key,
            target,
            (x) =>
                x.http === 200 &&
                x.upload === true &&
                x[key] <= 120000 &&
                (key === "up" || x.match === true),
        );
}
