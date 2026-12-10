import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer, request } from "node:https";
import { request as upstreamRequest } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { promisify } from "node:util";

const exec = promisify(execFile);
const prefix = "ben0605-" + randomBytes(4).toString("hex");
const name = (part) => prefix + "-" + part;
const platform = name("platform");
const sandbox = name("sandbox");
const relay = name("relay");
const database = name("db");
const issuer = "http://127.0.0.1:8081";
const app = name("app");
const mgmt = name("management");
const serverImage = name("server");
const fixtureImage = name("fixture") + ":1";
const portal = "portal.ben0605.test";
const appDomain = "env.ben0605.test";
const origin = "https://" + portal;
const namespace = "bento-platform";
const containerKubeconfig = "/var/run/bento/provider/kubeconfig";
const route = "/api/v1/workspaces/default";
const run = async (command, ...args) =>
    (
        await exec(command, args, {
            timeout: 180_000,
            maxBuffer: 8 * 1024 * 1024,
        })
    ).stdout.trim();
const docker = (...args) => run("docker", ...args);
const nodeExec = (node, ...args) => docker("exec", node, ...args);
const kube = (node, ...args) => nodeExec(node, "kubectl", "--kubeconfig=/etc/rancher/k3s/k3s.yaml", ...args);
const platformKube = (...args) => kube(platform, "-n", namespace, ...args);
const sandboxKube = (...args) => kube(sandbox, "-n", "bento-sandbox", ...args);
const sql = (query) => nodeExec(database, "psql", "-AtX", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-c", query);
const secret = () => randomBytes(24).toString("hex");
const members = Object.fromEntries(["ready", "ingress", "network"].map((member) => [member, secret()]));
const evidence = { run: prefix, scenarios: {} };
const cleanup = [];

function track(action) {
    cleanup.unshift(action);
}

async function waitFor(label, probe, timeout = 90_000) {
    const deadline = Date.now() + timeout;
    let last;
    while (Date.now() < deadline) {
        try {
            const result = await probe();
            if (result) return result;
        } catch (error) {
            last = error;
        }
        await sleep(1000);
    }
    throw new Error(label + " did not become ready", { cause: last });
}

async function startContainer(container, ...args) {
    await docker("run", "-d", "--name", container, ...args);
    track(() => docker("rm", "-fv", container));
}

async function copyApply(file, node, temp) {
    await docker("cp", file, node + ":/tmp/" + temp);
    return kube(node, "apply", "-f", "/tmp/" + temp);
}

function configResource(type, resourceName, data) {
    return {
        apiVersion: "v1",
        kind: type,
        metadata: { name: resourceName, namespace },
        [type === "Secret" ? "stringData" : "data"]: data,
    };
}

async function buildImages(parts) {
    const { architecture, dir } = parts;
    await Promise.all([
        run("go", "-C", "apps/bento-server", "build", "-trimpath", "-o", join(dir, "bento-server"), "."),
        run("go", "build", "-trimpath", "-o", join(dir, "fixture"), "./scripts/acceptance/fixtures/ben-02-03/main.go"),
    ]);
    await writeFile(
        join(dir, "Dockerfile"),
        [
            "FROM rancher/k3s:v1.34.1-k3s1",
            "COPY bento-server /usr/local/bin/bento-server",
            "ENV K3S_DATA_DIR=/tmp/k3s HOME=/tmp",
            "USER 10001:10001",
            'ENTRYPOINT ["/usr/local/bin/bento-server"]',
        ].join("\n"),
    );
    await docker("build", "--platform=linux/" + architecture, "-t", serverImage, dir);
    track(() => docker("image", "rm", serverImage));
    await docker(
        "build",
        "--platform=linux/" + architecture,
        "-f",
        "scripts/acceptance/fixtures/ben-02-03/Dockerfile",
        "-t",
        fixtureImage,
        dir,
    );
    track(() => docker("image", "rm", fixtureImage));
}

async function importImage(image, node, dir) {
    const filename = image.replaceAll("/", "-") + ".tar";
    const archive = join(dir, filename);
    await docker("save", "-o", archive, image);
    await docker("cp", archive, node + ":/tmp/" + filename);
    await nodeExec(node, "ctr", "images", "import", "/tmp/" + filename);
}

async function provision(dir) {
    assert.equal(
        await docker("info", "--format", "{{.Name}}/{{.OperatingSystem}}"),
        "docker-desktop/Docker Desktop",
        "the acceptance runner requires local Docker Desktop",
    );
    const architecture = await docker("version", "--format", "{{.Server.Arch}}");
    process.env.GOOS = "linux";
    process.env.GOARCH = architecture;
    process.env.CGO_ENABLED = "0";
    const password = secret();
    await docker("network", "create", app);
    track(() => docker("network", "rm", app));
    await docker("network", "create", mgmt);
    track(() => docker("network", "rm", mgmt));
    const gateway = await docker("network", "inspect", "--format", "{{(index .IPAM.Config 0).Gateway}}", mgmt);
    assert.match(gateway, /^(\d+\.){3}1$/);
    const networkPrefix = gateway.slice(0, -1);
    const relayIP = networkPrefix + "3";
    const platformMgmtIP = networkPrefix + "2";
    await startContainer(database, "--network", app, "-e", "POSTGRES_PASSWORD=" + password, "postgres:17");
    const issuerSource = `
      require('node:http').createServer((req,res) => {
        const base = 'http://' + req.headers.host;
        res.setHeader('content-type','application/json');
        res.end(JSON.stringify({issuer:base, authorization_endpoint:base+'/authorize',
          token_endpoint:base+'/token', jwks_uri:base+'/jwks'}));
      }).listen(8081,'127.0.0.1');`;
    const auditPolicy = JSON.stringify({
        apiVersion: "audit.k8s.io/v1",
        kind: "Policy",
        omitStages: ["RequestReceived", "ResponseStarted"],
        rules: [
            {
                level: "Metadata",
                verbs: ["create"],
                namespaces: ["bento-sandbox"],
                resources: [
                    { group: "", resources: ["persistentvolumeclaims"] },
                    { group: "agents.x-k8s.io", resources: ["sandboxes"] },
                ],
            },
        ],
    });
    for (const [node, cidr, services] of [
        [platform, "10.150.0.0/16", "10.151.0.0/16"],
        [sandbox, "10.152.0.0/16", "10.153.0.0/16"],
    ]) {
        await startContainer(
            node,
            "--privileged",
            "--network",
            app,
            "--hostname",
            node,
            ...(node === platform ? ["-p", "127.0.0.1::30080"] : []),
            ...(node === sandbox ? ["--entrypoint", "/bin/sh"] : []),
            "rancher/k3s:v1.34.1-k3s1",
            ...(node === sandbox
                ? ["-c", 'printf "%s" "$1" > /tmp/audit-policy.json; shift; exec k3s "$@"', "k3s-audit", auditPolicy]
                : []),
            "server",
            "--node-name",
            node,
            ...(node === sandbox
                ? [
                      "--kube-apiserver-arg=audit-policy-file=/tmp/audit-policy.json",
                      "--kube-apiserver-arg=audit-log-path=/tmp/create-audit.jsonl",
                  ]
                : []),
            "--disable=traefik,servicelb,metrics-server,coredns,local-storage",
            "--write-kubeconfig-mode=600",
            "--cluster-cidr=" + cidr,
            "--service-cidr=" + services,
            "--tls-san=" + relayIP,
        );
    }
    await buildImages({ architecture, dir });
    evidence.serverImage = await docker("image", "inspect", "--format", "{{.Id}}", serverImage);
    for (const node of [platform, sandbox]) {
        await waitFor(node + " API", () => kube(node, "get", "--raw=/readyz"));
        await waitFor(node + " registration", () => kube(node, "get", "node/" + node, "-o", "name"));
        await kube(node, "wait", "--for=condition=Ready", "node/" + node, "--timeout=90s");
    }
    const uid = (node) => kube(node, "get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}");
    evidence.clusters = {
        platform: await uid(platform),
        sandbox: await uid(sandbox),
    };
    assert.notEqual(evidence.clusters.platform, evidence.clusters.sandbox);
    const ip = (node) =>
        docker("inspect", "--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", node);
    const platformIP = await ip(platform);
    const sandboxIP = await ip(sandbox);
    await nodeExec(platform, "ip", "route", "add", "10.152.0.0/16", "via", sandboxIP);
    await nodeExec(sandbox, "ip", "route", "add", "10.150.0.0/16", "via", platformIP);
    await docker("network", "connect", "--ip", platformMgmtIP, mgmt, platform);
    const relaySource = `
      const fs = require('node:fs');
      const net = require('node:net');
      net.createServer(client => {
        const target = net.connect(6443, process.argv[1]);
        client.pipe(target).pipe(client);
        client.on('error', () => target.destroy());
        target.on('error', () => client.destroy());
        client.on('close', () => target.destroy());
        target.on('close', () => client.destroy());
      }).listen(6443, '0.0.0.0', () => fs.writeFileSync('/tmp/listener.pid', String(process.pid)));`;
    await startContainer(relay, "--network", mgmt, "--ip", relayIP, "node:22-alpine", "sleep", "86400");
    await docker("network", "connect", app, relay);
    const startListener = () => docker("exec", "-d", relay, "node", "-e", relaySource, sandboxIP);
    const stopListener = () =>
        nodeExec(
            relay,
            "node",
            "-e",
            "process.kill(Number(require('node:fs').readFileSync('/tmp/listener.pid', 'utf8')))",
        );
    const listenerUp = async () =>
        (await nodeExec(
            relay,
            "node",
            "-e",
            `
        const socket = require('node:net').connect(6443, '127.0.0.1');
        socket.on('connect', () => { console.log('up'); socket.destroy(); });
        socket.on('error', () => console.log('down'));
        socket.setTimeout(1000, () => { console.log('down'); socket.destroy(); });
    `,
        )) === "up";
    await startListener();
    await waitFor("management listener", listenerUp);

    const controller = await run("kubectl", "kustomize", "deploy/kubernetes/controller");
    await writeFile(join(dir, "controller.yaml"), controller);
    await copyApply(join(dir, "controller.yaml"), sandbox, "controller.yaml");
    await copyApply("deploy/kubernetes/sandbox/access.yaml", sandbox, "provider-access.yaml");
    const policy = (await readFile("deploy/kubernetes/sandbox/network.yaml", "utf8"))
        .replace("192.0.2.1/32", platformIP + "/32")
        .replace("port: 3000", "port: 3080");
    await writeFile(join(dir, "policy.yaml"), policy);
    await copyApply(join(dir, "policy.yaml"), sandbox, "policy.yaml");
    await importImage(fixtureImage, sandbox, dir);
    const controllerImage = await kube(
        sandbox,
        "-n",
        "agent-sandbox-system",
        "get",
        "deployment/agent-sandbox-controller",
        "-o",
        "jsonpath={.spec.template.spec.containers[0].image}",
    );
    await docker("pull", controllerImage);
    await importImage(controllerImage, sandbox, dir);
    await kube(
        sandbox,
        "-n",
        "agent-sandbox-system",
        "rollout",
        "status",
        "deployment/agent-sandbox-controller",
        "--timeout=150s",
    );
    await importImage(serverImage, platform, dir);
    await importImage("node:22-alpine", platform, dir);

    // Preallocate the backing volumes so storage provisioning cannot mask management faults.
    const volumes = [0, 1, 2].map((index) => ({
        apiVersion: "v1",
        kind: "PersistentVolume",
        metadata: { name: "ben0605-volume-" + index },
        spec: {
            capacity: { storage: "1Gi" },
            accessModes: ["ReadWriteOnce"],
            storageClassName: "ben0605-local",
            persistentVolumeReclaimPolicy: "Retain",
            hostPath: { path: "/var/lib/ben0605/" + index, type: "DirectoryOrCreate" },
        },
    }));
    await writeFile(join(dir, "storage.json"), JSON.stringify({ apiVersion: "v1", kind: "List", items: volumes }));
    await copyApply(join(dir, "storage.json"), sandbox, "storage.json");

    const token = await sandboxKube("create", "token", "bento-provider", "--duration=1h");
    const ca = await kube(
        sandbox,
        "config",
        "view",
        "--raw",
        "-o",
        "jsonpath={.clusters[0].cluster.certificate-authority-data}",
    );
    const provider = {
        apiVersion: "v1",
        kind: "Config",
        "current-context": "sandbox",
        clusters: [
            {
                name: "sandbox",
                cluster: {
                    server: "https://" + relayIP + ":6443",
                    "certificate-authority-data": ca,
                },
            },
        ],
        contexts: [
            {
                name: "sandbox",
                context: { cluster: "sandbox", user: "provider" },
            },
        ],
        users: [{ name: "provider", user: { token } }],
    };
    const providerKubeconfig = JSON.stringify(provider);
    await copyApply("deploy/kubernetes/platform/namespace.yaml", platform, "platform-namespace.yaml");
    const config = configResource("ConfigMap", "bento-server-config", {
        BENTO_PORTAL_ORIGIN: origin,
        BENTO_ENV_DOMAIN: appDomain,
        BENTO_OIDC_ISSUER: issuer,
        BENTO_OIDC_CLIENT_ID: "fixture",
        BENTO_KUBE_CONTEXT: "sandbox",
        BENTO_KUBE_NAMESPACE: "bento-sandbox",
        BENTO_SANDBOX_TEMPLATE: "isolated",
        BENTO_DSH_IMAGE: fixtureImage,
        BENTO_DSH_PORT: "3080",
        BENTO_STORAGE_CLASS: "ben0605-local",
        BENTO_WORKSPACE_ACCESS_MODE: "ReadWriteOnce",
        BENTO_WORKSPACE_CAPACITY: "1Gi",
    });
    const resources = [
        config,
        configResource("Secret", "bento-server-secrets", {
            BENTO_DATABASE_URL:
                "postgres://postgres:" + password + "@" + (await ip(database)) + ":5432/postgres?sslmode=disable",
            BENTO_OIDC_CLIENT_SECRET: secret(),
        }),
        configResource("Secret", "bento-admission", {
            "members.json": JSON.stringify(
                Object.keys(members).map((member) => ({
                    issuer,
                    subject: member,
                    memberId: member,
                })),
            ),
        }),
        configResource("Secret", "bento-provider-kubeconfig", {
            kubeconfig: providerKubeconfig,
        }),
    ];
    await writeFile(join(dir, "config.json"), JSON.stringify({ apiVersion: "v1", kind: "List", items: resources }), {
        mode: 0o600,
    });
    await copyApply(join(dir, "config.json"), platform, "bento-config.json");
    const deployment = (await readFile("deploy/kubernetes/platform/server.yaml", "utf8"))
        .replace("replicas: 3", "replicas: 1")
        .replace("bento-server:replace-me", serverImage + ":latest")
        .replace("envFrom:", "imagePullPolicy: Never\n                  envFrom:")
        .replace(
            "    selector:\n        app.kubernetes.io/name: bento-server",
            "    type: NodePort\n    selector:\n        app.kubernetes.io/name: bento-server",
        )
        .replace("          targetPort: http", "          targetPort: http\n          nodePort: 30080");
    const sidecar = [
        "                - name: fixture-oidc",
        "                  image: docker.io/library/node:22-alpine",
        "                  imagePullPolicy: Never",
        "                  command: " + JSON.stringify(["node", "-e", issuerSource]),
    ].join("\n");
    await writeFile(
        join(dir, "server.yaml"),
        deployment.replace("            volumes:", sidecar + "\n            volumes:"),
    );
    await copyApply(join(dir, "server.yaml"), platform, "server.yaml");
    try {
        await platformKube("rollout", "status", "deploy/bento-server", "--timeout=90s");
    } catch (error) {
        console.error(await platformKube("get", "pods", "-o", "wide"));
        console.error(await platformKube("logs", "deploy/bento-server").catch(() => ""));
        throw error;
    }
    for (const [member, session] of Object.entries(members)) {
        const hash = createHash("sha256").update(session).digest("hex");
        await sql(`INSERT INTO bento_login_sessions (session_id, member_id, expires_at)
            VALUES ('${hash}', '${member}', now() + interval '1 hour')`);
    }
    const providerExec = (...args) =>
        platformKube(
            "exec",
            "deploy/bento-server",
            "-c",
            "server",
            "--",
            "kubectl",
            "--kubeconfig=" + containerKubeconfig,
            "--request-timeout=5s",
            ...args,
        );
    assert.equal(
        await providerExec("auth", "whoami", "-o", "jsonpath={.status.userInfo.username}"),
        "system:serviceaccount:bento-sandbox:bento-provider",
    );
    return { providerExec, startListener, stopListener, listenerUp, relayIP };
}

async function startPortal(dir) {
    const key = join(dir, "portal.key");
    const cert = join(dir, "portal.crt");
    await run(
        "openssl",
        "req",
        "-x509",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-days",
        "1",
        "-subj",
        "/CN=" + portal,
        "-addext",
        "subjectAltName=DNS:" + portal + ",DNS:*." + appDomain,
        "-keyout",
        key,
        "-out",
        cert,
    );
    const address = await docker("port", platform, "30080/tcp");
    assert.match(address, /^127\.0\.0\.1:\d+$/);
    const ca = await readFile(cert);
    const proxy = createServer({ key: await readFile(key), cert: ca }, (incoming, outgoing) => {
        const upstream = upstreamRequest(
            "http://" + address + incoming.url,
            {
                method: incoming.method,
                headers: incoming.headers,
            },
            (response) => {
                outgoing.writeHead(response.statusCode, response.headers);
                response.pipe(outgoing);
            },
        );
        upstream.on("error", () => outgoing.destroy());
        outgoing.on("close", () => upstream.destroy());
        incoming.pipe(upstream);
    });
    await new Promise((resolve) => proxy.listen(0, "127.0.0.1", resolve));
    track(() => new Promise((resolve) => proxy.close(resolve)));
    return (
        member,
        method,
        path,
        status,
        { host = portal, cookies = ["__Host-bento-session=" + members[member]], stream = false } = {},
    ) =>
        new Promise((resolve, reject) => {
            const req = request(
                {
                    host: "127.0.0.1",
                    servername: host,
                    port: proxy.address().port,
                    ca,
                    method,
                    path,
                    headers: {
                        Host: host,
                        Origin: "https://" + host,
                        Cookie: cookies.join("; "),
                        "Idempotency-Key": member + "-original",
                    },
                },
                (response) => {
                    if (response.statusCode !== status) {
                        response.resume();
                        reject(
                            new Error(
                                `${method} ${path.split("?")[0]} returned ${response.statusCode}, expected ${status}`,
                            ),
                        );
                        return;
                    }
                    response.setEncoding("utf8");
                    response.on("error", reject);
                    if (stream) {
                        if (response.headers["content-type"] !== "text/event-stream") {
                            response.destroy();
                            reject(new Error("Gateway did not return the authenticated event stream"));
                            return;
                        }
                        track(() => req.destroy());
                        resolve(response[Symbol.asyncIterator]());
                        return;
                    }
                    let data = "";
                    response.on("data", (chunk) => {
                        data += chunk;
                    });
                    response.on("end", () => resolve({ text: data, headers: response.headers }));
                },
            );
            req.on("error", reject);
            req.setTimeout(70_000, () => req.destroy(new Error("portal request timed out")));
            req.end();
        });
}

async function allocation(member) {
    return JSON.parse(await sql(`SELECT row_to_json(w) FROM default_workspace w WHERE member_id = '${member}'`));
}

async function inventory() {
    const resources = async (kind) => JSON.parse(await sandboxKube("get", kind, "-o", "json")).items;
    const [claims, volumes, sandboxes, pods] = await Promise.all([
        resources("pvc"),
        resources("pv"),
        resources("sandboxes"),
        resources("pods"),
    ]);
    const ids = (items) => Object.fromEntries(items.map(({ metadata }) => [metadata.name, metadata.uid]));
    return {
        claims: ids(claims),
        volumes: ids(volumes.filter((volume) => volume.spec.claimRef?.namespace === "bento-sandbox")),
        sandboxes: ids(sandboxes),
        pods: ids(pods),
    };
}

async function providerCreates() {
    const audit = await nodeExec(sandbox, "cat", "/tmp/create-audit.jsonl");
    return audit
        .split("\n")
        .filter(Boolean)
        .map((line) => JSON.parse(line))
        .filter((event) => event.user.username === "system:serviceaccount:bento-sandbox:bento-provider")
        .map((event) => ({
            resource: event.objectRef.resource,
            name: event.objectRef.name,
            status: event.responseStatus.code,
        }));
}

async function bindingInventory(row, snapshot) {
    const claimHash = createHash("sha256").update(row.workspace_id).digest("hex").slice(0, 32);
    const sandboxHash = createHash("sha256").update(row.allocation_key).digest("hex").slice(0, 32);
    const claim = "workspace-" + claimHash;
    const sandboxName = "dsh-" + sandboxHash;
    const claimUID = snapshot.claims[claim];
    const [dbClaim, dbVolume] = row.volume.split("/");
    assert.ok(claimUID);
    assert.equal(dbClaim, claimUID);
    assert.ok(Object.values(snapshot.volumes).includes(dbVolume));
    assert.equal(snapshot.sandboxes[sandboxName], row.version);
    assert.equal(snapshot.pods[sandboxName], row.instance);
    const read = async (kind, resource) => JSON.parse(await sandboxKube("get", kind, resource, "-o", "json"));
    const [actualClaim, pod] = await Promise.all([read("pvc", claim), read("pod", sandboxName)]);
    const pv = await read("pv", actualClaim.spec.volumeName);
    assert.equal(pv.metadata.uid, dbVolume);
    assert.equal(pv.spec.claimRef.uid, claimUID);
    assert.equal(pv.spec.claimRef.namespace, "bento-sandbox");
    assert.equal(pv.spec.claimRef.name, claim);
    assert.ok(pod.metadata.ownerReferences.some((owner) => owner.controller && owner.uid === row.version));
    assert.equal(new URL(row.target).hostname, pod.status.podIP);
    return {
        claim,
        sandbox: sandboxName,
        claimUID,
        volumeUID: dbVolume,
        sandboxUID: row.version,
        podUID: row.instance,
    };
}

async function exercise(http, { providerExec, startListener, stopListener, listenerUp, relayIP }) {
    const open = async (member) => {
        const response = await http(member, "POST", route + "/open", 202);
        const op = JSON.parse(response.text);
        assert.equal(response.headers.location, "/api/v1/operations/" + op.operationId);
        return { ...op, location: response.headers.location };
    };
    const getOperation = async (member, operation) => {
        const result = JSON.parse((await http(member, "GET", operation.location, 200)).text);
        assert.equal(result.operationId, operation.operationId);
        return result.status;
    };
    const finish = (member, operation) =>
        waitFor(member + " original operation", async () => (await getOperation(member, operation)) === "succeeded");

    async function launch(member, workspaceID) {
        const entry = JSON.parse(
            (await http(member, "POST", "/api/v1/workspaces/" + workspaceID + "/access", 200)).text,
        );
        const url = new URL(entry.entryUrl);
        assert.equal(url.hostname, workspaceID + "." + appDomain);
        const grant = await http(member, "GET", url.pathname + url.search, 303, { host: url.hostname, cookies: [] });
        const endpoint = {
            host: url.hostname,
            cookies: grant.headers["set-cookie"].map((cookie) => cookie.split(";")[0]),
        };
        const response = await http(member, "GET", "/", 200, endpoint);
        assert.match(response.text, /BEN-02-03 fixture/);
        return endpoint;
    }

    assert.match((await http("ready", "GET", "/", 200)).text, /Workspace/);
    const readyOperation = await open("ready");
    await finish("ready", readyOperation);
    const ready = await allocation("ready");
    const readyIds = await bindingInventory(ready, await inventory());
    const readyEndpoint = await launch("ready", ready.workspace_id);
    const stream = await http("ready", "GET", "/stream", 200, { ...readyEndpoint, stream: true });
    let eventBuffer = "";
    async function readEventAfter(since) {
        for (;;) {
            const end = eventBuffer.indexOf("\n\n");
            if (end !== -1) {
                const timestamp = Number(eventBuffer.slice(0, end).match(/^data: (\d+)$/)?.[1]);
                eventBuffer = eventBuffer.slice(end + 2);
                if (timestamp >= since) return timestamp;
                continue;
            }
            const event = await stream.next();
            assert.ok(!event.done, "authenticated Gateway event stream closed");
            eventBuffer += event.value;
        }
    }
    await readEventAfter(0);
    const marker = "original-" + prefix;
    await sandboxKube(
        "exec",
        readyIds.sandbox,
        "--",
        "sh",
        "-c",
        "printf '%s' \"$1\" > /workspace/ben0605.txt",
        "_",
        marker,
    );
    const readMarker = () => sandboxKube("exec", readyIds.sandbox, "--", "cat", "/workspace/ben0605.txt");
    const probeDirect = async () => {
        const target = new URL(ready.target);
        const response = await platformKube(
            "exec",
            "deploy/bento-server",
            "-c",
            "server",
            "--",
            "wget",
            "-T",
            "5",
            "-S",
            "-O",
            "-",
            "--header",
            "Cookie: dsh-auth-fixture=launch-confirmed",
            target.origin,
        );
        assert.match(response, /BEN-02-03 fixture/);
    };
    const api = () => providerExec("get", "--raw=/version");

    for (const [member, interrupt, restore] of [
        [
            "ingress",
            async () => {
                await stopListener();
                await waitFor("management listener stopped", async () => !(await listenerUp()));
            },
            startListener,
        ],
        [
            "network",
            () => nodeExec(platform, "ip", "route", "add", "unreachable", relayIP + "/32"),
            () => nodeExec(platform, "ip", "route", "del", "unreachable", relayIP + "/32"),
        ],
    ]) {
        await api();
        await probeDirect();
        console.log("Injecting " + member + " outage");
        // Leave a committed allocation unobserved for the network case.
        const existing = member === "network" ? await open(member) : null;
        if (existing) {
            assert.equal(existing.status, "pending_confirmation");
            await waitFor("committed allocation", async () => {
                assert.deepEqual(await open(member), existing);
                const snapshot = await inventory();
                return Object.values(snapshot).every((objects) => Object.keys(objects).length === 3);
            });
        }
        const before = await inventory();
        const reservedBeforeOutage = existing && (await allocation(member));
        const auditBefore = await providerCreates();
        const committedPod =
            existing &&
            "dsh-" + createHash("sha256").update(reservedBeforeOutage.allocation_key).digest("hex").slice(0, 32);
        if (committedPod) {
            await sandboxKube("wait", "--for=condition=Ready", "pod/" + committedPod, "--timeout=60s");
            await sandboxKube("exec", committedPod, "--", "touch", "/workspace/" + marker);
        }
        let operation;
        let reservation;
        await interrupt();
        const interruptedAt = Date.now();
        try {
            assert.equal(await listenerUp(), member === "network");
            await assert.rejects(api);
            operation = existing ?? (await open(member));
            assert.equal(operation.status, "pending_confirmation");
            reservation = await allocation(member);
            if (reservedBeforeOutage) assert.deepEqual(reservation, reservedBeforeOutage);
            assert.equal(reservation.operation_id, operation.operationId);
            assert.equal(reservation.instance, null);
            assert.equal(reservation.volume, null);
            assert.equal(reservation.version, null);
            assert.equal(await getOperation(member, operation), "pending_confirmation");
            const summary = JSON.parse((await http(member, "GET", route, 200)).text);
            assert.equal(summary.openOperationId, operation.operationId);
            assert.equal(summary.workspaceId, reservation.workspace_id);
            assert.equal(summary.appUrl, undefined);
            assert.deepEqual(await open(member), operation);
            await http(member, "POST", "/api/v1/workspaces/" + reservation.workspace_id + "/access", 404);
            assert.deepEqual(await allocation(member), reservation);
            assert.deepEqual(await inventory(), before);
            assert.deepEqual(await providerCreates(), auditBefore);
            if (committedPod) await sandboxKube("exec", committedPod, "--", "test", "-f", "/workspace/" + marker);
            assert.deepEqual(await allocation("ready"), ready);
            assert.equal(await readMarker(), marker);
            await probeDirect();
            assert.equal(await getOperation("ready", readyOperation), "succeeded");
            await http("ready", "POST", "/api/v1/workspaces/" + ready.workspace_id + "/access", 404);
            await http("ready", "GET", "/", 401, readyEndpoint);
            const eventAt = await readEventAfter(interruptedAt + 11_000);
            await assert.rejects(api);
            evidence.scenarios[member] = {
                before,
                pending: {
                    operationId: operation.operationId,
                    workspaceId: reservation.workspace_id,
                },
                providerUnavailable: true,
                directAppReachable: true,
                confirmedOperationRetained: true,
                readyGatewayAccess: 404,
                readyGatewayRequest: 401,
                existingStreamMillisecondsIntoOutage: eventAt - interruptedAt,
            };
        } finally {
            await restore();
        }
        await waitFor("Provider recovery", api);
        await finish(member, operation);
        const recovered = await allocation(member);
        for (const field of ["workspace_id", "operation_id", "allocation_key", "template"]) {
            assert.equal(recovered[field], reservation[field]);
        }
        const auditAfter = await providerCreates();
        assert.deepEqual(auditAfter.slice(0, auditBefore.length), auditBefore);
        const newCreates = auditAfter.slice(auditBefore.length);
        assert.deepEqual(
            newCreates.map(({ resource, status }) => [resource, status]),
            existing
                ? []
                : [
                      ["persistentvolumeclaims", 201],
                      ["sandboxes", 201],
                  ],
        );
        if (committedPod) await sandboxKube("exec", committedPod, "--", "test", "-f", "/workspace/" + marker);
        const after = await inventory();
        const expectedCount = member === "ingress" ? 2 : 3;
        for (const kind of Object.keys(before)) {
            assert.equal(Object.keys(after[kind]).length, expectedCount);
            for (const [resource, uid] of Object.entries(before[kind])) assert.equal(after[kind][resource], uid);
        }
        const binding = await bindingInventory(recovered, after);
        assert.equal((await open(member)).status, "succeeded");
        assert.match((await http("ready", "GET", "/", 200, readyEndpoint)).text, /BEN-02-03 fixture/);
        await launch(member, recovered.workspace_id);
        assert.deepEqual(await allocation("ready"), ready);
        assert.equal(await readMarker(), marker);
        Object.assign(evidence.scenarios[member], {
            recovered: binding,
            after,
            createAttemptsDuringOutage: 0,
            newCreates,
        });
        console.log("Recovered " + member + " original operation " + operation.operationId);
    }
    evidence.ready = { operationId: readyOperation.operationId, ...readyIds };
}

function reportFailure(error) {
    // execFile's fallback message includes the full command line.
    console.error(error.cmd ? error.stderr?.trim() || "Local command failed (" + error.code + ")" : error.message);
}

const output = process.argv[2];
if (!output || process.argv.length !== 3)
    throw new Error("Usage: node scripts/acceptance/ben-06-05-management-outage.mjs <new-evidence.json>");
await writeFile(output, "", { flag: "wx", mode: 0o600 });
const dir = await mkdtemp(join(tmpdir(), prefix + "-"));
track(() => rm(dir, { recursive: true, force: true }));
try {
    evidence.checkoutHead = await run("git", "rev-parse", "HEAD");
    console.log("Provisioning local " + prefix);
    const provider = await provision(dir);
    await exercise(await startPortal(dir), provider);
} catch (error) {
    process.exitCode = 1;
    reportFailure(error);
    if (error.cause) reportFailure(error.cause);
} finally {
    const failed = [];
    for (const action of cleanup) {
        try {
            await action();
        } catch (error) {
            failed.push(error.stderr?.trim() || "cleanup command failed");
        }
    }
    evidence.cleanup = failed.length ? "failed" : "complete";
    evidence.result = process.exitCode || failed.length ? "failed" : "passed";
    await writeFile(output, JSON.stringify(evidence, null, 2) + "\n");
    if (failed.length) {
        console.error("Cleanup failed for " + prefix, failed);
        process.exitCode = 1;
    }
}
