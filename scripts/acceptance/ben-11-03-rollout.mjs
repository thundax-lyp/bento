import { fixtureName } from "./fixtures/name.mjs";
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import http from "node:http";
import { setTimeout as sleep } from "node:timers/promises";

const prefix = fixtureName("ben1103");
const namespace = "bento-platform";
const previous = "2a56731";
const candidate = "6433f83";
const gate = "acceptance.bento.dev/rollout-permitted";
const issuer = "http://127.0.0.1:8091";
const portal = "portal.ben1103.test";
const deployment = "deployment/bento-server";
const kubeconfig = process.env.BENTO_ROLLOUT_TEST_KUBECONFIG;
assert(kubeconfig, "set BENTO_ROLLOUT_TEST_KUBECONFIG to the dedicated local K3s config");
const image = (tag) => `${prefix}:${tag}`;
const run = (command, args, input) =>
    execFileSync(command, args, {
        input,
        encoding: "utf8",
        timeout: 30_000,
        maxBuffer: 4 * 1024 * 1024,
    }).trim();
const kubeArgs = ["--kubeconfig", kubeconfig];
const kubectl = (...args) => run("kubectl", [...kubeArgs, ...args]);
const platform = (...args) => kubectl("-n", namespace, ...args);
const sandbox = (...args) => kubectl("-n", prefix, ...args);
const sql = (statement) =>
    run("docker", ["exec", prefix + "-pg", "psql", "-U", "postgres", "-Atq", "-v", "ON_ERROR_STOP=1", "-c", statement]);
const get = (name) => JSON.parse(platform("get", name, "-o", "json"));
const digest = (value) => createHash("sha256").update(value).digest("hex");
const forwards = new Set();

async function until(description, probe, milliseconds = 120_000) {
    const deadline = Date.now() + milliseconds;
    while (Date.now() < deadline) {
        const result = await probe();
        if (result) return result;
        await sleep(800);
    }
    assert.fail("Timed out waiting for " + description);
}

function apply(items) {
    run("kubectl", [...kubeArgs, "apply", "-f", "-"], JSON.stringify({ apiVersion: "v1", kind: "List", items }));
}

function resource(kind, name, fields, target = namespace) {
    return { apiVersion: "v1", kind, metadata: { name, namespace: target }, ...fields };
}

function secret(name, stringData) {
    return resource("Secret", name, { stringData });
}

const namespaceList = JSON.parse(kubectl("get", "namespaces", "-o", "json")).items;
assert.equal(kubectl("get", "nodes", "-o", "jsonpath={.items[*].metadata.name}"), prefix);
assert(!namespaceList.some(({ metadata }) => [namespace, prefix].includes(metadata.name)), "use a freshly provisioned dedicated cluster");
assert.equal(sql("SELECT to_regclass('public.default_workspace')"), "", "use a fresh dedicated PostgreSQL database");

const internalConfig = run("docker", ["exec", prefix + "-k3s", "cat", "/etc/rancher/k3s/k3s.yaml"]);
const dockerIP = (name) =>
    run("docker", ["inspect", "-f", `{{(index .NetworkSettings.Networks "${prefix}").IPAddress}}`, name]);
const members = ["active", "waiting"];
const tokens = Object.fromEntries(members.map((member) => [member, randomBytes(24).toString("hex")]));
const discovery = `
const http = require("node:http");
const issuer = "${issuer}";
http.createServer((req, res) => {
    if (req.url !== "/.well-known/openid-configuration") {
        res.writeHead(404).end();
        return;
    }
    res.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify({
        issuer, authorization_endpoint: issuer + "/authorize",
        token_endpoint: issuer + "/token", jwks_uri: issuer + "/keys"
    }));
}).listen(8091, "127.0.0.1");
`;

const base = JSON.parse(kubectl("apply", "--dry-run=client", "-f", "deploy/kubernetes/platform/server.yaml", "-o", "json")).items;
const [workload] = base;
workload.spec.replicas = 2;
workload.spec.progressDeadlineSeconds = 60;
workload.spec.strategy = { type: "RollingUpdate", rollingUpdate: { maxSurge: 1, maxUnavailable: 0 } };
const podSpec = workload.spec.template.spec;
delete podSpec.topologySpreadConstraints;
podSpec.readinessGates = [{ conditionType: gate }];
podSpec.containers[0].image = image(previous);
podSpec.containers[0].imagePullPolicy = "Never";
podSpec.containers.push({
    name: "discovery-fixture",
    image: "node:22-alpine",
    imagePullPolicy: "Never",
    command: ["node", "-e", discovery],
    securityContext: podSpec.containers[0].securityContext,
});
base.forEach((item) => delete item.metadata.annotations);

kubectl("create", "namespace", namespace);
kubectl("create", "namespace", prefix);
apply([
    resource("ConfigMap", "bento-server-config", {
        data: {
            BENTO_PORTAL_ORIGIN: "https://" + portal,
            BENTO_ENV_DOMAIN: "apps.ben1103.test",
            BENTO_OIDC_ISSUER: issuer,
            BENTO_OIDC_CLIENT_ID: "rollout",
            BENTO_OPERATOR_MEMBER_IDS: "active",
            BENTO_KUBE_CONTEXT: "default",
            BENTO_KUBE_NAMESPACE: prefix,
            BENTO_SANDBOX_TEMPLATE: "stream-fixture",
            BENTO_DSH_IMAGE: image("stream"),
            BENTO_DSH_PORT: "3080",
            BENTO_STORAGE_CLASS: prefix,
            BENTO_WORKSPACE_ACCESS_MODE: "ReadWriteOnce",
            BENTO_WORKSPACE_CAPACITY: "64Mi",
        },
    }),
    secret("bento-server-secrets", {
        BENTO_DATABASE_URL: `postgres://postgres@${dockerIP(prefix + "-pg")}/postgres?sslmode=disable`,
        BENTO_OIDC_CLIENT_SECRET: randomBytes(24).toString("hex"),
    }),
    secret("bento-provider-kubeconfig", {
        kubeconfig: internalConfig.replace("127.0.0.1", dockerIP(prefix + "-k3s")),
    }),
    secret("bento-admission", {
        "members.json": JSON.stringify(members.map((memberId) => ({ issuer, subject: memberId, memberId }))),
    }),
    {
        apiVersion: "storage.k8s.io/v1",
        kind: "StorageClass",
        metadata: { name: prefix },
        provisioner: "kubernetes.io/no-provisioner",
        volumeBindingMode: "Immediate",
    },
    ...members.map((member) => ({
        apiVersion: "v1",
        kind: "PersistentVolume",
        metadata: { name: prefix + "-" + member },
        spec: {
            storageClassName: prefix,
            capacity: { storage: "64Mi" },
            accessModes: ["ReadWriteOnce"],
            persistentVolumeReclaimPolicy: "Retain",
            hostPath: { path: "/var/lib/ben1103/" + member, type: "DirectoryOrCreate" },
        },
    })),
    ...base,
]);

function pods(tag) {
    return JSON.parse(platform("get", "pods", "-l", "app.kubernetes.io/name=bento-server", "-o", "json")).items
        .filter((pod) => !pod.metadata.deletionTimestamp && pod.spec.containers[0].image === image(tag));
}

function verifyImage(pod, tag) {
    const id = pod.status.containerStatuses.find(({ name }) => name === "server").imageID;
    const actual = JSON.parse(run("docker", ["exec", prefix + "-k3s", "crictl", "inspecti", id]));
    assert.equal(actual.info.imageSpec.config.Labels["org.opencontainers.image.revision"], run("git", ["rev-parse", tag]));
    return id;
}

function condition(pod, type) {
    return pod.status.conditions?.some((entry) => entry.type === type && entry.status === "True");
}

function permit(pod) {
    platform("patch", "pod", pod.metadata.name, "--subresource=status", "--type=merge", "-p",
        JSON.stringify({ status: { conditions: [...pod.status.conditions, { type: gate, status: "True" }] } }));
}

async function complete(tag) {
    await until("two ready " + tag + " replicas", () => {
        const current = pods(tag);
        current.filter((pod) => condition(pod, "ContainersReady") && !condition(pod, gate)).forEach(permit);
        return current.length === 2 && current.every((pod) => condition(pod, "Ready")) &&
            get(deployment).status.updatedReplicas === 2 && get(deployment).status.availableReplicas === 2;
    });
    platform("rollout", "status", deployment, "--timeout=20s");
    const observed = pods(tag).map((pod) => [pod.metadata.name, verifyImage(pod, tag)]);
    console.log("Completed rollout", tag, JSON.stringify(observed));
    return observed.map(([name]) => name);
}

async function forward(pod) {
    const process = spawn("kubectl", [...kubeArgs, "-n", namespace, "port-forward", "pod/" + pod, ":8080"]);
    forwards.add(process);
    let port;
    let closed = false;
    process.stdout.on("data", (data) => {
        port ??= /127\.0\.0\.1:(\d+) -> 8080/.exec(data)?.[1];
    });
    process.on("exit", () => { closed = true; });
    return until("port forward to " + pod, () => {
        assert(!closed, "port forward closed for " + pod);
        return port;
    }, 10_000);
}

function request(port, path, { host = portal, member, method = "GET", key, cookie, stream = false } = {}) {
    return new Promise((resolve, reject) => {
        const headers = { Host: host, Origin: "https://" + host };
        if (member) headers.Cookie = "__Host-bento-session=" + tokens[member];
        if (cookie) headers.Cookie = cookie;
        if (key) headers["Idempotency-Key"] = key;
        const req = http.request({ host: "127.0.0.1", port, path, method, headers, agent: false }, (res) => {
            let body = "";
            res.setEncoding("utf8");
            if (stream && res.statusCode === 200) {
                const ended = new Promise((done) => res.once("close", done));
                res.once("data", (chunk) => {
                    assert.match(chunk, /data: \d+/);
                    resolve({ ended, res });
                });
                return;
            }
            res.on("data", (chunk) => { body += chunk; });
            res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body }));
            res.on("error", reject);
        });
        req.setTimeout(15_000, () => req.destroy(new Error("HTTP timeout on " + path.split("?")[0])));
        req.on("error", reject);
        req.end();
    });
}

async function json(port, path, status, settings) {
    const response = await request(port, path, settings);
    assert.equal(response.status, status, path + " returned " + response.status);
    return { value: JSON.parse(response.body), headers: response.headers };
}

const summaryPath = "/api/v1/workspaces/default";
const summary = async (port, member) => (await json(port, summaryPath, 200, { member })).value;
async function open(port, member) {
    return json(port, summaryPath + "/open", 202, { method: "POST", key: "rollout-" + member, member });
}

async function stream(port, workspaceId) {
    const { value } = await json(port, `/api/v1/workspaces/${workspaceId}/access`, 200, { method: "POST", member: "active" });
    const entry = new URL(value.entryUrl);
    const exchange = await request(port, entry.pathname + entry.search, { host: entry.host });
    assert.equal(exchange.status, 303);
    const cookie = exchange.headers["set-cookie"].map((value) => value.split(";")[0]).join("; ");
    const active = await request(port, "/stream", { host: entry.host, cookie, stream: true });
    assert(active.ended, "Gateway stream failed with " + active.status);
    return active;
}

function objects() {
    const items = JSON.parse(sandbox("get", "sandboxes,pods,pvc", "-o", "json")).items;
    return items.map(({ kind, metadata, spec }) => ({
        kind, name: metadata.name, uid: metadata.uid, pv: spec.volumeName,
    })).sort((a, b) => a.uid.localeCompare(b.uid));
}

function file(pod, ...args) {
    return sandbox("exec", pod, "-c", "dsh", "--", ...args);
}

function verifySchema(expected) {
    assert.equal(sql("SELECT data_type FROM information_schema.columns WHERE table_name = 'workspace_close_operation' AND column_name = 'write_release_confirmed_at'"), expected);
}

function revision() {
    return get(deployment).metadata.annotations["deployment.kubernetes.io/revision"];
}

function checkService(from) {
    const clusterIP = get("service/bento-server").spec.clusterIP;
    const code = run("kubectl", [...kubeArgs, "-n", namespace, "exec", from, "-c", "discovery-fixture", "--",
        "node", "-e", `
        const req = require("node:http").get({
            host: process.argv[1], port: 8080, path: "/", headers: { Host: process.argv[2] }
        }, res => { console.log(res.statusCode); res.resume(); });
        req.setTimeout(4000, () => req.destroy(new Error("Bento Service timed out")));
        `, clusterIP, portal]);
    assert.equal(code, "303", "healthy Deployment endpoints must continue serving the Bento Service");
}

async function assertDisconnected(connection) {
    await until("original stream closed", () => connection.res.destroyed, 20_000);
    await connection.ended;
}

try {
    const oldPods = await complete(previous);
    const oldRevision = revision();
    verifySchema("");
    for (const member of members) {
        sql(`INSERT INTO bento_login_sessions VALUES ('${digest(tokens[member])}', '${member}', now() + interval '30 minutes')`);
    }
    let oldPort = await forward(oldPods[0]);
    const activeOpen = await open(oldPort, "active");
    const active = await until("original workspace ready", async () => {
        await json(oldPort, activeOpen.headers.location, 200, { member: "active" });
        const value = await summary(oldPort, "active");
        return value.environmentState === "ready" && value;
    });
    assert(activeOpen.headers.location, "active open returned no operation URL");
    const activeResources = objects();
    assert.deepEqual(activeResources.map(({ kind }) => kind).sort(), ["PersistentVolumeClaim", "Pod", "Sandbox"]);
    const activePod = activeResources.find(({ kind }) => kind === "Pod").name;
    const activePV = activeResources.find(({ kind }) => kind === "PersistentVolumeClaim").pv;
    assert(activePV, "original workspace has no bound PV");
    const pvUID = kubectl("get", "pv", activePV, "-o", "jsonpath={.metadata.uid}");
    const proofPath = "/workspace/ben-11-03-proof.txt";
    const payload = randomBytes(64).toString("hex");
    file(activePod, "sh", "-c", 'printf "%s" "$1" > "$2"', "sh", payload, proofPath);
    function verifyFile() {
        const bytes = execFileSync("kubectl", [...kubeArgs, "-n", prefix, "exec", activePod, "-c", "dsh", "--", "cat", proofPath]);
        assert.equal(digest(bytes), digest(payload));
        assert.equal(kubectl("get", "pv", activePV, "-o", "jsonpath={.metadata.uid}"), pvUID);
    }
    verifyFile();

    // A second Sandbox may be allocated, but its Pod cannot start until quota is lifted.
    apply([resource("ResourceQuota", "hold-waiting-pod", { spec: { hard: { pods: "1" } } }, prefix)]);
    await until("pod quota initialized", () => sandbox("get", "quota", "hold-waiting-pod", "-o", "jsonpath={.status.used.pods}") === "1");
    const pending = await open(oldPort, "waiting");
    assert.equal(pending.value.status, "pending_confirmation");
    const pendingPath = pending.headers.location;
    const pendingID = pending.value.operationId;
    assert(pendingID && pendingPath?.endsWith("/" + pendingID));

    const dispositionPath = `/api/v1/ops/workspaces/${active.workspaceId}/disposition`;
    const disposition = (await json(oldPort, dispositionPath, 200, { member: "active" })).value;
    async function checkReplicas(...ports) {
        for (const port of ports) {
            assert.deepEqual(await summary(port, "active"), active);
            const currentDisposition = await json(port, dispositionPath, 200, { member: "active" });
            assert.deepEqual(currentDisposition.value, disposition);
            const op = (await json(port, pendingPath, 200, { member: "waiting" })).value;
            assert.equal(op.operationId, pendingID);
            assert.equal(op.status, "pending_confirmation");
            const replay = await open(port, "waiting");
            assert.equal(replay.headers.location, pendingPath);
            assert.equal(replay.value.operationId, pendingID);
        }
        assert.equal(sql("SELECT count(*) FROM default_workspace WHERE member_id = 'waiting'"), "1");
        verifyFile();
    }

    await checkReplicas(oldPort);
    const start = await stream(oldPort, active.workspaceId);
    platform("set", "image", deployment, "server=" + image(candidate));
    async function coexist() {
        const next = await until("first candidate application ready", () =>
            pods(candidate).find((pod) => condition(pod, "ContainersReady")));
        const remainingOld = pods(previous).filter((pod) => condition(pod, "Ready"));
        assert(remainingOld.length > 0);
        const [old, fresh] = await Promise.all([forward(remainingOld[0].metadata.name), forward(next.metadata.name)]);
        verifyImage(remainingOld[0], previous);
        verifyImage(next, candidate);
        verifySchema("timestamp with time zone");
        await checkReplicas(old, fresh);
        checkService(remainingOld[0].metadata.name);
        console.log("Mixed version parity", remainingOld[0].metadata.name, next.metadata.name, "pending", pendingID);
        return next;
    }

    await coexist();
    const newPods = await complete(candidate);
    await assertDisconnected(start);
    let newPort = await forward(newPods[0]);
    await checkReplicas(newPort);
    (await stream(newPort, active.workspaceId)).res.destroy();
    console.log("Original connection interrupted and re-established after upgrade");

    // Restore the old template before beginning the interrupted rollout.
    platform("rollout", "undo", deployment, "--to-revision=" + oldRevision);
    await complete(previous);
    verifySchema("timestamp with time zone");
    const rollbackRevision = revision();
    platform("set", "image", deployment, "server=" + image(candidate));
    const first = await coexist();
    permit(first);
    const failed = await until("second candidate held out of Service", () => {
        const candidates = pods(candidate);
        return candidates.find((pod) => pod.metadata.uid !== first.metadata.uid &&
            condition(pod, "ContainersReady") && !condition(pod, "Ready"));
    });
    const [survivor] = pods(previous).filter((pod) => condition(pod, "Ready"));
    assert(survivor, "there must be a healthy old replica while the second candidate is held");
    [oldPort, newPort] = await Promise.all([forward(survivor.metadata.name), forward(first.metadata.name)]);
    const interrupted = await stream(newPort, active.workspaceId);
    await checkReplicas(oldPort, newPort);
    await until("real Deployment progress deadline", () =>
        get(deployment).status.conditions?.find(({ type, reason }) =>
            type === "Progressing" && reason === "ProgressDeadlineExceeded"));
    assert(!interrupted.res.destroyed, "candidate stream closed before rollback");
    checkService(survivor.metadata.name);
    await checkReplicas(oldPort, newPort);
    console.log("ProgressDeadlineExceeded with healthy old replica", survivor.metadata.name, "held pod", failed.metadata.name);
    platform("rollout", "undo", deployment, "--to-revision=" + rollbackRevision);
    const recovered = await complete(previous);
    await assertDisconnected(interrupted);
    const recoveredPort = await forward(recovered[0]);
    await checkReplicas(recoveredPort);
    (await stream(recoveredPort, active.workspaceId)).res.destroy();
    verifySchema("timestamp with time zone");

    const reserved = objects().filter(({ kind }) => kind === "Sandbox");
    assert.equal(reserved.length, 2, "only one Sandbox per workspace may be allocated");
    sandbox("delete", "quota", "hold-waiting-pod");
    const waitingSandbox = reserved.find(({ uid }) => !activeResources.some((item) => item.uid === uid));
    sandbox("annotate", "sandbox", waitingSandbox.name, "acceptance.bento.dev/reconcile=quota-released");
    await until("original waiting operation succeeded", async () => {
        const op = (await json(recoveredPort, pendingPath, 200, { member: "waiting" })).value;
        assert.equal(op.operationId, pendingID);
        return op.status === "succeeded";
    });
    const final = objects();
    assert.deepEqual(final.filter(({ kind }) => kind === "Sandbox"), reserved);
    for (const item of activeResources) assert.deepEqual(final.find(({ uid }) => uid === item.uid), item);
    assert.deepEqual(final.map(({ kind }) => kind).sort(), ["PersistentVolumeClaim", "PersistentVolumeClaim", "Pod", "Pod", "Sandbox", "Sandbox"]);
    assert.equal(sql("SELECT count(*) FROM default_workspace WHERE member_id = 'waiting'"), "1");
    verifyFile();
    console.log("Rollback reconnected; original pending operation completed without duplicate allocation");
    console.log("Original workspace/PV/file SHA-256", active.workspaceId, pvUID, digest(payload));
    console.log(platform("get", "events", "--field-selector", "involvedObject.kind=Deployment", "--sort-by=.metadata.creationTimestamp"));
} finally {
    for (const process of forwards) process.kill();
}
