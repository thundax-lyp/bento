import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { once } from "node:events";
import { createServer } from "node:http";
import { connect } from "node:net";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

const exec = promisify(execFile);
const limitsNames = ["BENTO_PDF_MAX_BYTES", "BENTO_PDF_WORKSPACE_QUOTA_BYTES"];
const observer = fileURLToPath(
    new URL("./ben-a02-kubernetes.mjs", import.meta.url),
);

export async function kubernetesLimitsConfig(path) {
    const config = JSON.parse(await readFile(path, "utf8"));
    const portal = new URL(config.portal);
    const issuer = new URL(config.issuer);
    assert(
        Number(portal.port) > 0 &&
            Number(issuer.port) > 0 &&
            portal.port !== issuer.port,
    );
    assert.equal(config.portal, "https://portal.a02.test:" + portal.port);
    assert.equal(config.issuer, "http://127.0.0.1:" + issuer.port);
    assert(
        config.inventoryKubeconfig &&
            config.inventoryKubeconfig !== config.kubeconfig,
        "Use distinct binding observer and inventory credentials",
    );
    const kubectl = async (kubeconfig, ...args) => {
        const { stdout } = await exec(
            "kubectl",
            [
                "--kubeconfig",
                kubeconfig,
                "--context",
                config.context,
                "--namespace",
                config.namespace,
                "--request-timeout=10s",
                ...args,
            ],
            { timeout: 15_000, maxBuffer: 1024 * 1024 },
        );
        return stdout;
    };
    const pods = async () =>
        JSON.parse(
            await kubectl(config.kubeconfig, "get", "pods", "-o", "json"),
        ).items;

    const proxy = createServer();
    proxy.on("connect", (request, client, head) => {
        if (
            request.url !== portal.host &&
            !/^[a-z0-9-]+\.apps\.a02\.test:443$/.test(request.url)
        ) {
            client.destroy();
            return;
        }
        const target = connect(Number(portal.port), "127.0.0.1", () => {
            client.write("HTTP/1.1 200 Connection Established\r\n\r\n");
            if (head.length) target.write(head);
            client.pipe(target).pipe(client);
        });
        target.on("error", () => client.destroy());
        target.on("close", () => client.destroy());
        client.on("error", () => target.destroy());
        client.on("close", () => target.destroy());
    });
    proxy.listen(0, "127.0.0.1");
    await once(proxy, "listening");
    return {
        proxy: {
            server: "http://127.0.0.1:" + proxy.address().port,
            bypass: "127.0.0.1",
        },
        close: () => proxy.close(),
        async enter(context, page) {
            const before = (await pods()).map(({ metadata }) => metadata.uid);
            await context.addCookies([
                {
                    name: "test_subject",
                    value: "a02-member",
                    url: issuer.origin,
                },
            ]);
            const oidc = page.waitForResponse(
                (response) =>
                    response.url().startsWith(issuer.origin + "/authorize?") &&
                    response.status() === 303,
            );
            await Promise.all([oidc, page.goto(config.portal)]);
            const entry = page.waitForResponse(
                (response) =>
                    new URL(response.url()).hostname.endsWith(
                        ".apps.a02.test",
                    ) && new URL(response.url()).pathname === "/_bento/entry",
                { timeout: 125_000 },
            );
            const [redeemed] = await Promise.all([
                entry,
                page.locator("#open").click(),
            ]);
            assert.equal(redeemed.status(), 303);
            assert.equal(redeemed.headers().location, "/");
            const origin = new URL(redeemed.url()).origin;
            await page.waitForURL(origin + "/");
            const portal = await context.newPage();
            await portal.goto(config.portal + "/api/v1/workspaces/default");
            const { workspaceId, environmentState } = JSON.parse(
                await portal.locator("body").innerText(),
            );
            await portal.close();
            assert.equal(environmentState, "ready");
            assert.equal(origin, "https://" + workspaceId + ".apps.a02.test");

            async function observeBinding() {
                const { stdout } = await exec(
                    process.execPath,
                    [observer, path, "binding", workspaceId],
                    { timeout: 45_000 },
                );
                return JSON.parse(stdout);
            }
            const initial = await observeBinding();
            const binding = { ...initial };
            const pod = (await pods()).find(
                ({ metadata }) => metadata.uid === binding.instanceId,
            );
            assert(
                pod && !before.includes(binding.instanceId),
                "Allocation must create a new Pod",
            );
            const { name } = pod.metadata;
            const container = pod.spec.containers.find(
                ({ name }) => name === "dsh",
            );
            const observed = limitsNames.map(
                (key) => container.env.find(({ name }) => name === key)?.value,
            );
            assert.deepEqual(observed, ["524288", "2097152"]);
            const podExec = (...args) =>
                kubectl(
                    config.inventoryKubeconfig,
                    "exec",
                    name,
                    "-c",
                    "dsh",
                    "--",
                    ...args,
                );
            const runtime = (await podExec("printenv", ...limitsNames))
                .trim()
                .split("\n");
            assert.deepEqual(runtime, observed);
            binding.pod = name;
            binding.image = container.image;
            binding.imageID = pod.status.containerStatuses.find(
                ({ name }) => name === "dsh",
            ).imageID;
            binding.dshVersion = (await podExec("dsh", "--version")).trim();
            binding.pdfEnv = Object.fromEntries(
                limitsNames.map((key, index) => [key, runtime[index]]),
            );
            return {
                origin,
                binding,
                async verifyBinding() {
                    assert.deepEqual(
                        await observeBinding(),
                        initial,
                        "The Workspace, Pod or volume binding changed during the test",
                    );
                },
                async inventory() {
                    const records = await podExec(
                        "node",
                        "--input-type=module",
                        "-e",
                        `
                        import { createHash } from 'node:crypto';
                        import { readFile, readdir } from 'node:fs/promises';
                        const records = [];
                        async function walk(prefix = '') {
                            const entries = await readdir('/workspace/' + prefix, { withFileTypes: true });
                            for (const entry of entries.sort((a, b) => a.name.localeCompare(b.name))) {
                                if (!prefix && entry.name === '.dsh' && entry.isDirectory()) continue;
                                const name = prefix + entry.name;
                                if (entry.isDirectory()) {
                                    records.push({ name, directory: true });
                                    await walk(name + '/');
                                } else {
                                    if (!entry.isFile()) throw new Error('Unexpected Workspace entry type');
                                    const bytes = await readFile('/workspace/' + name);
                                    records.push({ name, bytes: bytes.length, sha256: createHash('sha256').update(bytes).digest('hex') });
                                }
                            }
                        }
                        await walk();
                        console.log(JSON.stringify(records));
                    `,
                    );
                    return JSON.parse(records);
                },
            };
        },
    };
}
