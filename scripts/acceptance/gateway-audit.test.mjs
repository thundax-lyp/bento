import test from "node:test";
import assert from "node:assert/strict";
import { summarize } from "./gateway-audit.mjs";

const event = (msg, fields = {}) =>
    JSON.stringify({
        msg: "gateway." + msg,
        request_id: "A".repeat(26),
        time: "2026-12-14T00:00:00Z",
        route: "application",
        ignored: "private",
        ...fields,
    });
const deny = event("decision", { action: "deny", reason: "grant_inactive" });
const allow = event("decision", {
    action: "allow",
    reason: "binding_verified",
});
const forward = event("forward", { target_sha256: "a".repeat(64) });
const result = event("upstream", { outcome: "response", status: 200 });

test("join by request ID without exporting raw fields", async () => {
    const report = await summarize([
        "other",
        forward,
        deny.replace("A".repeat(26), "B".repeat(26)),
        allow,
        result,
    ]);
    assert.deepEqual(report.totals, {
        allowed: 1,
        denied: 1,
        calls: 1,
        transportErrors: 0,
        inconsistent: 0,
        malformed: 0,
    });
    assert.equal(report.requests.find((r) => r.calls).upstreamStatus, 200);
    assert.doesNotMatch(JSON.stringify(report), /private/);
});
test("missing, duplicate and contradictory events remain inconclusive", async () => {
    for (const lines of [
        [allow],
        [deny, forward],
        [allow, forward],
        [allow, forward, result, result],
        [forward, result],
        [allow, forward, forward, result],
    ]) {
        assert.equal((await summarize(lines)).totals.inconsistent, 1);
    }
    const report = await summarize([
        allow,
        forward,
        event("upstream", { outcome: "error" }),
        '{"msg":"gateway.forward"',
    ]);
    assert.equal(report.totals.transportErrors, 1);
    assert.equal(report.totals.malformed, 1);
});

test("pair a failure only with a later success for the same target", async () => {
    const failure = [
        allow,
        forward,
        event("upstream", { outcome: "response", status: 503 }),
    ];
    const success = [allow, forward, result].map((line) =>
        line
            .replace("A".repeat(26), "B".repeat(26))
            .replace("00:00:00", "00:00:00.000001"),
    );
    const report = await summarize([...success, ...failure]);
    assert.deepEqual(report.recoverySignals, [
        {
            target: "a".repeat(64),
            failed: "A".repeat(26),
            responded: "B".repeat(26),
        },
    ]);
    assert.equal(
        (
            await summarize([
                ...failure,
                ...success.map((line) =>
                    line.replace("a".repeat(64), "b".repeat(64)),
                ),
            ])
        ).recoverySignals.length,
        0,
    );
});
