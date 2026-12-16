import assert from 'node:assert/strict';
import { isIPv4 } from 'node:net';
import { fixtureName } from '../acceptance/fixtures/name.mjs';

const profiles = {
    planned: { managedMedia: false, sourceLoss: false },
    managed: { managedMedia: true, sourceLoss: false },
    retention: { managedMedia: true, sourceLoss: false, externalMount: true },
    'source-loss': { managedMedia: true, sourceLoss: true },
    'source-loss-replay': { managedMedia: true, sourceLoss: true },
};

export function recoveryFixture(profile = process.env.BENTO_RECOVERY_FIXTURE) {
    assert(Object.hasOwn(profiles, profile), 'Set BENTO_RECOVERY_FIXTURE to an isolated recovery profile');
    const name = fixtureName(profile);
    const port = Number(process.env.BENTO_RECOVERY_PORT);
    assert(Number.isInteger(port) && port > 0 && port <= 65535, 'Invalid BENTO_RECOVERY_PORT');
    const cidr = process.env.BENTO_RECOVERY_SUBNET ?? '';
    const subnet = cidr.slice(0, -5);
    assert(cidr.endsWith('.0/28') && isIPv4(subnet + '.0'), 'Set BENTO_RECOVERY_SUBNET to an isolated x.y.z.0/28');
    const domain = process.env.BENTO_RECOVERY_DOMAIN ?? name + '.test';
    assert.match(domain, /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+test$/);
    return Object.freeze({ ...profiles[profile], name, domain, port, subnet, sandboxNode: name + '-sandbox' });
}

export function recoveryDockerContext(fixture, context = process.env.BENTO_RECOVERY_DOCKER_CONTEXT) {
    assert.match(context, /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/, 'Set BENTO_RECOVERY_DOCKER_CONTEXT explicitly');
    const selected = process.env.DOCKER_CONTEXT;
    const expected = selected ?? (fixture?.externalMount ? 'default' : fixture && fixture.name + '-lima');
    assert.equal(context, expected, 'Unexpected Docker context for recovery fixture');
    return context;
}
