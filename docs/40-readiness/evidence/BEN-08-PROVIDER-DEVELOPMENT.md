# BEN-08 外部 Provider 开发环境探测

2026-12-12 在 Worker C 的 Bento checkout 执行，起始提交为 `f2b190079a7d4e78545b4ef1e538f84ecf27a1e8`。范围为 BEN-08-01、BEN-08-02 和 BEN-08-03 的开发验证。后端探测使用本任务创建的合成数据和独立资源。三项开发验收均未完成，BEN-P04 仍按独立生产准入判定。

## BEN-08-01

在开发工具目录 `/Volumes/storage/workspace/bento-worker-stacks/providers` 运行 `node e2b-embed/local.mjs smoke c`。E2B Embed API v0.32.0、E2B SDK 2.67.1。创建沙盒、写入合成文件、运行命令读回和销毁均通过。SDK 指向私有的本机 Embed 实例。

使用同一 SDK 配置执行 `Volume.list` 和 `Volume.create`。`Volume.list` 返回空列表。`Volume.create` 返回 `501: volumes content token signing is not supported by this deployment`，复查没有留下本次探测的卷。当前部署将 `VOLUME_TOKEN_ENABLED` 设为 false。E2B 的发布说明列明 Embed 的支持范围。继续原生卷验证需要提供支持 Volume 的独立 E2B 项目，也可另行验证能够满足原卷身份和写入隔离契约的独立存储方案。 [E2B Embed 发布说明](https://e2b.dev/resources/introducing-e2b-embed)

从工具目录下的 `e2b/` 执行以下探测。凭据只在子进程和 SDK 客户端内使用，探测卷在创建成功时删除。

```sh
node --input-type=module <<'JS'
import { execFileSync } from 'node:child_process';
import { parseEnv } from 'node:util';
import { Volume } from './node_modules/e2b/dist/index.mjs';

const config = parseEnv(execFileSync('limactl', [
    'shell', '--workdir', '/srv/e2b-embed', 'e2b-embed',
    'docker', 'compose', 'exec', '-T', 'ready', 'cat', '/run/e2b/sdk.env',
], { encoding: 'utf8' }));
const options = { apiKey: config.E2B_API_KEY, apiUrl: 'http://127.0.0.1:3000' };
const name = 'ben08-c-' + Date.now();
try {
    const volume = await Volume.create(name, options);
    console.log('Volume.create succeeded');
    await Volume.destroy(volume.volumeId, options);
} catch (error) {
    const message = String(error.message);
    console.log(message.includes('501') ? 'Volume API returned 501' : error.name);
    const remaining = (await Volume.list(options)).filter((volume) => volume.name === name);
    console.log('Probe volume records:', remaining.length);
    process.exitCode = 1;
}
JS
```

OpenShell Gateway 0.1.6 的 `http://127.0.0.1:18227/readyz` 返回 healthy。使用同一工具目录的 `bin/openshell` 复跑：

```sh
lane=c08-$(date +%s)
os() { bin/openshell --gateway-endpoint http://127.0.0.1:18226 "$@"; }
trap 'os sandbox delete "$lane" >/dev/null 2>&1' EXIT
os sandbox create --name "$lane" --from ubuntu:24.04 --no-auto-providers --detach -- sleep 300 &&
os sandbox exec "$lane" -- sh -c 'mkdir -p /sandbox/.dsh && echo workspace-probe >/sandbox/ben08-probe && echo dsh-probe >/sandbox/.dsh/ben08-probe' &&
os sandbox stop "$lane" &&
os sandbox start "$lane" &&
os sandbox exec "$lane" -- sh -c 'cat /sandbox/ben08-probe /sandbox/.dsh/ben08-probe'
```

命令依次读回 `workspace-probe` 和 `dsh-probe`，探测沙盒已删除。此路径复用了 OpenShell 沙盒名称，仍需在 Bento 正常入口验证计算实例更换、实际 DSH 启动、持久数据读取和经授权的应用连接。

## BEN-08-02

Bento 工作区摘要返回 Provider 声明的停止与释放能力。门户显示不支持的操作，服务端在确认成员归属后、写入操作记录之前拒绝请求。用临时 PostgreSQL 17 运行正常 HTTP 路由的回归测试，环境变量 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向隔离库。

```sh
go -C apps/bento-server test ./internal/workspace -run '^TestCloseWorkspaceOperations$' -count=1
```

测试通过。对自己的 Workspace，未声明支持的停止返回 `409 provider_operation_unsupported`。另一成员请求返回 `404`。关停状态、操作记录和连接关闭回调均未变化。测试使用仅声明释放能力的替身，真实后端和浏览器的联合验证仍待执行。

## BEN-08-03

需要在正常 Bento 入口注入 E2B 应用连接和 OpenShell Gateway 或隧道中断，验证未知结果、重试去重、原绑定重连、重新授权和跨账号隔离。当前证据限于后端基础操作和能力拒绝测试。
