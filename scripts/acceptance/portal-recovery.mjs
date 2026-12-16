import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';

const { chromium } = await import(pathToFileURL(process.env.BENTO_TEST_PLAYWRIGHT_MODULE).href);
const html = await readFile(new URL('../../apps/bento-server/internal/web/portal.html', import.meta.url), 'utf8');
const browser = await chromium.launch({ executablePath: process.env.BENTO_TEST_CHROMIUM });
try {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    let state;
    await page.route('**/*', route => {
        const path = new URL(route.request().url()).pathname;
        if (path === '/') return route.fulfill({ contentType: 'text/html', body: html });
        if (path === '/api/v1/workspaces/default') return route.fulfill({ json: state });
        if (path === '/api/v1/workspaces/confirmation-cases') {
            return route.fulfill({ json: [{ workspaceId: 'example', kind: 'binding_check', closedAt: '2026-12-16T10:00:00Z' }] });
        }
        return route.abort();
    });
    for (const [environmentState, bindingRecovery, expected] of [
        ['ready', 'bound', /当前实例与原卷.*尚未核实/],
        ['ready', 'reopened', /替换实例.*进程未延续/],
        ['backend_unavailable', undefined, null],
    ]) {
        state = { workspaceId: 'example', workspaceState: 'available', environmentState, bindingRecovery,
            closeCapabilities: { stop: false, release: true } };
        await page.goto('https://portal.test/');
        const limits = page.locator('#close-limits');
        await limits.waitFor({ state: 'visible', timeout: 5000 });
        const text = await limits.innerText();
        if (expected) assert.match(text, expected);
        else {
            assert.equal(await page.locator('#status').innerText(), '环境后端暂不可用，请刷新状态后重试。');
            assert.equal(await page.locator('#open').isDisabled(), true);
        }
        assert.equal(text.includes('文件内容和会话尚未逐项验证'), environmentState === 'ready');
        if (!bindingRecovery) assert.doesNotMatch(text, /已确认当前实例|已在替换实例/);
    }
    await page.locator('summary').click();
    assert.match(await page.locator('#confirmations li').innerText({ timeout: 5000 }), /绑定复核.*已结束/);
    assert.deepEqual(errors, []);
    console.log('PASS portal recovery and binding reminder (Chromium, fixture responses)');
} finally {
    await browser.close();
}
