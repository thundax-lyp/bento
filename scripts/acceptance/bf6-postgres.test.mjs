import { test } from "node:test";
import assert from "node:assert/strict";
import { elect, checkPin, stalledReceiver } from "./bf6-postgres.mjs";

const candidate = (id, lsn) => ({
    id,
    values: ["123", "3", "t", "ANY 1 (*)", "on", lsn, "t"],
});
test("choose greatest replay LSN without rounding and prefer first equal peer", () => {
    const a = candidate("pg-1", "9007199254740992");
    const b = candidate("pg-2", "9007199254740993");
    assert.equal(elect([a, b], "123", "3"), "pg-2");
    assert.equal(elect([b, a], "123", "3"), "pg-2");
    assert.equal(
        elect([a, candidate("pg-2", a.values[5])], "123", "3"),
        "pg-1",
    );
});
test("reject missing, duplicate or inconsistent standby evidence", () => {
    const a = candidate("pg-1", "100");
    assert.throws(() => elect([a], "123", "3"));
    assert.throws(() => elect([a, a], "123", "3"));
    for (const [index, value] of [
        "456",
        "2",
        "f",
        "",
        "off",
        "0",
        "f",
    ].entries()) {
        const b = candidate("pg-2", "100");
        b.values[index] = value;
        assert.throws(() => elect([a, b], "123", "3"));
    }
});
test("power evidence belongs to the armed primary and VM", () => {
    const state = { old: "pg-0", uid: "u", pin: { node: "n", machine: "m" } };
    const pod = { uid: "u", node: "p2", guarded: true };
    const node = {
        metadata: { uid: "n" },
        status: { nodeInfo: { machineID: "m" } },
    };
    checkPin(state, pod, node, "Stopped");
    for (const status of ["Unknown", "Running", ""])
        assert.throws(() => checkPin(state, pod, node, status));
    for (const change of [{ uid: "v" }, { guarded: false }, { node: "p1" }])
        assert.throws(() =>
            checkPin(state, { ...pod, ...change }, node, "Stopped"),
        );
    node.status.nodeInfo.machineID = "other";
    assert.throws(() => checkPin(state, pod, node, "Stopped"));
});
test("only the pinned database's connecting WAL receiver qualifies", () => {
    const row = "123|t|walreceiver|LibpqwalreceiverConnect|1481";
    assert.equal(stalledReceiver(row, "123"), "1481");
    for (const bad of [
        "",
        row.replace("123", "124"),
        row.replace("|t|", "|f|"),
        row.replace("walreceiver", "client backend"),
        row.replace("LibpqwalreceiverConnect", "WalReceiverMain"),
        row + ";exit",
        row.replace("1481", "1"),
    ])
        assert.equal(stalledReceiver(bad, "123"), undefined);
});
