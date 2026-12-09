import { mkdirSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";

mkdirSync("/run/bento", { recursive: true, mode: 0o700 });
writeFileSync("/run/bento/launch-token", "provider-fixture-only", {
    mode: 0o600,
});

const web = createServer((_request, response) => {
    response.end("kubernetes test application");
});
web.listen(Number(process.env.BENTO_DSH_PORT), process.env.BENTO_DSH_HOST);
process.on("SIGTERM", () => web.close());
