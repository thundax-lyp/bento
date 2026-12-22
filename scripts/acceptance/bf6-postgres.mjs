// BF6 only. Run from the controlled BF6 directory under one host flock.
import { execFileSync } from "node:child_process";
import { readFileSync, renameSync, writeFileSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import assert from "node:assert/strict";

const log = (...a) => console.log(new Date().toISOString(), ...a);
function run(command, input = "") {
    return execFileSync("bash", ["-c", "source run8/lib; " + command], {
        input,
        encoding: "utf8",
        timeout: 35000,
        stdio: ["pipe", "pipe", "pipe"],
    }).trim();
}
function patchGuard() {
    const sts = JSON.parse(run("p get sts pg -o json"));
    const old = sts.spec.template.spec.containers[0].args[0];
    assert.equal(sts.spec.updateStrategy.type, "OnDelete");
    assert.equal(sts.spec.replicas, 3);
    if (old.includes("# bf6-guard-v1")) return;
    assert(old.startsWith("set -eu\nwhile test -f /data/r8-hold; do"));
    assert(old.includes('mv "$PGDATA" /data/r8-old'));
    // A restarted primary cannot accept writes, including during supervisor downtime.
    const next = old
        .replace(
            "set -eu\n",
            `set -eu
# bf6-guard-v1
test -s "$PGDATA/PG_VERSION"
if ! test -f "$PGDATA/standby.signal"; then touch /data/r8-hold; fi
`,
        )
        .replace(
            "test ! -e /data/r8-old",
            'archive=/data/bf6-old-$(date +%s); test ! -e "$archive"',
        )
        .replace('mv "$PGDATA" /data/r8-old', 'mv "$PGDATA" "$archive"');
    run(
        "p patch sts pg --type=json --patch-file=/dev/stdin",
        JSON.stringify([
            {
                op: "test",
                path: "/metadata/resourceVersion",
                value: sts.metadata.resourceVersion,
            },
            {
                op: "replace",
                path: "/spec/template/spec/containers/0/args/0",
                value: next,
            },
        ]),
    );
    log("GUARD_INSTALLED", sts.metadata.uid);
}

const ids = ["pg-0", "pg-1", "pg-2"];
const stateFile = "private/bf6-pg-state.json";
function save(state) {
    writeFileSync(stateFile + ".tmp", JSON.stringify(state), { mode: 0o600 });
    renameSync(stateFile + ".tmp", stateFile);
    log(state.phase, state.old, state.target ?? "-");
}
function sql(id, statement) {
    assert(ids.includes(id));
    return run("sql " + id.at(-1), statement + ";\n");
}
function vector(id) {
    return sql(
        id,
        `select system_identifier,greatest(timeline_id,min_recovery_end_timeline),pg_is_in_recovery(),
        current_setting('synchronous_standby_names'),current_setting('synchronous_commit'),
        coalesce(pg_last_wal_replay_lsn() - '0/0'::pg_lsn,0),
        pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn()
        from pg_control_system(),pg_control_checkpoint(),pg_control_recovery()`,
    ).split("|");
}
function topology() {
    const pods = JSON.parse(run("p get pods -l app=pg -o json")).items.filter(
        (p) => ids.includes(p.metadata.name),
    );
    assert.equal(pods.length, 3);
    const result = {};
    for (const pod of pods) {
        assert(!pod.metadata.deletionTimestamp);
        const owner = pod.metadata.ownerReferences.find((x) => x.controller);
        assert(owner.kind === "StatefulSet" && owner.name === "pg");
        result[pod.metadata.name] = {
            uid: pod.metadata.uid,
            node: pod.spec.nodeName,
            sts: owner.uid,
            guarded: pod.spec.containers[0].args[0].includes("# bf6-guard-v1"),
            ready: pod.status.conditions?.some(
                (x) => x.type === "Ready" && x.status === "True",
            ),
        };
    }
    return result;
}
function healthy(id, count) {
    assert.equal(
        sql(
            id,
            "select count(*) from pg_stat_replication where state='streaming' and sync_state='quorum'",
        ),
        String(count),
    );
}
function active(id, expected) {
    const [sys, tl, standby, sync, commit] = vector(id);
    assert.equal(sys, expected);
    assert.equal(standby, "f");
    assert.equal(sync, "ANY 1 (*)");
    assert.equal(commit, "on");
    return tl;
}
export function elect(candidates, sys, tl) {
    assert.equal(candidates.length, 2);
    assert.notEqual(candidates[0].id, candidates[1].id);
    for (const { id, values: v } of candidates) {
        assert(ids.includes(id));
        assert.deepEqual(v.slice(0, 5), [sys, tl, "t", "ANY 1 (*)", "on"]);
        assert(/^\d+$/.test(v[5]) && BigInt(v[5]) > 0n && v[6] === "t");
    }
    return candidates.reduce((a, b) =>
        BigInt(b.values[5]) > BigInt(a.values[5]) ? b : a,
    ).id;
}
export function checkPin(state, pod, node, status) {
    assert.equal(state.old, "pg-0");
    assert.equal(pod.node, "p2");
    assert.equal(pod.uid, state.uid);
    assert(pod.guarded && state.pin?.machine && state.pin.node);
    assert.equal(node.metadata.uid, state.pin.node);
    assert.equal(node.status.nodeInfo.machineID, state.pin.machine);
    assert.equal(status, "Stopped");
}
function power() {
    return run("limactl list p2 --format '{{.Status}}'");
}
function verifyFence(state, pods) {
    if (state.pin && ["WATCH", "ELECTED"].includes(state.phase)) {
        checkPin(
            state,
            pods[state.old],
            JSON.parse(run("k p1 get node p2 -o json")),
            power(),
        );
        return;
    }
    const { old, sys, tl } = state;
    assert(ids.includes(old) && pods[old].guarded && !pods[old].ready);
    const data = run(
        "p exec " +
            old +
            " -- test -f /data/r8-hold && p exec " +
            old +
            " -- pg_controldata /data/pg",
    );
    if (!state.pin) assert(/^Database cluster state:\s+shut down$/m.test(data));
    assert.equal(
        data.match(/^Database system identifier:\s+(\d+)$/m)?.[1],
        sys,
    );
    assert.equal(
        data.match(/^Latest checkpoint.s TimeLineID:\s+(\d+)$/m)?.[1],
        tl,
    );
    assert.equal(
        run("p exec " + old + " -- pg_isready || test $? -eq 2").endsWith(
            "no response",
        ),
        true,
    );
}
// A walreceiver can stay in asynchronous libpq connect after writer moves.
// Never signal a normal backend or a receiver already streaming.
export function stalledReceiver(row, sys) {
    const [system, recovery, kind, event, pid] = row.split("|");
    if (
        system !== sys ||
        recovery !== "t" ||
        kind !== "walreceiver" ||
        event !== "LibpqwalreceiverConnect" ||
        !/^[1-9][0-9]{1,7}$/.test(pid)
    )
        return;
    return pid;
}
function refreshReceiver(state, pods) {
    const peer = ids.find((id) => id !== state.target && id !== state.old);
    assert(pods[peer].ready && pods[peer].guarded);
    const inspect = () =>
        stalledReceiver(
            sql(
                peer,
                `select system_identifier,pg_is_in_recovery(),backend_type,wait_event,pid
        from pg_stat_activity,pg_control_system() where backend_type='walreceiver'`,
            ),
            state.sys,
        );
    const pid = inspect();
    if (!pid) return;
    healthy(state.target, 0);
    assert.equal(run("owner"), state.target);
    assert.equal(inspect(), pid);
    run(
        "p exec -i " + peer + " -- bash -es",
        `
grep -aq 'walreceiver' /proc/${pid}/cmdline
pg_ctl kill TERM ${pid}
`,
    );
    log("RECEIVER_RECONNECT", peer);
    save({ ...state, refreshed: true });
}
function step(state, pods) {
    const { phase, old, target, sys, tl, sts } = state;
    assert(ids.includes(old));
    assert(ids.every((id) => pods[id].sts === sts));
    if (
        phase === "WATCH" &&
        pods[old].ready &&
        pods[old].uid === state.uid &&
        (!state.pin || power() === "Running")
    )
        return;
    const owner = run("owner");
    if (phase === "WATCH") {
        assert.equal(owner, old);
        verifyFence(state, pods);
        const peers = ids.filter((id) => id !== old);
        assert(peers.every((id) => pods[id].guarded && pods[id].ready));
        const candidates = peers.map((id) => ({ id, values: vector(id) }));
        const chosen = elect(candidates, sys, tl);
        log("FENCED", old, pods[old].uid, JSON.stringify(candidates));
        save({
            ...state,
            phase: "ELECTED",
            target: chosen,
            held: pods[old].uid,
            chosen: pods[chosen].uid,
        });
        return;
    }
    assert(ids.includes(target) && old !== target);
    assert.equal(pods[target].uid, state.chosen);
    if (phase === "ELECTED") {
        assert.equal(pods[old].uid, state.held);
        verifyFence(state, pods);
        assert(owner === old || owner === target);
        if (vector(target)[2] === "t") {
            assert.equal(owner, old);
            const peers = ids.filter((id) => id !== old);
            assert.equal(
                elect(
                    peers.map((id) => ({ id, values: vector(id) })),
                    sys,
                    tl,
                ),
                target,
            );
            if (state.pin) verifyFence(state, pods);
            assert.equal(sql(target, "select pg_promote(true,15)"), "t");
            log("PROMOTED", target);
        }
        active(target, sys);
        if (owner === old) {
            const path = "/spec/selector/statefulset.kubernetes.io~1pod-name";
            run(
                "p patch svc writer --type=json --patch-file=/dev/stdin",
                JSON.stringify([
                    { op: "test", path, value: old },
                    { op: "replace", path, value: target },
                ]),
            );
        }
        save({ ...state, phase: "FOLLOW" });
        return;
    }
    assert(["FOLLOW", "REJOIN"].includes(phase));
    assert.equal(owner, target);
    const next = active(target, sys);
    assert(BigInt(next) > BigInt(tl));
    if (state.pin && power() === "Stopped") {
        if (phase === "FOLLOW" && !state.refreshed)
            refreshReceiver(state, pods);
        return;
    }
    if (!pods[old].ready) {
        assert.equal(pods[old].uid, state.held);
        if (phase === "REJOIN") return;
        healthy(target, 1);
        verifyFence(state, pods);
        // Recheck locally. A delayed poll must not arm a later primary restart.
        run(
            "p exec -i " + old + " -- bash -es",
            `set -C
if test -f /data/r8-hold && ! test -e /data/r8-follow && ! test -e /data/pg/standby.signal; then
    : > /data/r8-follow
fi
`,
        );
        save({ ...state, phase: "REJOIN" });
        return;
    }
    healthy(target, 2);
    for (const id of ids.filter((x) => x !== target)) {
        const v = vector(id);
        assert.equal(v[0], sys);
        assert.equal(v[2], "t");
        if (v[1] !== next) {
            // A streaming standby can still expose a checkpoint on the old timeline.
            assert.equal(
                sql(
                    id,
                    "select received_tli from pg_stat_wal_receiver where status='streaming'",
                ),
                next,
            );
            assert(BigInt(v[1]) < BigInt(next));
            log("RESTARTPOINT", id, v[1], next);
            sql(id, "checkpoint");
            assert.equal(vector(id)[1], next);
        }
        run(
            "p exec -i " + id + " -- bash -es",
            "test ! -e /data/r8-follow && test ! -e /data/r8-hold\n",
        );
    }
    save({
        phase: "WATCH",
        old: target,
        uid: pods[target].uid,
        sys,
        tl: next,
        sts,
    });
}
async function main(mode) {
    if (mode === "arm-p2") {
        const state = JSON.parse(readFileSync(stateFile));
        const pod = topology()["pg-0"];
        assert(state.phase === "WATCH" && !state.pin && pod.ready);
        assert.equal(run("owner"), "pg-0");
        assert.equal(power(), "Running");
        healthy("pg-0", 2);
        const node = JSON.parse(run("k p1 get node p2 -o json"));
        state.pin = {
            machine: run("vm p2 'cat /etc/machine-id'"),
            node: node.metadata.uid,
        };
        assert.equal(pod.node, "p2");
        assert.equal(state.old, "pg-0");
        assert.equal(pod.uid, state.uid);
        assert(
            pod.guarded &&
                pod.sts === state.sts &&
                state.pin.machine === node.status.nodeInfo.machineID,
        );
        save(state);
        return;
    }
    if (mode === "guard") return patchGuard();
    if (mode === "init") {
        const old = run("owner"),
            pods = topology();
        assert(ids.includes(old));
        const sys = vector(old)[0],
            tl = active(old, sys),
            sts = pods[old].sts;
        assert(ids.every((id) => pods[id].sts === sts && pods[id].ready));
        assert(ids.filter((id) => id !== old).every((id) => pods[id].guarded));
        healthy(old, 2);
        writeFileSync(
            stateFile,
            JSON.stringify({
                phase: "WATCH",
                old,
                uid: pods[old].uid,
                sys,
                tl,
                sts,
            }),
            { flag: "wx", mode: 0o600 },
        );
        log("INITIALIZED", old, tl);
        return;
    }
    assert.equal(mode, "watch");
    log("START");
    let failures = 0;
    for (;;) {
        try {
            step(JSON.parse(readFileSync(stateFile)), topology());
            if (failures) log("RESUMED");
            failures = 0;
        } catch (error) {
            if (++failures % 10 === 1)
                log(
                    "WAIT",
                    error.code ?? error.name,
                    error.stack
                        ?.split("\n")
                        .find((s) => s.includes("bf6-postgres.mjs:"))
                        ?.trim(),
                );
        }
        await sleep(1500);
    }
}
if (
    process.argv[1] &&
    import.meta.url === pathToFileURL(process.argv[1]).href
) {
    main(process.argv[2]).catch((error) => {
        log("FAILED", error.code ?? error.name);
        process.exitCode = 1;
    });
}
