import { fixtureName } from "./fixtures/name.mjs";
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';

const [configPath, mode, ...args] = process.argv.slice(2);
const config = JSON.parse(readFileSync(configPath, 'utf8'));
const namespace = 'bento-sandbox';
const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;
const id = (value, prefix = '') => value?.startsWith(prefix) && uuid.test(value.slice(prefix.length));
const prefix = fixtureName("ben0905") + "-";
assert(config.sandbox.startsWith(prefix) && /^[a-z0-9-]+$/.test(config.sandbox.slice(prefix.length)) && id(config.clusterUID));
const run = (program, arguments_, options) => execFileSync(program, arguments_, {
    encoding: 'utf8', timeout: 12_000, maxBuffer: 2 ** 20, ...options,
});
const kube = (...arguments_) => run('docker', ['exec', '-i', config.sandbox, 'kubectl', ...arguments_]);
const get = (...arguments_) => JSON.parse(kube('get', ...arguments_, '-o', 'json'));
assert.equal(get('namespace', 'kube-system').metadata.uid, config.clusterUID);
const claimName = workspace => 'workspace-' + createHash('sha256').update(workspace).digest('hex').slice(0, 32);

function query(sql) {
    assert(process.env[config.databaseEnv], 'Missing read-only audit database');
    return JSON.parse(run('psql', ['-XAtw', '-d', process.env[config.databaseEnv], '-v', 'ON_ERROR_STOP=1', '-c', sql], {
        env: { ...process.env, PGOPTIONS: '-c default_transaction_read_only=on' },
    }));
}

function reopen([workspace, exit, key]) {
    assert([workspace, exit, key].every(value => id(value)));
    return query(`SELECT json_build_object(
      'exits', (SELECT count(*) FROM workspace_member_exit WHERE workspace_id = '${workspace}'),
      'reopens', (SELECT count(*) FROM workspace_reopen_operation WHERE workspace_id = '${workspace}'),
      'matched', EXISTS (SELECT 1 FROM workspace_reopen_operation r JOIN workspace_member_exit e
         USING (workspace_id, close_operation_id) WHERE e.operation_id = '${exit}' AND r.idempotency_key = '${key}'
         AND r.status = 'succeeded' AND e.resumed_at IS NOT NULL))`);
}

function replacement([original, current, exit, destruction]) {
    assert([original, current, exit, destruction].every(value => id(value)));
    return query(`SELECT json_build_object(
      'originalKey', old.allocation_key, 'currentKey', fresh.allocation_key,
      'exits', (SELECT count(*) FROM workspace_member_exit WHERE workspace_id = old.workspace_id
                 HAVING count(*) FILTER (WHERE operation_id = '${exit}') = 1),
      'destructions', (SELECT count(*) FROM workspace_destruction_operation WHERE workspace_id = old.workspace_id
                        HAVING count(*) FILTER (WHERE operation_id = '${destruction}' AND online_deleted_at IS NOT NULL) = 1))
      FROM default_workspace old JOIN default_workspace fresh USING (member_id)
      WHERE old.workspace_id = '${original}' AND fresh.workspace_id = '${current}'`);
}

function files([workspace, instance, pdf, marker, session, filename, sha256], old) {
    assert([workspace, instance].every(value => id(value)) && pdf?.endsWith('.pdf') &&
        id(pdf.slice(0, -4), 'bento-a03-') && id(marker, 'ben1001-') && id(session, 'session-') &&
        filename === marker + '.txt' && /^[a-f0-9]{64}$/.test(sha256));
    const claim = claimName(workspace);
    const pods = get('pods', '-n', namespace).items.filter(pod => pod.metadata.uid === instance &&
        !pod.metadata.deletionTimestamp && pod.spec.volumes.some(volume => volume.persistentVolumeClaim?.claimName === claim));
    assert.equal(pods.length, 1);
    const script = `
        set -eu
        pdf="/workspace/$1"
        h="/workspace/.dsh/sessions/--workspace--/$3/session.v4.jsonl.zstd"
        a="/workspace/.dsh/attachments/v1/files/$(printf '%s' "$5" | cut -c1-2)/$5/$4"
        c="/workspace/.dsh/profiles/web/cordis.patch.yml"
        if [ "$6" = old ]; then
            test -s "$pdf" && test -s "$h" && test -s "$a" && test -s "$c"
            test "$(sha256sum "$a" | cut -d' ' -f1)" = "$5"
            grep -Fq -- "$2" "$c"
        else
            for path in "$pdf" "$h" "$a"; do test ! -e "$path" && test ! -L "$path"; done
            if test -f "$c"; then
                if grep -Fq -- "$2" "$c"; then exit 1; fi
            fi
        fi
    `;
    kube('-n', namespace, 'exec', pods[0].metadata.name, '-c', 'dsh', '--', 'sh', '-ec', script, 'proof',
        pdf, marker, session, filename, sha256, old ? 'old' : 'new');
    return old ? { present: true } : { absent: true };
}

function authorize([workspace, pvcUID, pvUID, operation]) {
    assert([workspace, pvcUID, pvUID, operation].every(value => id(value)));
    assert.match(config.destructibleMember, /^ben-a03-shortalice$/);
    const claim = claimName(workspace);
    const pvc = get('pvc', claim, '-n', namespace);
    const pv = get('pv', pvc.spec.volumeName);
    assert.equal(pvc.metadata.uid, pvcUID);
    assert.equal(pv.metadata.uid, pvUID);
    assert.equal(pv.spec.claimRef.uid, pvcUID);
    assert.equal(pv.spec.claimRef.namespace, namespace);
    assert.equal(pv.spec.persistentVolumeReclaimPolicy, 'Delete');
    const scoped = query(`SELECT to_json(EXISTS (SELECT 1 FROM workspace_destruction_operation d
      JOIN default_workspace w USING (workspace_id)
      WHERE d.workspace_id = '${workspace}' AND d.operation_id = '${operation}'
        AND w.member_id = '${config.destructibleMember}' AND w.volume = '${pvcUID}/${pvUID}'
        AND d.online_deleted_at IS NULL))`);
    assert(scoped, 'The locked Workspace is outside the synthetic deletion scope');
    // The platform worker has a separate ServiceAccount and still submits UID and
    // resourceVersion preconditions. Grant its delete verb for only this claim.
    kube('-n', namespace, 'create', 'role', 'ben0905-one-claim',
        '--verb=delete', '--resource=persistentvolumeclaims', '--resource-name=' + claim);
    kube('-n', namespace, 'create', 'rolebinding', 'ben0905-one-claim',
        '--role=ben0905-one-claim', '--serviceaccount=' + namespace + ':bento-destruction-deleter');
    return { pvcUID, pvUID, operation };
}

const actions = {
    reopen, replacement, 'old-files': values => files(values, true),
    'new-files': values => files(values, false), authorize,
};
assert(Object.hasOwn(actions, mode), 'Unknown observation');
console.log(JSON.stringify(actions[mode](args)));
