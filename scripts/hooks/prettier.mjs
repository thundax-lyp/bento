import { readFile, realpath, writeFile } from "node:fs/promises";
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

if (input.tool_name === "apply_patch" && typeof patch === "string") {
    const changes = patch.matchAll(
        /^\*\*\* (?:Add File|Update File|Move to): (.+)$/gm,
    );
    const files = new Set();
    for (const [, name] of changes) {
        const path = resolve(input.cwd ?? root, name.trimEnd());
        const localName = relative(root, path);
        if (isAbsolute(localName) || localName.startsWith(`..${sep}`)) continue;
        if (!/\.(md|ya?ml|json)$/i.test(localName)) continue;
        if (
            localName.includes(sep) &&
            !/^(docs|\.agents|\.codex|\.github)[/\\]/.test(localName)
        )
            continue;
        const resolved = await realpath(path).catch((error) => {
            if (error.code === "ENOENT") return null;
            throw error;
        });
        if (resolved === path) files.add(path);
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
                if (formatted !== original)
                    await writeFile(filepath, formatted);
            }
        }
    }
}
