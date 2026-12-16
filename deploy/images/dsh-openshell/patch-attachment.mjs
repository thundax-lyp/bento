// OpenShell retains the sandbox and its /workspace across process replacement.
// The image creates /workspace before DSH starts. Sync that directory for the
// .dsh entry, without attempting to open the inaccessible filesystem root.
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";

const file = "/usr/local/lib/node_modules/@deepseek-ai/dsh/node_modules/@deepseek-ai/dsh-attachment-local/lib/index.js";
const source = readFileSync(file, "utf8");
const original = "await ensureDurableDirectory(home, parse(home).root);";
if (
    createHash("sha256").update(source).digest("hex") !==
        "ff717f87226b59d6224aff67796b43d5fd72b98d0e74fa91a952affaf3285f9d" ||
    source.split(original).length !== 2
) {
    throw new Error("Review OpenShell attachment boundary for this DSH build");
}
writeFileSync(file, source.replace(original,
    'await ensureDurableDirectory(home, home === "/workspace/.dsh" ? "/workspace" : parse(home).root);',
));
