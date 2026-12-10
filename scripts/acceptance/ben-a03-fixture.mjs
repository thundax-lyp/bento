import { once } from 'node:events';
import { createServer } from 'node:http';
import { connect } from 'node:net';

export async function fixtureBrowser(config, portal, idp, check) {
    const issuer = new URL(idp);
    const listener = new URL(portal);
    const suffix = config.environmentSuffix;
    check(config.isolated === true && config.localFixture === true &&
        issuer.hostname === '127.0.0.1' && listener.hostname === 'portal.bento-a03.test' && listener.port &&
        suffix === '.apps.bento-a03.test', 'Fixture routes must terminate on loopback');
    const proxy = createServer();
    const sockets = new Set();
    function track(socket) {
        sockets.add(socket);
        socket.once('close', () => sockets.delete(socket));
    }
    proxy.on('connection', track);
    proxy.on('connect', (request, client, head) => {
        const destination = request.url.slice(0, -4);
        const prefix = destination.slice(0, -suffix.length);
        const workspace = request.url.endsWith(':443') && destination.endsWith(suffix) && /^[a-z0-9-]+$/.test(prefix);
        if (request.url !== listener.host && !workspace) {
            client.destroy();
            return;
        }
        const target = connect(Number(listener.port), '127.0.0.1', () => {
            client.write('HTTP/1.1 200 Connection Established\r\n\r\n');
            if (head.length) target.write(head);
            client.pipe(target).pipe(client);
        });
        track(target);
        target.on('error', () => client.destroy());
        client.on('error', () => target.destroy());
        client.on('close', () => target.destroy());
    });
    proxy.listen(0, '127.0.0.1');
    await once(proxy, 'listening');
    return {
        close() {
            proxy.close();
            for (const socket of sockets) socket.destroy();
        },
        proxy: { server: `http://127.0.0.1:${proxy.address().port}`, bypass: '<-loopback>,127.0.0.1' },
    };
}
