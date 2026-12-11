import { once } from "node:events";
import { createServer } from "node:http";
import { connect } from "node:net";

export async function workspaceFixtureProxy(portal) {
    // Send only synthetic Workspace hosts to the local Bento TLS listener.
    const proxy = createServer();
    const sockets = new Set();
    proxy.on("connection", socket => {
        sockets.add(socket);
        socket.on("close", () => sockets.delete(socket));
    });
    proxy.on("connect", (request, client, head) => {
        if (!/^[a-f0-9-]+\.env\.test:443$/.test(request.url)) {
            client.destroy();
            return;
        }
        const target = connect(Number(new URL(portal).port), "127.0.0.1", () => {
            client.write("HTTP/1.1 200 Connection Established\r\n\r\n");
            if (head.length) target.write(head);
            client.pipe(target).pipe(client);
        });
        target.on("error", () => client.destroy());
        client.on("error", () => target.destroy());
        client.on("close", () => target.destroy());
    });
    proxy.listen(0, "127.0.0.1");
    await once(proxy, "listening");
    return {
        settings: { server: `http://127.0.0.1:${proxy.address().port}`, bypass: "127.0.0.1" },
        close() {
            proxy.close();
            for (const socket of sockets) socket.destroy();
        },
    };
}
