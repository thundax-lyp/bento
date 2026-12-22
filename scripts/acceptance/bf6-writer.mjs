// Single BF6 synthetic workspace only. Run under exclusive host flock.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { readFileSync, writeFileSync, renameSync } from "node:fs";
import { createRequire } from "node:module";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const log = (...args) => console.log(new Date().toISOString(), ...args);
const file = "private/bf6-writer.json";
const status = "limactl list s2 --format '{{.Status}}'";
function run(cmd, input = "") {
    return execFileSync("bash", ["-c", "source run8/lib; " + cmd], {
        input,
        encoding: "utf8",
        timeout: 55000,
        stdio: ["pipe", "pipe", "pipe"],
    }).trim();
}
function save(s, phase) {
    s.phase = phase;
    writeFileSync(file + ".tmp", JSON.stringify(s), { mode: 0o600 });
    renameSync(file + ".tmp", file);
    log(phase, s.op ?? "-");
}
function nodes() {
    return JSON.parse(run("k s1 get nodes -o json"))
        .items.map((n) => ({
            name: n.metadata.name,
            uid: n.metadata.uid,
            machine: n.status.nodeInfo.machineID,
            boot: n.status.nodeInfo.bootID,
            ready: n.status.conditions.find((c) => c.type === "Ready")?.status,
        }))
        .sort((a, b) => a.name.localeCompare(b.name));
}
function binding() {
    const [wid, uid, volume, version] = run(
        "db3",
        "select workspace_id,instance,volume,version from default_workspace where member_id='bf6-member2';\n",
    ).split("|");
    assert(/^[a-f0-9-]{36}$/.test(wid));
    assert(uid && volume && version);
    return { wid, uid, volume, version };
}
function pods() {
    return JSON.parse(run("s get pods -o json")).items.map((p) => ({
        name: p.metadata.name,
        uid: p.metadata.uid,
        node: p.spec.nodeName,
    }));
}
export function isolated(baseline, current) {
    if (baseline.length !== 3 || current.length !== 3) return false;
    return current.every(({ name, ready, uid, machine, boot }, i) => {
        const prior = baseline[i];
        return (
            name === "s" + (i + 1) &&
            prior.name === name &&
            !!uid &&
            uid === prior.uid &&
            !!machine &&
            machine === prior.machine &&
            !!boot &&
            boot === prior.boot &&
            (name === "s2"
                ? ["Unknown", "False"].includes(ready)
                : ready === "True")
        );
    });
}
export function checkPlacement(items, volume, node) {
    assert(/^[a-f0-9-]{36}\/[a-f0-9-]{36}$/.test(volume));
    const name = "pvc-" + volume.split("/")[0];
    const copies = items.filter((r) => r.spec.volumeName === name);
    const peers = copies.map((r) => r.spec);
    assert(
        peers.every((r) => r.nodeID && r.nodeID !== node && !r.failedAt),
        "LOCAL_OR_FAILED_REPLICA",
    );
    assert(
        peers.length === 3 && new Set(peers.map((r) => r.nodeID)).size === 3,
        "INSUFFICIENT_REPLICAS",
    );
    return copies
        .map((r) => {
            assert(
                r.metadata?.uid &&
                    !r.metadata.deletionTimestamp &&
                    r.spec.healthyAt &&
                    r.status?.currentState === "running",
                "REBUILD_OR_UNKNOWN",
            );
            return [r.spec.nodeID, r.metadata.uid, r.spec.healthyAt];
        })
        .sort();
}
function placement(old) {
    return checkPlacement(
        JSON.parse(run("lh get replicas.longhorn.io -o json")).items,
        old.volume,
        "s2",
    );
}
function init() {
    const baseline = nodes();
    assert.deepEqual(
        baseline.map((n) => n.name),
        ["s1", "s2", "s3"],
    );
    assert(baseline.every((n) => n.ready === "True"));
    assert.equal(run(status), "Running");
    assert.equal(run("vm s2 'cat /etc/machine-id'"), baseline[1].machine);
    assert.equal(
        run("vm s2 'cat /proc/sys/kernel/random/boot_id'"),
        baseline[1].boot,
    );
    const old = binding();
    const [pod, ...rest] = pods().filter((x) => x.node === "s2");
    assert(
        pod &&
            pod.uid === old.uid &&
            rest.length === 0 &&
            /^dsh-[a-f0-9]+$/.test(pod.name),
    );
    let independent = false,
        replicas;
    try {
        replicas = placement(old);
        independent = true;
    } catch {
        log("NO_INDEPENDENT_REPLICAS");
    }
    const state = {
        independent,
        replicas,
        phase: "WATCH",
        old,
        pod,
        baseline,
        stopKey: randomUUID(),
        openKey: randomUUID(),
    };
    writeFileSync(file, JSON.stringify(state), { flag: "wx", mode: 0o600 });
    log("PINNED", pod.uid);
}
function unchanged(s) {
    assert.deepEqual(binding(), s.old);
    assert.deepEqual(
        pods().filter((p) => p.node === "s2"),
        [s.pod],
    );
}
async function login() {
    const { chromium } = createRequire(process.cwd() + "/package.json")(
        "playwright-core",
    );
    const portal = "https://portal.bf6.test:30443";
    const browser = await chromium.launch({
        executablePath:
            process.cwd() +
            "/browser/chromium_headless_shell-1259/chrome-headless-shell-linux64/chrome-headless-shell",
        args: [
            "--no-proxy-server",
            "--host-resolver-rules=MAP *.apps.bf6.test 127.0.0.1:30443, MAP *.bf6.test 127.0.0.1",
            "--ignore-certificate-errors-spki-list=" +
                readFileSync("spki", "utf8").trim(),
        ],
    });
    try {
        const p = await browser.newPage();
        await p.goto(portal);
        await p.fill("#username", "member2");
        await p.fill("#password", readFileSync("private/user", "utf8"));
        await p.click("#kc-login");
        await p.waitForURL(portal + "/**");
        await p.waitForSelector("#open", { state: "attached" });
        return { browser, p };
    } catch (e) {
        await browser.close();
        throw e;
    }
}
export function powerAction(mode, status) {
    if (mode === "observe") return "wait";
    assert(["self", "fence"].includes(mode));
    if (status === "Stopped") return "verify";
    return mode === "fence" && status === "Running" ? "stop" : "wait";
}
async function recover(s, mode) {
    const allowPower = mode === "self" || mode === "fence";
    if (allowPower) {
        assert.equal(s.independent, true, "NO_INDEPENDENT_REPLICAS");
        assert.deepEqual(placement(s.old), s.replicas);
    }
    const { browser, p } = await login();
    const req = (path, key) =>
        p.evaluate(
            async ([path, key]) => {
                const r = await fetch(
                    path,
                    key
                        ? {
                              method: "POST",
                              headers: { "Idempotency-Key": key },
                          }
                        : {},
                );
                const b = await r.json();
                return {
                    http: r.status,
                    op: b.operationId,
                    status: b.status,
                    wid: b.workspaceId,
                    env: b.environmentState,
                };
            },
            [path, key],
        );
    const base = "/api/v1/workspaces/default";
    try {
        assert.equal((await req(base)).wid, s.old.wid);
        if (s.phase === "STOP") {
            assert(isolated(s.baseline, nodes()));
            unchanged(s);
            const path = "/api/v1/workspaces/" + s.old.wid + "/stop";
            const r = await req(path, s.stopKey);
            assert(r.http === 202 && /^[a-f0-9-]{36}$/.test(r.op));
            s.op = r.op;
            save(s, "PENDING");
        }
        const op = "/api/v1/operations/" + s.op;
        if (s.phase === "PENDING") {
            const pending = await req(op);
            if (pending.status !== "pending_confirmation") return;
            log("PENDING_CONFIRMED", pending.http);
            assert(isolated(s.baseline, nodes()));
            unchanged(s);
            const action = powerAction(mode, allowPower ? run(status) : "");
            if (action === "wait") {
                log("BLOCKED_NO_FENCE");
                return;
            }
            if (action === "stop") {
                assert(isolated(s.baseline, nodes()));
                unchanged(s);
                log("POWER_FENCE_REQUEST");
                run("limactl stop --force s2");
            }
            assert.equal(run(status), "Stopped");
            save(s, "OFF");
        }
        if (s.phase === "OFF") {
            assert(allowPower);
            assert.equal(run(status), "Stopped");
            assert(isolated(s.baseline, nodes()));
            assert(
                /^dsh-[a-f0-9]+$/.test(s.pod.name) &&
                    /^[a-f0-9-]{36}$/.test(s.op),
            );
            if ((await req(op)).status !== "succeeded") {
                try {
                    run(
                        "source private/bf6-observe; observe -power-off-held -sandbox " +
                            s.pod.name +
                            " -operation " +
                            s.op +
                            " -control s1 -writer s2",
                    );
                    log("FENCE_PUBLISHED");
                } catch {
                    log("WAIT_FOR_DETACH");
                    return;
                }
            }
            save(s, "RECEIPT");
        }
        if (s.phase === "RECEIPT") {
            assert(allowPower);
            assert.equal(run(status), "Stopped");
            const r = await req(op);
            if (r.status !== "succeeded") return;
            assert(isolated(s.baseline, nodes()));
            assert(!pods().some((x) => x.uid === s.old.uid));
            const result = await req(base + "/open", s.openKey);
            assert(result.op && result.http === 202);
            s.reopen = result.op;
            save(s, "REOPEN");
        }
        if (s.phase === "REOPEN") {
            assert.equal(run(status), "Stopped");
            const w = await req(base);
            if (w.env !== "ready") return;
            const current = binding();
            assert.equal(current.volume, s.old.volume);
            assert.notEqual(current.uid, s.old.uid);
            assert.notEqual(current.version, s.old.version);
            const found = pods().filter((x) => x.uid === current.uid);
            assert(found.length === 1 && ["s1", "s3"].includes(found[0].node));
            assert.equal(run(status), "Stopped");
            log("NEW_BINDING", current.uid, found[0].node);
            save(s, "RECOVERED");
        }
    } finally {
        await browser.close();
    }
}
// Single-use BF6 guest watchdog. Only the guest can issue the shutdown.
function armGuest() {
    const state = JSON.parse(readFileSync(file));
    assert.equal(state.phase, "WATCH");
    assert.equal(state.independent, true, "NO_INDEPENDENT_REPLICAS");
    assert.deepEqual(placement(state.old), state.replicas);
    assert.deepEqual(nodes(), state.baseline);
    unchanged(state);
    const { boot, machine } = state.baseline[1];
    assert(/^[a-f0-9-]{36}$/.test(boot) && /^[a-f0-9]{32}$/.test(machine));
    const peers = ["s1", "s3"].map((id) => {
        const node = JSON.parse(run("k s1 get node " + id + " -o json"));
        const ip = node.status.addresses.find(
            (a) => a.type === "InternalIP",
        ).address;
        assert(/^192\.168\.\d{1,3}\.\d{1,3}$/.test(ip));
        return ip;
    });
    assert.notEqual(...peers);
    run(
        "vm s2 'sudo bash -es'",
        `set -eu
test "$(hostname)" = lima-s2
test "$(cat /etc/machine-id)" = ${machine}
test "$(cat /proc/sys/kernel/random/boot_id)" = ${boot}
for ip in ${peers.join(" ")}; do timeout 2 bash -c "exec 3<>/dev/tcp/$ip/6443"; done
systemd-run --unit=bf6-self-fence --property=RuntimeMaxSec=200 /bin/bash -ec '
start=$SECONDS
last=$SECONDS
while ((SECONDS-start < 180));do
    for ip in ${peers.join(" ")}; do
        if timeout 2 bash -c "exec 3<>/dev/tcp/$ip/6443";then last=$SECONDS;fi
    done
    if ((SECONDS-last >= 85)); then
        echo BF6_SELF_FENCE peer_loss_seconds=$((SECONDS-last))
        journalctl --sync
        sync
        exec systemctl poweroff
    fi
    sleep 2
done'
systemctl is-active bf6-self-fence
`,
    );
    log("GUEST_ARMED");
}
async function main(mode) {
    if (mode === "arm-guest") return armGuest();
    if (mode === "check-placement") {
        placement(binding());
        return log("PLACEMENT_OK");
    }
    if (mode === "init") return init();
    assert(["observe", "fence", "self"].includes(mode));
    log("START", mode);
    let failures = 0;
    for (;;) {
        const s = JSON.parse(readFileSync(file));
        if (s.phase === "RECOVERED") return;
        try {
            if (s.phase === "WATCH") {
                if (isolated(s.baseline, nodes())) {
                    await sleep(3000);
                    if (isolated(s.baseline, nodes())) {
                        unchanged(s);
                        if (mode !== "observe") {
                            if (s.independent !== true) {
                                log("BLOCKED_LOCAL_REPLICA");
                                continue;
                            }
                            assert.deepEqual(placement(s.old), s.replicas);
                        }
                        save(s, "STOP");
                    }
                }
            } else await recover(s, mode);
            failures = 0;
        } catch (e) {
            if (++failures % 5 === 1)
                log(
                    "WAIT",
                    s.phase,
                    e.code ?? e.name,
                    e.stack
                        ?.split("\n")
                        .find((l) => l.includes("bf6-writer.mjs:"))
                        ?.trim(),
                );
        }
        await sleep(2000);
    }
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
    await main(process.argv[2]);
