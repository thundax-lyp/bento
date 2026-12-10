import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { closeSync, mkdirSync, openSync, readFileSync, readdirSync, statfsSync, writeSync } from "node:fs";
import { networkInterfaces } from "node:os";
import { join } from "node:path";

const root = "/workspace";
const stages = () => readdirSync(root).filter(name => name.startsWith(".bento-pdf-"));

switch (process.argv[2]) {
    case "boot":
        process.env.BENTO_DSH_HOST = networkInterfaces().eth0.find(entry => entry.family === "IPv4").address;
        await import("/opt/bento/start.mjs");
        break;
    case "fill": {
        // The filler consumes real blocks in the same mount and is outside
        // the logical PDF quota. Leave room for staging, but not a 128 KiB PDF.
        mkdirSync(join(root, ".dsh"), { recursive: true });
        const { bavail, bsize } = statfsSync(root);
        const fd = openSync(join(root, ".dsh/fill"), "wx");
        try {
            const block = Buffer.alloc(bsize);
            for (let index = 0; index < bavail - 8; index++) {
                assert.equal(writeSync(fd, block), bsize);
            }
        } finally {
            closeSync(fd);
        }
        const after = statfsSync(root);
        assert.ok(after.bavail > 0 && after.bavail * after.bsize < 128 * 1024);
        break;
    }
    case "snapshot": {
        assert.deepEqual(stages(), []);
        const files = readdirSync(root).filter(name => name.endsWith(".pdf"));
        const hashes = files.map(name => {
            const bytes = readFileSync(join(root, name));
            return [name, createHash("sha256").update(bytes).digest("hex")];
        });
        console.log(JSON.stringify(Object.fromEntries(hashes)));
        break;
    }
    case "partial": {
        const names = stages();
        assert.equal(names.length, 1);
        const bytes = readFileSync(join(root, names[0], "upload"));
        assert.equal(bytes.toString(), "%PDF-1.");
        break;
    }
    default:
        throw new Error("Unknown BEN-05-03 volume operation");
}
