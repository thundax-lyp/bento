import { fixtureName } from "./fixtures/name.mjs";
// 一次性 ext4 镜像。只测宿主分配，不能用于生产存储回执。
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { realpathSync, statSync } from 'node:fs'
import { resolve } from 'node:path'

const mount = '/var/lib/csi-hostpath-data'
const image = '/tmp/test.ext4'
const bin = '/tmp/runtime'
const run = (cmd, ...args) => execFileSync(cmd, args, { encoding: 'utf8', env: { ...process.env, LC_ALL: 'C' } }).trim()

// Observe only the image file bound into this disposable node.
export function capacityProbe(containerId) {
    assert.match(containerId, /^[a-f0-9]{64}$/)
    const node = fixtureName('ben1001-capacity')
    const host = resolve('test.ext4')
    const disk = statSync(host)
    assert(realpathSync(host) === host && disk.isFile() && disk.nlink === 1 && disk.size === 4 * 1024 ** 3)
    const info = JSON.parse(run('docker', 'inspect', '--format', '{{json .Mounts}}', containerId))
    assert.equal(run('docker', 'inspect', '--format', '{{.Name}}', containerId), '/' + node)
    assert(info.some(m => m.Type === 'bind' && m.Source === host && m.Destination === image && m.RW))
    const exec = (...args) => run('docker', 'exec', containerId, ...args)
    function tool(name, ...args) {
        return exec(bin + '/ld-linux-x86-64.so.2', '--library-path', bin, bin + '/' + name, ...args)
    }
    function check() {
        const lines = exec('cat', '/proc/self/mountinfo').split('\n').filter(line => line.split(' ')[4] === mount)
        assert.equal(lines.length, 1)
        assert(lines[0].includes(' - fuse.ext4 ' + image + ' '))
        assert.equal(tool('stat', '-c', '%d:%i', image), disk.dev + ':' + disk.ino)
        const current = statSync(host)
        assert(current.dev === disk.dev && current.ino === disk.ino && current.size === disk.size)
    }
    function sample() {
        check()
        tool('sync', '-f', mount)
        tool('sync', image)
        const file = statSync(host)
        const ranges = []
        const report = run('filefrag', '-v', '-b4096', host)
        for (const line of report.split('\n')) {
            const match = line.match(/^\s*\d+:\s*(\d+)\.\.\s*(\d+):\s*(\d+)\.\.\s*(\d+):\s*(\d+):/)
            if (!match) {
                assert(!/^\s*\d+:/.test(line), 'Unrecognized FIEMAP extent')
                continue
            }
            const [, start, end, physical, last, count] = match.map(Number)
            assert.equal(end - start + 1, count)
            assert.equal(last - physical + 1, count)
            assert(!/delalloc|unknown_loc|shared/.test(line))
            ranges.push({ start, end, physical })
        }
        assert(ranges.length > 0)
        return { bytes: file.blocks * 512, ranges }
    }
    return { sample }
}

// HostPath atomically replaces state.json. A freed directory block can become
// the new state block, in which case its previous state block must be released.
export function verifyRelease(before, trimmed, replay, blocks, expected, stateBefore = [], stateAfter = []) {
    const allocated = (sample, block) => sample.ranges.some(r => r.start <= block && block <= r.end)
    const original = [...blocks, ...stateBefore]
    assert.equal(stateBefore.length, stateAfter.length)
    assert.equal(new Set(stateAfter).size, stateAfter.length)
    assert(blocks.length > 0 && original.every(b => Number.isSafeInteger(b) && b >= 0 && b < 1048576))
    assert.equal(new Set(original).size, original.length)
    assert.equal(blocks.length * 4096, expected)
    for (const block of stateAfter) assert(original.includes(block) && allocated(trimmed, block))
    const released = original.filter(b => !stateAfter.includes(b))
    assert.equal(released.length, blocks.length)
    for (const block of released) {
        assert(allocated(before, block))
        assert(!allocated(trimmed, block) && !allocated(replay, block))
    }
    assert.equal(before.bytes - trimmed.bytes, expected)
    assert.deepEqual(replay, trimmed)
    return released.length
}
