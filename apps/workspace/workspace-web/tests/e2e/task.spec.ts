import { expect, test } from '@playwright/test';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import type { Run } from '@workspace-web/api.ts';
import { randomUUID } from 'node:crypto';
import { register } from './task-test-fixtures.ts';

test('登录、导入文本、提交任务、关闭后找回并下载修改', async ({
    page,
    context,
    request,
    baseURL,
}) => {
    const guestPassword = randomUUID();
    const guest = await request.post('/api/register', {
        headers: { origin: new URL(baseURL!).origin },
        data: {
            account: 'guest',
            invite: 'demo-invite',
            password: guestPassword,
        },
    });
    expect(guest.status()).toBe(201);
    await page.goto('/');
    await expect(page).toHaveURL(/\/login/);
    const demoPassword = randomUUID();
    await register(page, 'demo', demoPassword);
    await page.getByLabel('账号').fill('demo');
    await page.getByLabel('密码', { exact: true }).fill(demoPassword);
    await page.getByRole('button', { name: '登录', exact: true }).click();

    const sidebar = page.getByRole('navigation', { name: '工作台导航' });
    await expect(sidebar).toBeVisible();
    await page.getByRole('button', { name: '收起导航' }).click();
    await expect(sidebar).toBeHidden();
    await expect(page).toHaveURL(baseURL + '/');
    await page.getByRole('button', { name: '展开导航' }).press('Enter');
    await expect(sidebar).toBeVisible();

    await page.getByRole('link', { name: 'Workspace', exact: true }).click();
    await page.getByLabel('项目名称').fill('产品手册');
    await page.getByLabel('项目文件').setInputFiles({
        name: 'README.md',
        mimeType: 'text/plain',
        buffer: Buffer.from('# 手册\n'),
    });
    await page.getByRole('button', { name: '导入项目' }).click();
    await page.getByRole('link', { name: '在对话中使用' }).click();
    await expect(
        page.getByLabel('执行项目').locator('option:checked'),
    ).toHaveText('产品手册');
    await page.getByLabel('任务要求').fill('请补充 README 安装说明。');
    type FirstDetail = Pick<Run, 'id' | 'projectId' | 'status'> & {
        url: string;
    };
    let resolveFirstDetail!: (detail: FirstDetail) => void;
    let rejectFirstDetail!: (reason: unknown) => void;
    const firstDetail = new Promise<FirstDetail>((resolve, reject) => {
        resolveFirstDetail = resolve;
        rejectFirstDetail = reject;
    });
    await page.route(
        /\/api\/projects\/[^/]+\/runs\/[^/?]+$/,
        async (route) => {
            try {
                const response = await route.fetch();
                expect(response.status()).toBe(200);
                const run: Run = await response.json();
                resolveFirstDetail({
                    id: run.id,
                    projectId: run.projectId,
                    status: run.status,
                    url: route.request().url(),
                });
            } catch (error) {
                rejectFirstDetail(error);
            } finally {
                await route.abort();
            }
        },
        { times: 1 },
    );
    const submission = page
        .waitForResponse(
            (response) =>
                response.request().method() === 'POST' &&
                /\/api\/projects\/[^/]+\/runs$/.test(response.url()),
        )
        .then(async (response) => ({
            status: response.status(),
            run: (await response.json()) as Run,
        }));
    await page.getByRole('button', { name: '发送任务' }).click();
    const active = await firstDetail;
    await page.close();

    expect(['queued', 'running']).toContain(active.status);
    const accepted = await submission;
    expect(accepted.status).toBe(202);
    expect(accepted.run.id).toBe(active.id);
    expect(accepted.run.projectId).toBe(active.projectId);
    const readState = async () => {
        expect(page.isClosed()).toBe(true);
        const response = await context.request.get(active.url);
        expect(response.status()).toBe(200);
        const run: Run = await response.json();
        expect(run.id).toBe(active.id);
        expect(run.projectId).toBe(active.projectId);
        return run.status;
    };
    expect(['queued', 'running']).toContain(await readState());
    await expect.poll(readState).toBe('succeeded');

    const reopened = await context.newPage();
    await reopened.goto('/');
    await reopened.getByRole('link', { name: '任务', exact: true }).click();
    await reopened.getByLabel('执行项目').selectOption(active.projectId);
    await reopened.getByRole('link', { name: /模拟 diff 已生成/ }).click();
    const url = new URL(
        '/runs/' +
            active.id +
            '?' +
            new URLSearchParams({ project: active.projectId }),
        baseURL,
    ).href;
    await expect(reopened).toHaveURL(url);
    await expect(
        reopened.getByText('请补充 README 安装说明。', { exact: true }),
    ).toBeVisible();
    await reopened.reload();
    await expect(reopened).toHaveURL(url);
    await expect(reopened.getByLabel('逐行变更')).toContainText(
        '+Bento 模拟任务已完成。',
    );
    const download = reopened.waitForEvent('download');
    await reopened.getByRole('link', { name: '下载 diff' }).click();
    const patch = await download;
    expect(patch.suggestedFilename()).toBe('bento.diff');
    const patchPath = await patch.path();
    expect(await readFile(patchPath, 'utf8')).toContain(
        '+Bento 模拟任务已完成。',
    );
    const scratch = await mkdtemp(join(tmpdir(), 'bento-patch-'));
    try {
        const original = join(scratch, 'README.md');
        await writeFile(original, '# 手册\n');
        execFileSync('git', ['apply', '--check', patchPath], { cwd: scratch });
        execFileSync('git', ['apply', patchPath], { cwd: scratch });
        expect(await readFile(original, 'utf8')).toBe(
            '# 手册\nBento 模拟任务已完成。\n',
        );
    } finally {
        await rm(scratch, { recursive: true, force: true });
    }

    await reopened.getByRole('button', { name: '退出登录' }).click();
    await reopened.goto(url);
    await expect(reopened).toHaveURL(/\/login\?next=/);
    await reopened.getByLabel('账号').fill('guest');
    await reopened.getByLabel('密码', { exact: true }).fill(guestPassword);
    await reopened.getByRole('button', { name: '登录', exact: true }).click();
    await expect(
        reopened.getByRole('heading', {
            name: '找不到这个页面或任务。',
            exact: true,
        }),
    ).toBeVisible();
    await expect(reopened.getByRole('link', { name: '下载 diff' })).toHaveCount(
        0,
    );
});

test('任务详情在可信核对结束后自动显示 diff', async ({ page }) => {
    const runPath = '/api/projects/review-project/runs/review-run';
    let status = 'needs_review';
    await page.route('**/api/session', (route) =>
        route.fulfill({ json: { account: 'reviewer-demo' } }),
    );
    await page.route('**/api/projects', (route) =>
        route.fulfill({
            json: {
                projects: [
                    { id: 'review-project', name: '手册', status: 'ready' },
                ],
            },
        }),
    );
    await page.route('**' + runPath, (route) =>
        route.fulfill({
            json: {
                id: 'review-run',
                projectId: 'review-project',
                status,
                updatedAt: '2026-11-10T00:00:00Z',
            },
        }),
    );
    await page.route('**' + runPath + '/diff', (route) =>
        route.fulfill({
            contentType: 'text/plain',
            body: '--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-待核对\n+已核对的修改\n',
        }),
    );

    await page.goto('/runs/review-run?project=review-project');
    await expect(
        page.getByText('手册 · 待核对', { exact: true }),
    ).toBeVisible();
    const download = page.getByRole('link', { name: '下载 diff' });
    await expect(download).toHaveCount(0);
    status = 'succeeded';
    await expect(page.getByLabel('逐行变更')).toContainText('+已核对的修改');
    await expect(download).toHaveAttribute(
        'href',
        runPath + '/diff?download=1',
    );
});

test('受邀注册后用密码登录，注销后该账号无法再登录', async ({ page }) => {
    const password = randomUUID();
    await page.goto('/register');
    await page.getByLabel('账号').fill('registration-demo');
    await page.getByLabel('邀请码').fill('demo-invite');
    await page.getByLabel('新密码').fill(password);
    await page.getByRole('button', { name: '注册', exact: true }).click();
    await expect(page).toHaveURL(/\/login$/);

    await page.getByLabel('账号').fill('registration-demo');
    await page.getByLabel('密码').fill(password);
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await page.getByRole('link', { name: '账号设置' }).click();
    await page.getByLabel('密码').fill(password);
    await page.getByRole('checkbox', { name: '我已了解注销后果' }).check();
    await page.getByRole('button', { name: '确认注销账号' }).click();
    await expect(page).toHaveURL(/\/login\?closed=1/);
    await expect(page.getByRole('status')).toContainText('账号已关闭');

    await page.getByLabel('账号').fill('registration-demo');
    await page.getByLabel('密码').fill(password);
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page).toHaveURL(/\/login\?closed=1/);
});

test('任务详情回读取消状态', async ({ page }) => {
    const root = '/api/projects/cancel-project/runs/';
    const states = { 'queued-run': 'queued', 'running-run': 'running' };
    const requests: string[] = [];
    await page.route('**/api/session', (route) =>
        route.fulfill({ json: { account: 'cancel-fixture' } }),
    );
    await page.route('**/api/projects', (route) =>
        route.fulfill({
            json: {
                projects: [
                    { id: 'cancel-project', name: '手册', status: 'ready' },
                ],
            },
        }),
    );
    for (const id of ['queued-run', 'running-run'] as const) {
        const detail = () => ({
            id,
            projectId: 'cancel-project',
            status: states[id],
            updatedAt: '2026-11-12T00:00:00Z',
        });
        await page.route('**' + root + id, (route) =>
            route.fulfill({ json: detail() }),
        );
        await page.route('**' + root + id + '/cancel', (route) => {
            expect(route.request().method()).toBe('POST');
            expect(route.request().postData()).toBeNull();
            expect(new URL(route.request().url()).pathname).toBe(
                root + id + '/cancel',
            );
            requests.push(id);
            states[id] = id === 'queued-run' ? 'cancelled' : 'cancelling';
            return route.fulfill({ json: detail() });
        });
    }

    await page.goto('/runs/queued-run?project=cancel-project');
    await page.getByRole('button', { name: '取消排队' }).click();
    await expect(
        page.getByText('手册 · 已取消', { exact: true }),
    ).toBeVisible();
    await page.reload();
    await expect(
        page.getByText('手册 · 已取消', { exact: true }),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: '取消排队' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: '下载 diff' })).toHaveCount(0);

    await page.goto('/runs/running-run?project=cancel-project');
    await page.getByRole('button', { name: '请求停止' }).click();
    await expect(
        page.getByText('手册 · 取消中', { exact: true }),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: '请求停止' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: '下载 diff' })).toHaveCount(0);
    states['running-run'] = 'needs_review';
    await expect(
        page.getByText('手册 · 待核对', { exact: true }),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: '请求停止' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: '下载 diff' })).toHaveCount(0);
    expect(requests).toEqual(['queued-run', 'running-run']);
});

test('任务列表找回原项目和 Run', async ({ page }) => {
    const paths: string[] = [];
    const writes: string[] = [];
    const createdAt = '2026-11-12T00:00:00Z';
    const first = { id: 'first', name: '第一项目', status: 'ready', createdAt };
    const second = {
        id: 'second',
        name: '第二项目',
        status: 'ready',
        createdAt,
    };
    const run = { projectId: second.id, sessionId: 'session', createdAt };
    const later = '2026-11-13T00:00:00Z';
    const records = [
        {
            ...run,
            id: 'task-z',
            status: 'failed',
            summary: 'Readme review',
            updatedAt: later,
        },
        {
            ...run,
            id: 'task-old',
            status: 'failed',
            summary: 'Readme setup',
            updatedAt: createdAt,
        },
        { ...run, id: 'task-a', status: 'succeeded', updatedAt: later },
    ];
    page.on('request', (request) => {
        if (request.method() === 'POST') writes.push(request.url());
    });
    await page.route('**/api/session', (route) =>
        route.fulfill({ json: { account: 'task-list' } }),
    );
    await page.route('**/api/projects', (route) =>
        route.fulfill({ json: { projects: [first, second] } }),
    );
    await page.route('**/api/projects/*/runs**', (route) => {
        const path = new URL(route.request().url()).pathname;
        paths.push(path);
        if (path.endsWith('/task-z'))
            return route.fulfill({ json: records[0] });
        return route.fulfill({
            json: { runs: path.includes('/second/') ? records : [] },
        });
    });
    await page.goto('/');
    await page.getByRole('link', { name: '任务', exact: true }).click();
    const tasks = page.getByRole('main').filter({
        has: page.getByRole('heading', { name: '任务', exact: true }),
    });
    await expect(page).toHaveURL(/\/runs$/);
    await expect(tasks).toBeVisible();
    await expect(tasks.getByText('这个项目还没有任务。')).toBeVisible();
    const project = tasks.getByLabel('执行项目');
    await project.selectOption(second.id);
    await expect(project).toHaveValue(second.id);
    const list = tasks.getByRole('list', { name: '任务列表' });
    await expect(list.getByRole('link')).toHaveText([
        /task-a/,
        /Readme review/,
        /Readme setup/,
    ]);
    await expect(
        list.getByRole('link', { name: /Readme setup/ }).locator('time'),
    ).toHaveAttribute('datetime', createdAt);
    await page.getByLabel('任务状态').selectOption('failed');
    await page.getByLabel('搜索任务').fill('  rEAdMe ReVIew  ');
    await expect(list.getByRole('link')).toHaveText([/Readme review/]);
    await page.getByLabel('搜索任务').fill('不存在');
    await expect(page.getByText('没有符合条件的任务。')).toBeVisible();
    await page.getByLabel('搜索任务').fill(' TASK-Z ');
    await expect(list.getByRole('link')).toHaveCount(1);
    expect(paths).toEqual([
        '/api/projects/first/runs',
        '/api/projects/second/runs',
    ]);
    await list.getByRole('link').click();
    await expect(page).toHaveURL(/\/runs\/task-z\?project=second$/);
    await expect(page.getByRole('heading', { name: '任务详情' })).toBeVisible();
    expect(paths.at(-1)).toBe('/api/projects/second/runs/task-z');
    expect(writes).toEqual([]);
});

test('任务列表找回可重读且空项目不发起 Run 请求', async ({ page }) => {
    let projects = false;
    let available = false;
    let reads = 0;
    await page.route('**/api/session', (route) =>
        route.fulfill({ json: { account: 'empty-list' } }),
    );
    await page.route('**/api/projects', (route) =>
        route.fulfill({
            json: {
                projects: projects
                    ? [
                          {
                              id: 'retry',
                              name: '项目',
                              status: 'ready',
                              createdAt: '2026-11-12T00:00:00Z',
                          },
                      ]
                    : [],
            },
        }),
    );
    await page.route('**/api/projects/*/runs', (route) => {
        reads++;
        return available
            ? route.fulfill({ json: { runs: [] } })
            : route.fulfill({ status: 503 });
    });
    await page.goto('/runs');
    await expect(page.getByText('还没有执行项目。')).toBeVisible();
    await expect(page.getByLabel('执行项目')).toBeDisabled();
    expect(reads).toBe(0);
    projects = true;
    await page.reload();
    const retry = page.getByRole('button', { name: '重新读取任务' });
    await expect(retry).toBeVisible();
    available = true;
    await retry.click();
    await expect(page.getByText('这个项目还没有任务。')).toBeVisible();
    await expect(retry).toHaveCount(0);
    await expect(page).toHaveURL(/\/runs$/);
});
