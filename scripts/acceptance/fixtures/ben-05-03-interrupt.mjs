import fs from "node:fs/promises";
import { syncBuiltinESMExports } from "node:module";

const open = fs.open;
fs.open = async (path, flags, ...args) => {
    const file = await open(path, flags, ...args);
    if (flags === "wx" && /^\/workspace\/\.bento-pdf-\w+\/upload$/.test(path)) {
        const write = file.writeFile.bind(file);
        file.writeFile = async bytes => {
            if (bytes.includes("BEN-05-03 interrupt") &&
                !(await fs.stat("/fixture/partial-write").catch(() => null))) {
                await write(bytes.subarray(0, 7));
                await file.sync();
                await fs.writeFile("/fixture/partial-write", "7\n");
                await new Promise(() => {});
            }
            await write(bytes);
        };
    }
    return file;
};
syncBuiltinESMExports();
