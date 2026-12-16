import { execFileSync } from "node:child_process";
import { readFile, realpath, stat, writeFile } from "node:fs/promises";
import { dirname, isAbsolute, relative, resolve, sep } from "node:path";
import { text } from "node:stream/consumers";
import { fileURLToPath } from "node:url";

const root = await realpath(
    resolve(dirname(fileURLToPath(import.meta.url)), "../.."),
);
const input = JSON.parse(await text(process.stdin));
const patch =
    typeof input.tool_input === "string"
        ? input.tool_input
        : (input.tool_input?.command ?? input.tool_input?.patch);

if (
    input.tool_name === "apply_patch" &&
    typeof patch === "string" &&
    input.tool_response?.success !== false
) {
    const changes = patch.matchAll(
        /^\*\*\* (?:Add File|Update File|Move to): (.+)$/gm,
    );
    const files = new Set();
    const goFiles = new Set();
    for (const [, name] of changes) {
        const path = resolve(input.cwd ?? root, name.trimEnd());
        const localName = relative(root, path);
        if (isAbsolute(localName) || localName.startsWith(`..${sep}`)) continue;
        const code = /\.(go|mjs|js|html)$/i.test(localName);
        if (!code && !/\.(md|ya?ml|json)$/i.test(localName)) continue;
        if (
            !code &&
            localName.includes(sep) &&
            !/^(docs|\.agents|\.codex|\.github)[/\\]/.test(localName)
        )
            continue;
        if (
            localName
                .split(sep)
                .some((part) =>
                    [".git", "node_modules", "vendor"].includes(part),
                )
        )
            continue;
        const resolved = await realpath(path).catch((error) => {
            if (error.code === "ENOENT") return null;
            throw error;
        });
        if (resolved !== path || !(await stat(path)).isFile()) continue;
        if (/\.go$/i.test(localName)) goFiles.add(path);
        else files.add(path);
    }

    // A partially edited file must not prevent formatting its siblings.
    const errors = [];
    if (goFiles.size > 0) {
        try {
            execFileSync("gofmt", ["-w", ...goFiles], { stdio: "inherit" });
        } catch (error) {
            errors.push(error);
        }
    }

    if (files.size > 0) {
        const prettier = await import("prettier").catch((error) => {
            if (error.code !== "ERR_MODULE_NOT_FOUND") throw error;
            console.log(
                JSON.stringify({
                    systemMessage:
                        "Run npm ci to enable the Bento Prettier hook.",
                }),
            );
            return null;
        });
        if (prettier) {
            for (const filepath of files) {
                try {
                    const info = await prettier.getFileInfo(filepath, {
                        ignorePath: resolve(root, ".prettierignore"),
                    });
                    if (info.ignored) continue;
                    const original = await readFile(filepath, "utf8");
                    const options = await prettier.resolveConfig(filepath);
                    const formatted = await prettier.format(original, {
                        ...options,
                        filepath,
                    });
                    if (
                        formatted !== original &&
                        (await readFile(filepath, "utf8")) === original
                    )
                        await writeFile(filepath, formatted);
                } catch (error) {
                    errors.push(
                        new Error(
                            `${relative(root, filepath)}: ${error.message}`,
                        ),
                    );
                }
            }
        }
    }
    if (errors.length) {
        console.error(errors.map((error) => error.message).join("\n"));
        process.exitCode = 1;
    }
}
