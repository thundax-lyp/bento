import assert from 'node:assert/strict';

const fixtures = {
    'a-retention': {
        name: 'bento-a-ben1005', domain: 'bento-a-ben1005.test', port: 18209,
        subnet: '198.19.253', sandboxNode: 'a-sandbox',
        managedMedia: true, sourceLoss: false, externalMount: true,
    },
    b: {
        name: 'bento-b-test', domain: 'bento-b.test', port: 18187,
        subnet: '198.19.248', sandboxNode: 'b-sandbox',
        managedMedia: false, sourceLoss: false,
    },
    c: {
        name: 'bento-c-test', domain: 'bento-c.test', port: 18188,
        subnet: '198.19.249', sandboxNode: 'c-sandbox',
        managedMedia: true, sourceLoss: false,
    },
    'c-loss': {
        name: 'bento-c-p08-test', domain: 'bento-c-p08.test', port: 18208,
        subnet: '198.19.252', sandboxNode: 'c-p08-sandbox',
        managedMedia: true, sourceLoss: true,
    },
    'b-loss': {
        name: 'bento-b-p08-test', domain: 'bento-b-p08.test', port: 18207,
        subnet: '198.19.251', sandboxNode: 'b-p08-sandbox',
        managedMedia: true, sourceLoss: true,
    },
};

export function recoveryFixture(name = process.env.BENTO_RECOVERY_FIXTURE ?? 'b') {
    assert(Object.hasOwn(fixtures, name), 'Unknown recovery fixture');
    return Object.freeze(fixtures[name]);
}

export function recoveryDockerContext(fixture, context = process.env.BENTO_RECOVERY_DOCKER_CONTEXT ?? 'desktop-linux') {
    assert(context === 'desktop-linux' || (fixture.externalMount && ['default', fixture.name + '-lima'].includes(context)) ||
        (fixture.sourceLoss && context === fixture.name.replace(/-test$/, '-lima')),
        'Unexpected Docker context for recovery fixture');
    return context;
}
