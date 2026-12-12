import { readFile, writeFile } from 'node:fs/promises';

const model = new URL(process.env.BENTO_FIXTURE_MODEL_URL);
const base = await readFile('/opt/bento/fixture-base.patch.yml', 'utf8');
await writeFile('/opt/bento/pdf-import.patch.yml',
    base + `\n- id: llm-deepseek\n  config:\n    baseURL: ${JSON.stringify(model.href)}\n`);
await import('/opt/bento/start.mjs');
