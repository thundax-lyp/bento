import { execFile } from 'node:child_process';
import { promisify } from 'node:util';

const exec = promisify(execFile);

async function verify() {
    const [platformKubeconfig, platformContext, platformPod, sandboxNamespace] = process.argv.slice(2);
    if (!platformKubeconfig || !platformContext || !platformPod || !sandboxNamespace) {
        throw new Error('Usage: ben-06-01-management.mjs <platform-kubeconfig> <platform-context> <platform-pod> <sandbox-namespace>');
    }
    const platform = ['--kubeconfig', platformKubeconfig, '--context', platformContext,
        '--namespace', 'bento-platform', '--request-timeout=15s'];
    const inServer = async (...command) => {
        try {
            return (await exec('kubectl', [...platform, 'exec', platformPod, '-c', 'server', '--', ...command],
                { timeout: 20_000, maxBuffer: 64 * 1024 })).stdout.trim();
        } catch {
            return null;
        }
    };
    const kubeconfig = await inServer('printenv', 'BENTO_KUBECONFIG');
    const context = await inServer('printenv', 'BENTO_KUBE_CONTEXT');
    if (kubeconfig !== '/var/run/bento/provider/kubeconfig' || !context ||
        await inServer('printenv', 'BENTO_KUBE_NAMESPACE') !== sandboxNamespace) {
        throw new Error('Server Pod Provider configuration does not match the expected mount and namespace');
    }
    const provider = ['kubectl', '--kubeconfig=' + kubeconfig, '--context=' + context, '--request-timeout=8s'];
    const tls = await inServer(...provider, 'config', 'view', '--minify', '-o',
        'jsonpath={.clusters[0].cluster.server}{" "}{.clusters[0].cluster.insecure-skip-tls-verify}');
    if (!tls || !tls.startsWith('https://') || tls.endsWith(' true')) {
        throw new Error('Provider must use HTTPS with server certificate verification enabled');
    }

    const identity = await inServer(...provider, 'auth', 'whoami', '-o', 'jsonpath={.status.userInfo.username}');
    if (identity !== 'system:serviceaccount:' + sandboxNamespace + ':bento-provider') {
        throw new Error('TLS API request did not authenticate as the expected sandbox Provider');
    }
    const access = [...provider, '--namespace=' + sandboxNamespace, 'auth', 'can-i'];
    if (await inServer(...access, 'create', 'sandboxes.agents.x-k8s.io') !== 'yes') {
        throw new Error('Provider cannot create Sandbox resources in the expected namespace');
    }

    process.stdout.write('PASS sandbox HTTPS identity and Sandbox create permission from the Bento Server Pod\n');
}

try {
    await verify();
} catch (error) {
    // Child process errors can include Kubernetes endpoints and command arguments.
    process.stderr.write((error.message || 'Management verification failed') + '\n');
    process.exitCode = 1;
}
