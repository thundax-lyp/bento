import { spawn } from 'node:child_process'
import { mkdir, rename, rm, writeFile } from 'node:fs/promises'
import { createInterface } from 'node:readline'

const dir = process.env.BENTO_DSH_RUN_DIR ?? '/run/bento'
const tokenFile = dir + '/launch-token'
await mkdir(dir, { recursive: true, mode: 0o700 })
await rm(tokenFile, { force: true })

const child = spawn('dsh', [
    'web', '--no-open', '--host', process.env.BENTO_DSH_HOST,
    '--port', process.env.BENTO_DSH_PORT, '--trusted-host', process.env.BENTO_DSH_AUTHORITY,
], { stdio: ['ignore', 'pipe', 'ignore'] })
child.on('error', () => process.exit(1))
for (const signal of ['SIGTERM', 'SIGINT']) {
    process.on(signal, () => child.kill(signal))
}
child.on('exit', (code) => process.exit(code ?? 1))

for await (const line of createInterface({ input: child.stdout })) {
    const token = /^dsh web: https?:\/\/\S+\/\?token=([\w-]+)$/.exec(line)?.[1]
    if (token) {
        await writeFile(tokenFile + '.tmp', token, { mode: 0o600 })
        await rename(tokenFile + '.tmp', tokenFile)
    }
}
