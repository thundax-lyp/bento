import { test } from "node:test";
import assert from "node:assert/strict";
import { recover } from "./bf6-rbd-recovery.mjs";
const noop = () => {};
test("do not retry mutations or advance through an unknown fence", async () => {
    for (const fail of [
        "guard",
        "pending",
        "retire",
        "suspended",
        "detach",
        "evidence",
        "committed",
    ]) {
        const events = [];
        await assert.rejects(
            recover(
                (n) => {
                    events.push(n);
                    return n !== fail;
                },
                noop,
                noop,
            ),
        );
        assert.equal(events.at(-1), fail);
        assert(!events.includes("next"));
        if (!["pending", "suspended", "committed"].includes(fail))
            assert.equal(events.filter((n) => n === fail).length, 1);
    }
});
test("reserve only after release commit, then verify while the old node is unavailable", async () => {
    const events = [];
    await recover(
        (n) => {
            events.push(n);
            return (
                n !== "committed" || events.filter((x) => x === n).length === 2
            );
        },
        noop,
        noop,
    );
    assert.deepEqual(events, [
        "guard",
        "pending",
        "retire",
        "suspended",
        "detach",
        "evidence",
        "committed",
        "committed",
        "next",
        "live",
    ]);
});

import { rehearseRevocation } from "./bf6-rbd-recovery.mjs";
test("do not resume a stale client or lift quarantine after an uncertain stage", async () => {
    const path = [];
    await rehearseRevocation((name) => {
        path.push(name);
        return true;
    });
    assert.equal(path.filter((x) => x === "restart").length, 2);
    assert(path.indexOf("expired") < path.indexOf("oldWrite"));
    assert(path.indexOf("readOnly") < path.indexOf("drain"));
    assert(path.indexOf("exited") < path.indexOf("deleteIdentity"));
    assert.equal(path.at(-1), "finish");
    for (let i = 0; i < path.length; i++) {
        const seen = [];
        await assert.rejects(
            rehearseRevocation((name) => {
                seen.push(name);
                return seen.length <= i;
            }),
            /Hold isolation/,
        );
        assert.deepEqual(seen, path.slice(0, i + 1));
    }
});
