import assert from 'node:assert/strict'
import test from 'node:test'
import { workspaceReadPatch } from './read-limit.mjs'

test('preserve native 32 MiB reads for default and small import profiles', () => {
    for (const raw of [undefined, '', '262144', '8388608', '33554432'])
        assert.equal(workspaceReadPatch(raw), '')
})

test('full-file reads cover the configured PDF size above the native cap', () => {
    for (const bytes of [33554433, 104857600])
        assert.equal(workspaceReadPatch(String(bytes)), `\n- id: workspace-files\n  config:\n    maxFileBytes: ${bytes}\n`)
})

test('invalid byte counts never enter the generated DSH patch', () => {
    for (const raw of ['104857600\n- id: invalid', '1e8', '0104857600', '9007199254740991', 'Infinity'])
        assert.equal(workspaceReadPatch(raw), '')
})
