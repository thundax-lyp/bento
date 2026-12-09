import { readFileSync } from "node:fs";

const types = [
    "Feat",
    "Fix",
    "Docs",
    "Test",
    "Refactor",
    "Build",
    "Chore",
    "Revert",
    "CI",
];
const example = "Fix(apps/bento-server): 修正 Workspace 就绪检查";

function fail(message) {
    console.error(`::error::${message} Edit the PR title. Example: ${example}`);
    process.exit(1);
}

let title;
try {
    const event = JSON.parse(
        readFileSync(process.env.GITHUB_EVENT_PATH, "utf8"),
    );
    title = event.pull_request?.title;
} catch {
    fail("Could not read the pull request event JSON.");
}

const match =
    typeof title === "string" &&
    title === title.trim() &&
    /^([A-Za-z]+)\(([a-z][a-z0-9-]*\/[a-z][a-z0-9-]*)\): \S[^\r\n\u2028\u2029]*$/u.exec(
        title,
    );
if (!match) {
    fail(
        "Use Type(scope/module): description with one space after the colon and a non-empty description.",
    );
}
const [, type, scopeModule] = match;
if (!types.includes(type)) {
    fail(`Use a case-sensitive Type from this list: ${types.join(", ")}.`);
}

const rules = readFileSync(
    new URL("../../docs/00-governance/COMMIT-RULES.md", import.meta.url),
    "utf8",
);
const registry = rules
    .split(/^## /m)
    .find((section) => /^Scope 登记\r?\n/.test(section));
const scopes = [
    ...(registry ?? "").matchAll(
        /^\|[ \t]+`([a-z][a-z0-9-]*)`[ \t]+\|[ \t]+`([a-z][a-z0-9-]*)`[ \t]+\|/gm,
    ),
].map(([, scope, module]) => `${scope}/${module}`);
if (scopes.length === 0) {
    console.error(
        "::error::Could not read the Scope registry in docs/00-governance/COMMIT-RULES.md.",
    );
    process.exit(1);
}
if (!scopes.includes(scopeModule)) {
    fail(`Use a registered scope/module: ${scopes.join(", ")}.`);
}
console.log("Bento PR title matches the repository rules.");
