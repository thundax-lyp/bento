// Render a candidate from the BF6 P06 Nginx configuration on stdin.
// The upload location already contains the environment proxy and auth headers.
// Keep the inherited request size limit on reads and never spill responses to disk.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const base = readFileSync(0, "utf8");
const upload = " location = /api/session/uploadFileBinary {";
const read = " location = /api/workspaceFiles/readBytes {";
assert.equal(base.split(upload).length, 2, "expected one BF6 upload route");
assert.ok(
    !base.includes("/api/workspaceFiles/readBytes"),
    "read route already present",
);
const start = base.indexOf(upload);
const end = base.indexOf(" location / {", start);
assert.ok(end > start, "missing BF6 fallback");
const block = base.slice(start, end);
assert.match(block, /\n \}\n$/);
assert.equal(block.split("location ").length, 2, "unexpected adjacent route");
for (const directive of [
    "client_max_body_size 0;",
    "proxy_buffering off;",
    "proxy_next_upstream off;",
    "proxy_request_buffering off;",
    "proxy_pass http://$dest;",
]) {
    assert.equal(
        block.split(directive).length,
        2,
        "unexpected BF6 proxy configuration",
    );
}
const paced = block
    .replace(upload, read)
    .replace(
        "client_max_body_size 0;",
        [
            "proxy_limit_rate 2m;",
            "proxy_max_temp_file_size 0;",
            "proxy_ignore_headers X-Accel-Buffering;",
        ].join("\n "),
    )
    .replace("proxy_buffering off;", "proxy_buffering on;")
    .replace(" access_log off;\n", "")
    .replace(
        " proxy_next_upstream off;",
        " access_log off;\n proxy_next_upstream off;",
    );
process.stdout.write(base.slice(0, end) + paced + base.slice(end));
