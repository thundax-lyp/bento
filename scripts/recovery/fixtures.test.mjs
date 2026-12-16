import assert from 'node:assert/strict';
import test from 'node:test';
import { fixtureName } from '../acceptance/fixtures/name.mjs';
import { recoveryDockerContext, recoveryFixture } from './fixtures.mjs';

test('fixture names match Go scenario names and reject invalid run IDs', () => {
    assert.equal(fixtureName('ben0509', 'run7'), 'bento-test-run7-ben0509');
    for (const id of ['', 'a/b', 'a b', 'A', 'x'.repeat(17)]) {
        assert.throws(() => fixtureName('ben0509', id), /BENTO_TEST_RUN_ID/);
    }
});

test('recovery configuration keeps the profiles isolated and rejects invalid targets', t => {
    const previous = process.env;
    process.env = { BENTO_TEST_RUN_ID: 'run7', BENTO_RECOVERY_PORT: '10443',
        BENTO_RECOVERY_SUBNET: '192.0.2.0/28', DOCKER_CONTEXT: 'isolated' };
    t.after(() => { process.env = previous; });
    const profiles = ['planned', 'managed', 'retention', 'source-loss', 'source-loss-replay'].map(name => recoveryFixture(name));
    assert.equal(new Set(profiles.map(f => f.name)).size, profiles.length);
    const [planned, managed, retention, loss, replay] = profiles;
    assert(!planned.managedMedia && managed.managedMedia && retention.externalMount && loss.sourceLoss && replay.sourceLoss);
    assert.equal(loss.port, 10443);
    assert.equal(loss.subnet, '192.0.2');
    assert.equal(loss.sandboxNode, 'bento-test-run7-source-loss-sandbox');
    assert.equal(recoveryDockerContext(loss, 'isolated'), 'isolated');
    assert.throws(() => recoveryDockerContext(loss, 'another-host'));
    assert.throws(() => recoveryDockerContext(loss));
    assert.throws(() => recoveryFixture('other'));
    for (const [key, value] of [['PORT', '65536'], ['SUBNET', '192.0.2.1/28'], ['DOMAIN', 'example.org']]) {
        const name = 'BENTO_RECOVERY_' + key;
        const saved = process.env[name];
        process.env[name] = value;
        assert.throws(() => recoveryFixture('planned'));
        if (saved === undefined) delete process.env[name];
        else process.env[name] = saved;
    }
});
