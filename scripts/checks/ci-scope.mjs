import { execFileSync } from "node:child_process";
import { appendFileSync, readFileSync } from "node:fs";

function changedPaths() {
    const event = JSON.parse(
        readFileSync(process.env.GITHUB_EVENT_PATH, "utf8"),
    );
    // On pull_request, HEAD is GitHub's test merge commit. Compare it with
    // the event's base, so existing target-branch changes do not count.
    const base = event.pull_request?.base.sha ?? event.before;
    if (!/^[a-f0-9]{40}$/.test(base) || /^0+$/.test(base)) return null;

    try {
        return execFileSync(
            "git",
            ["diff", "--no-renames", "--name-only", "-z", base, "HEAD", "--"],
            { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] },
        )
            .split("\0")
            .filter(Boolean);
    } catch {
        return null;
    }
}

let go = false;
let format = false;
const paths = changedPaths();
for (const path of paths ?? []) {
    if (
        /^docs\/.+\.(md|ya?ml|json)$/.test(path) ||
        /^\.agents\/skills\/.+\.md$/.test(path) ||
        ["AGENTS.md", "README.md", ".github/pull_request_template.md"].includes(
            path,
        )
    ) {
        format = true;
    } else if (path.startsWith("apps/bento-server/")) {
        go = true;
    } else {
        // Shared tooling and unknown paths can affect both checks.
        go = format = true;
    }
}
if (!paths?.length) go = format = true;
appendFileSync(process.env.GITHUB_OUTPUT, `go=${go}\nformat=${format}\n`);
console.log(`Bento CI checks: Go=${go}, format=${format}`);
