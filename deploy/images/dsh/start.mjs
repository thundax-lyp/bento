import { spawn } from 'node:child_process'
import { mkdir, readFile, readlink, rename, rm, symlink, writeFile } from 'node:fs/promises'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'

import { workspaceReadPatch } from './read-limit.mjs'

const dir = process.env.BENTO_DSH_RUN_DIR ?? '/run/bento'
const tokenFile = dir + '/launch-token'
await mkdir(dir, { recursive: true, mode: 0o700 })
await rm(tokenFile, { force: true })

const moduleDir = join(process.env.DSH_HOME ?? join(homedir(), '.dsh'), 'profiles/web/node_modules')
const packageLink = join(moduleDir, 'bento-workspace-pdf')
const packaged = '/opt/bento/node_modules/bento-workspace-pdf'
await mkdir(moduleDir, { recursive: true })
try {
    await symlink(packaged, packageLink)
} catch (error) {
    if (error.code !== 'EEXIST' || await readlink(packageLink) !== packaged) throw error
}

let patch = '/opt/bento/pdf-import.patch.yml'
const readPatch = workspaceReadPatch(process.env.BENTO_PDF_MAX_BYTES)
if (readPatch) {
    const base = await readFile(patch, 'utf8')
    patch = join(dir, 'workspace.patch.yml')
    await writeFile(patch, base + readPatch, { mode: 0o600 })
}

const child = spawn('dsh', [
    'web', '--patch', patch, '--no-open', '--host', process.env.BENTO_DSH_HOST,
    '--port', process.env.BENTO_DSH_PORT, '--trusted-host', process.env.BENTO_DSH_AUTHORITY,
], { stdio: ['ignore', 'pipe', 'pipe'] })
child.on('error', () => process.exit(1))
for (const signal of ['SIGTERM', 'SIGINT']) {
    process.on(signal, () => child.kill(signal))
}
child.on('exit', (code) => process.exit(code ?? 1))

let written = false
await Promise.all([child.stdout, child.stderr].map(async (input) => {
    for await (const line of createInterface({ input })) {
        const token = /^dsh web: https?:\/\/\S+\/\?token=([\w-]+)$/.exec(line)?.[1]
        if (token && !written) {
            written = true
            await writeFile(tokenFile + '.tmp', token, { mode: 0o600 })
            await rename(tokenFile + '.tmp', tokenFile)
        }
    }
}))
