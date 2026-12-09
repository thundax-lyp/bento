import { spawn } from "node:child_process";
import { once } from "node:events";
import { readFile } from "node:fs/promises";
import { createInterface } from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";

const marker = "BENTO_PROVIDER_STOP_TARGET ";
const fields = [
    "platformKubeconfig",
    "platformContext",
    "platformPod",
    "sandboxContext",
    "sandboxNodeContainer",
    "providerKubeconfigInPod",
    "observerKubeconfigOnNode",
    "testBinaryInPod",
    "observerBinaryOnNode",
    "image",
    "storageClass",
];

async function publish(config, input) {
    const deadline = Date.now() + 45_000;
    let error = "";
    while (Date.now() < deadline) {
        const observer = spawn(
            "docker",
            [
                "exec",
                "-i",
                "-e",
                `BENTO_KUBECONFIG=${config.observerKubeconfigOnNode}`,
                "-e",
                `BENTO_KUBE_CONTEXT=${config.sandboxContext}`,
                "-e",
                "BENTO_KUBE_NAMESPACE=bento-sandbox",
                "-e",
                "BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence",
                config.sandboxNodeContainer,
                config.observerBinaryOnNode,
            ],
            { stdio: ["pipe", "ignore", "pipe"] },
        );
        const exit = once(observer, "close");
        error = "";
        observer.stderr.setEncoding("utf8").on("data", (chunk) => {
            error = (error + chunk).slice(-2048);
        });
        // A failed child can exit before reading its input.
        observer.stdin.on("error", () => {});
        observer.stdin.end(input);
        const [code] = await exit;
        if (code === 0) return;
        await sleep(1000);
    }
    throw new Error(`Node did not publish evidence: ${error.trim()}`);
}

async function run(config) {
    const runner = spawn(
        "kubectl",
        [
            "--kubeconfig",
            config.platformKubeconfig,
            "--context",
            config.platformContext,
            "-n",
            "bento-platform",
            "exec",
            config.platformPod,
            "--",
            "env",
            `BENTO_PROVIDER_E2E_KUBECONFIG=${config.providerKubeconfigInPod}`,
            `BENTO_PROVIDER_E2E_CONTEXT=${config.sandboxContext}`,
            `BENTO_PROVIDER_E2E_IMAGE=${config.image}`,
            `BENTO_PROVIDER_E2E_STORAGE=${config.storageClass}`,
            config.testBinaryInPod,
            "-test.v",
            "-test.run=^TestKubernetesCrossClusterLifecycle$",
            "-test.timeout=170s",
        ],
        { stdio: ["ignore", "pipe", "inherit"] },
    );
    const exit = once(runner, "close");
    const lines = createInterface({ input: runner.stdout });
    let observed = false;
    try {
        for await (const line of lines) {
            if (!line.startsWith(marker)) {
                console.log(line);
                continue;
            }
            if (observed) throw new Error("Unexpected duplicate stop target");
            const stop = JSON.parse(line.slice(marker.length));
            await publish(config, JSON.stringify(stop));
            observed = true;
            console.log("Isolated node published the matching fence receipt");
        }
        const [code] = await exit;
        if (code !== 0 || !observed) {
            throw new Error(`Cross-cluster acceptance failed (exit ${code})`);
        }
    } finally {
        lines.close();
        if (runner.exitCode === null) runner.kill("SIGTERM");
    }
}

try {
    const path = process.argv[2];
    if (!path)
        throw new Error(
            "Usage: node ben-a02-provider.mjs <isolated-config.json>",
        );
    const config = JSON.parse(await readFile(path, "utf8"));
    const missing = fields.filter(
        (field) => typeof config[field] !== "string" || !config[field].trim(),
    );
    if (missing.length)
        throw new Error(`Missing configuration: ${missing.join(", ")}`);
    await run(config);
} catch (error) {
    console.error(error.message);
    process.exitCode = 1;
}
