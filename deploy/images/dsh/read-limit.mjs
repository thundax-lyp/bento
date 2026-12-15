// DSH 0.2.2-rc.5 uses the same full-file read for the file menu and session RPC.
export function workspaceReadPatch(raw) {
    const bytes = Number(raw)
    if (!/^[1-9][0-9]*$/.test(raw) || !Number.isSafeInteger(bytes) ||
        bytes >= Number.MAX_SAFE_INTEGER || bytes <= 32 * 1024 ** 2) return ''
    return `\n- id: workspace-files\n  config:\n    maxFileBytes: ${bytes}\n`
}
