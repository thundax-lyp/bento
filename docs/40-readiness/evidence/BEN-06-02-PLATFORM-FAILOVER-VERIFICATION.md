# BEN-06-02 Bento 副本与入口实例故障

适用 BEN-A04、BEN-P01，变更基线为 `4464143`。复用 [#51 的 Gateway 共享授权](https://github.com/thundax-lyp/bento/pull/51)、[#56 的共享登录尝试](https://github.com/thundax-lyp/bento/pull/56)和 [#64 的平台部署](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md)。

## 版本与验证条件

保存记录的 [PR #67](https://github.com/thundax-lyp/bento/pull/67) 最终候选为 [`c7888fb248be`](https://github.com/thundax-lyp/bento/commit/c7888fb248be0e09cc73741cb97c2825e0655e14)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 隔离复跑

准备专属 PostgreSQL 17、Playwright Core 与完整 Chromium。使用仅绑定本机的测试数据库。测试为每类故障创建并删除独立 PostgreSQL schema，并起停自己的子进程和本机监听器。DSN 用于隔离测试，不写入日志。HTTPS 使用本地测试证书，浏览器将测试环境域映射到本地端口。测试通过实际 Bento HTTP 路由、签名 OIDC、PostgreSQL 和 Gateway，仅用受控 Provider 与磁盘文件替代 Kubernetes Sandbox 和 DSH。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<专属测试数据库 DSN>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<完整 Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race ./internal/server \
    -run '^Test(PlatformFailoverBrowser|PortalLoginLogoutAcrossReplicasBrowser)$' -count=2 -v
kubectl kustomize deploy/kubernetes/platform
npm run check
```

1. 每轮启动两个 Bento 进程、两个入口代理进程和一个稳定的本地 HTTPS 前端。入口和 Bento 的响应标记用于核对真实代理路径。原用户从门户授权后经 Gateway 读回磁盘文件，另一用户留下一个已持久化、尚未获回执的首次分配。第三个浏览器停在已发起 OIDC 登录的授权跳转前。
2. 对实际正在处理分配的 Bento 进程发送 SIGKILL。确认其监听不可用，原入口仍在，健康 Bento 继续处理新请求。另起一轮，单独停止承载请求的入口代理。确认原 Bento 仍在，健康入口转发新请求。
3. 两轮分别核对未确认请求中断，已有门户与 Gateway 会话经正常 HTTPS 读回原文件，健康 Bento 完成故障前创建的 OIDC 登录尝试。以数据库中的原操作 ID 查询待确认状态，重投同一请求，再核对原 ID 成功和原分配的卷、实例绑定。比较故障前后受控实例数。输出 UTC 故障起点、目标 PID、原 ID、健康请求恢复、文件读回、操作完成及资源计数。

## 2026-12-10 本地结果

Go 1.25.3、Node.js 22.23.2、Playwright Core 1.61.1、Chrome for Testing 158.0.8127.18 和独立 PostgreSQL 17.11。两组故障分别重复两次，登录登出回归同步通过。下表起止为 UTC，三列耗时分别止于健康路径返回新请求、原会话读回文件和同一未决操作查询成功。

| 故障进程          | SIGKILL 时刻     | 原操作 ID                              | 新请求 | 原文件 | 操作完成时刻及耗时     |
| ----------------- | ---------------- | -------------------------------------- | -----: | -----: | ---------------------- |
| Bento 故障第 1 轮 | 05:33:09.666702Z | `d97788d2-bed1-4772-9045-8c377230a6d3` |  31 ms | 100 ms | 05:33:09.820Z / 154 ms |
| 入口故障第 1 轮   | 05:33:12.613014Z | `bf4ad857-dd8e-47c2-92cc-73a75c110567` |  32 ms | 114 ms | 05:33:12.793Z / 180 ms |
| Bento 故障第 2 轮 | 05:33:19.700508Z | `f3615666-18ad-4776-8e59-ab2acf5699dd` |  33 ms | 219 ms | 05:33:19.992Z / 292 ms |
| 入口故障第 2 轮   | 05:33:22.684276Z | `f42e2235-2c13-4a00-ab86-ef8beb187489` |  34 ms | 192 ms | 05:33:22.946Z / 262 ms |

四次均先查到原操作待确认，再完成原 ID。每轮 Provider 记录受控实例 2 → 2，PostgreSQL 已确认绑定 1 → 2。首次分配的三次 Ensure 复用同一 Workspace、分配键和模板。仓库检查与 Kustomize 渲染通过，确认门户及环境域仍指向同一 Bento Service。

开发状态为「已实现」。核准部署的全量实测与生产时延验收保持「受阻」。

## 核准部署复验

[平台 Deployment](../../../deploy/kubernetes/platform/server.yaml) 按三个 Bento 副本和三个节点配置调度约束。[Ingress](../../../deploy/kubernetes/platform/ingress.yaml) 使用目标环境提供的高可用 IngressClass。部署 overlay 应使用跨节点的至少两个实际入口代理实例，将门户和环境通配域指向同一高可用前端，保持原始 Host、TLS 和流式代理。前端应移除失效代理，入口控制器应只向就绪的 Bento Service 端点发送新请求。分别用控制器端点、Bento EndpointSlice 和逐请求记录确认故障域与路径，避免将同一进程的不同处理器计为两个实例。

在核准负载下分别停止处理中的 Bento Pod 和承载流量的入口代理 Pod，两轮间恢复完整容量。复用同一 HTTPS 用户入口和对账步骤，额外保存实际 Ingress、Bento、Sandbox、Pod 和 PVC UID、已确认文件校验值及后端实际与受控实例数。分别记录入口恢复、Workspace 访问恢复和已确认写入恢复点，再与核准指标比较。生产目标验证需用真实 DSH、受信证书及管理路径。

## 历史验收记录

BEN-06-02 的两类进程故障均已通过隔离 HTTPS 浏览器复验。健康路径处理新请求、完成原登录尝试、保留已授权会话，并用原 ID 完成未决分配。核准部署的真实入口、沙盒和生产负载时延仍待取证。
