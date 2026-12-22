import { test } from "node:test";
import assert from "node:assert/strict";
import { eligible } from "./bf6-rbd.mjs";

const before = {
    fsid: "cluster",
    id: "image",
    lock: { address: "192.0.2.1:0/42", locker: "client.12", id: "auto 10" },
    mon: ["s1", "s2", "s3"],
    up: [0, 1, 2],
};
const degraded = { ...before, mon: ["s1", "s3"], up: [0, 2] };
test("wait for both independent monitor quorum and writer OSD loss", () => {
    assert(eligible(before, degraded));
    for (const state of [
        before,
        { ...before, mon: degraded.mon },
        { ...before, up: degraded.up },
        { ...degraded, mon: ["s1"] },
        { ...degraded, up: [1, 2] },
    ])
        assert.equal(eligible(before, state), false);
});
test("do not revoke a different RBD holder, image or cluster", () => {
    for (const change of [
        { id: "other" },
        { fsid: "other" },
        { lock: { ...before.lock, locker: "client.13" } },
        { lock: { ...before.lock, address: "192.0.2.1:0/43" } },
    ])
        assert.throws(() => eligible(before, { ...degraded, ...change }));
    assert.throws(() => eligible(degraded, degraded));
});
