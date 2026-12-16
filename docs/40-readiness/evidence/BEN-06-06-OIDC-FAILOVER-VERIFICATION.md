# BEN-06-06 身份服务实例故障

## 2026-12-16 核准隔离环境复验

Worker A 判定 BEN-06-06 功能通过。按 MASTER 核准范围及 #199，在 `ebf14ac7e60b59cecba45292bd2b2e23e38034f4` 重跑下文命令。Go 用例 `c2dbc90` 相比 `721e2a7` 仅迁移包、配置类型与脚本路径，浏览器脚本仍为 `c036f48`。本次使用 macOS arm64、Go 1.25.3、Node 22.23.2、Playwright Core 1.61.1、Chromium 160.0.8195.19、专属 PostgreSQL 17.12（127.0.0.1 端口 56466，oidc_a，UTC）。三轮均实际执行，无跳过。

| 轮次 | A 兑换时终止（UTC） | 显式切 B | B 重登确认 | 故障回调 / 存量查询 / 重登回调 / 未受邀回调 | 分配次数 |
| ---- | ------------------- | -------- | ---------- | ------------------------------------------- | -------- |
| 1    | 08:03:59.613640     | 223 ms   | 291 ms     | 503 / 200 / 303 / 403                       | 1        |
| 2    | 08:04:00.880978     | 175 ms   | 258 ms     | 503 / 200 / 303 / 403                       | 1        |
| 3    | 08:04:02.355370     | 164 ms   | 222 ms     | 503 / 200 / 303 / 403                       | 1        |

两列耗时均从终止 A 起算。按 [K8S-P03](../KUBERNETES-PRODUCTION-CHECKLIST.md) 新请求入口 ≤60 秒作功能对照，三轮均满足。生产组织 OIDC 实例承诺待核准，实际 DNS/TLS、自动路由、故障域与负载下恢复时限留在 P01。日志有测试证书握手告警，浏览器允许测试证书。

每轮 A 兑换连接拒绝后提示重试，失败与未受邀上下文均无会话，查询和打开均 401。切 B 前原 cookie 不变，真实门户查询成功并为原 Workspace 签发票据（每轮在连接拒绝与切路由日志间有 `ticket_issued`）。同一失败上下文经 B 重登获新会话。逐轮比对完整绑定、准入和分配，仅 admitted 一条映射、两份会话和原绑定。未受邀 uninvited 无新增授权。环境导航被拦截，覆盖平台已有访问授权，未测 Gateway 兑换或 DSH 文件读回。

原件 `~/.local/state/bento-a/evidence/BEN-06-06/20261216-ebf14ac/test`，SHA-256 `3cb520b753758b8fa76760a67ac60f630868bb90953ffc38035d6cb0c869f8ca`。夹具退出，专属库已停并移除。复跑沿用下文命令和实验步骤。

## 历史候选（当时的判定）

2026-12-11，BEN-A04 / BEN-P01 的隔离登录复验连续三轮通过。两个独立 OIDC 进程使用同一受信 issuer。终止正在处理登录的实例 A 后，当前回调返回可重试的 `503`。现有已授权会话在切换前仍可打开原 Workspace 的授权入口。测试路由切到 B 后，受邀用户从门户重新登录并复用原绑定，未受邀用户仍被拒绝。

## 版本与验证条件

- 仓库 `thundax-lyp/bento`，checkout `bento-a`，基线 `2a56731f2fb8115b3dcb260bdef25cc46aeb4516`。在该基线加本次测试改动的候选上执行。实测 Go 用例 blob 为 `721e2a713da1104af71f8aa76cefa41c6c25d990`，浏览器脚本 blob 为 `c036f481ded1e4c43442d76fc3829528525333bd`。本次没有发布测试二进制。
- macOS arm64，Go 1.25.3、Node.js 22.23.2、Playwright Core 1.61.1、Chromium 149.0.7827.55；独占 PostgreSQL 17.11，连接时区 UTC。PostgreSQL 镜像摘要为 `postgres@sha256:b1699ff5efde205032ba6deda56e180f3570fffc2b9897c86bc08164f99838d1`。
- Bento 使用真实 HTTPS 门户、回调及 Workspace 授权路由。门户使用测试证书。OIDC A 和 B 有不同进程及监听器。两者通过 loopback HTTP 测试路由暴露同一个 issuer，共用测试 RSA 签名密钥，各自保存授权码和 PKCE 状态。测试路由先固定 A，观察连接失败和存量会话后才显式切至 B。Provider 替身记录分配请求，环境域名为测试值。

## 实验步骤

依据 [BEN-06-06](../../10-requirements/BENTO-REQUIREMENTS.md#ben-06-生产集群故障切换) 和 [门户接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)，从 HTTPS 门户根路径进入登录。测试进程期限为 60 秒，浏览器单次等待期限为 10 秒。恢复测时从发出 A 进程终止信号前开始，到 B 的新登录回调、门户加载和会话确认完成为止，包含测试显式路由和浏览器检查时间。

1. A 为受邀主体登录，浏览器点击「打开 Workspace」，记录会话、准入、绑定和 Provider 分配基线。
2. 同一主体在独立浏览器上下文启动第二次登录。A 返回授权码，测试路由在收到 Bento 的令牌兑换请求时终止并回收 A 进程。向 A 转发该请求，确认真实连接被拒绝。核对失败会话和未登录访问，再用存量浏览器会话从门户请求原 Workspace 入口。
3. 显式将同一 issuer 的测试路由切至 B。在失败的浏览器上下文从根路径重新发起完整登录。点击「进入 DSH」，比较原入口主机和完整绑定记录。
4. 以未受邀主体经 B 登录，核对拒绝、无新会话以及 Workspace 读取和打开被拒。再次比较数据库和 Provider 记录。

运行前准备独占数据库、Playwright Core 与 Chromium。命令启动两个测试身份进程、HTTPS 门户与测试路由，并在结束时清理这些资源和数据库 schema。外部数据库及 Chromium 安装由本次运行者管理。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<独占 PostgreSQL DSN，连接时区 UTC>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race -count=3 -v -run '^TestPortalOIDCInstanceFailoverBrowser$' ./internal/server
```

## 实测结果

| 轮次 | A 终止时刻（UTC+08:00） | A 终止至显式切 B | A 终止至重登完成 |
| ---- | ----------------------- | ---------------- | ---------------- |
| 1    | 11:17:49.777938         | 281 ms           | 352 ms           |
| 2    | 11:17:51.493142         | 165 ms           | 246 ms           |
| 3    | 11:17:53.048233         | 153 ms           | 234 ms           |

- 基线、故障和恢复依次观测为 A 授权 `303`／回调 `303`，A 授权 `303`／回调 `503`，B 授权 `303`／回调 `303`。故障回调显示重新登录提示，未写入登录会话；失败客户端读取及尝试打开 Workspace 均返回 `401`。
- A 已停止且路由仍指向 A 时，已授权浏览器会话读同一 Workspace 返回 `200`，门户按钮可取得原 Workspace 主机的 HTTPS 入口。B 登录后签发独立会话并再次取得该入口。Workspace ID、分配键、实例、卷和版本在前后数据库快照中一致。三轮各只有一次 Provider 分配。
- 未受邀主体在 B 完成身份提供方授权后，Bento 回调返回 `403`，读取及打开 Workspace 均为 `401`。数据库仍为一条受邀身份映射、两份受邀会话和一条 Workspace 绑定。
- 早期试跑的 Workspace 子域导航被本机浏览器连接关闭，原文件读回未取得证据；后续复验使用实际门户按钮，捕获并核对真实 Workspace 入口签发响应。最终判定采用上表三轮。独占库上的 `TestPortalLoginFailures` 与 `TestSameEmailIdentityIsolation` 竞态回归通过。

## 未覆盖范围与追溯

开发状态为「已实现」，目标验收保持「受阻」。核准组织 OIDC、实际域名与 TLS、实例路由与故障域、自动健康检测和目标部署测时仍待现场确认。隔离证据覆盖正常门户登录、会话与原绑定的授权入口。环境域名导航在最终复验中由浏览器测试主动拦截，Gateway 票据兑换及原生 DSH 文件读回未执行。生产认证与部署配置待核准后再取证。

[Go 进程与路由夹具](../../../apps/bento-server/internal/server/oidc_failover_browser_test.go) · [Chromium 操作脚本](../../../scripts/acceptance/ben-06-06-oidc-failover.mjs) · [当前 Readiness](../CURRENT-READINESS.md)

## 历史验收记录

BEN-06-06 已在隔离 HTTPS 门户和 Chromium 中终止同一受信 issuer 的当前身份实例。故障登录可重试，存量授权会话保留原 Workspace 入口，健康实例支持受邀用户重登，未受邀用户仍被拒。数据库与 Provider 核对原绑定且无重复分配。核准组织 OIDC、实际 DNS/TLS 与故障域待验。
