import { test } from "node:test";
import assert from "node:assert/strict";
import { isolated, powerAction, checkPlacement } from "./bf6-writer.mjs";
const baseline = [1, 2, 3].map((i) => ({
    name: "s" + i,
    uid: "node" + i,
    machine: "machine" + i,
    boot: "boot" + i,
    ready: "True",
}));
test("only the pinned node may be unavailable", () => {
    assert.equal(isolated(baseline, baseline), false);
    const nodes = structuredClone(baseline);
    nodes[1].ready = "Unknown";
    assert(isolated(baseline, nodes));
    assert(!isolated(baseline, nodes.slice(0, 2)));
    nodes[2].ready = "False";
    assert(!isolated(baseline, nodes));
});
test("a reboot, replacement or incomplete identity blocks the decision", () => {
    for (const field of ["name", "uid", "machine", "boot"]) {
        const nodes = structuredClone(baseline);
        nodes[1].ready = "False";
        assert(isolated(baseline, nodes));
        nodes[1][field] = "changed";
        assert(!isolated(baseline, nodes));
        nodes[1][field] = "";
        assert(!isolated(baseline, nodes));
    }
});
test("self mode never issues a host power command", () => {
    for (const status of ["Running", "Broken", "", "Unknown"])
        assert.equal(powerAction("self", status), "wait");
    assert.equal(powerAction("self", "Stopped"), "verify");
    assert.equal(powerAction("observe", "Stopped"), "wait");
    assert.equal(powerAction("fence", "Running"), "stop");
    assert.throws(() => powerAction("unknown", "Stopped"));
});
test("reject writer-local copies even with two healthy remote replicas", () => {
    const id = "a".repeat(36),
        volume = id + "/" + id;
    const replica = (nodeID) => ({
        metadata: { uid: nodeID },
        status: { currentState: "running" },
        spec: { volumeName: "pvc-" + id, nodeID, healthyAt: "before" },
    });
    const peers = [replica("s1"), replica("s3")];
    const other = replica("s4");
    const baseline = checkPlacement([...peers, other], volume, "s2");
    other.metadata.uid = "replacement";
    assert.notDeepEqual(
        checkPlacement([...peers, other], volume, "s2"),
        baseline,
    );
    other.status.currentState = "starting";
    for (const bad of [
        [],
        peers,
        [...peers, other],
        [peers[0], peers[0]],
        [...peers, replica("s2")],
        [...peers, replica("")],
    ])
        assert.throws(() => checkPlacement(bad, volume, "s2"));
});
