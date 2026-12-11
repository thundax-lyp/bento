# BEN-01-01 正常登录与登出

场景归属 BEN-A01。变更基线为 `22024e0`（#51）。隔离 PostgreSQL 17、签名测试 OIDC、真实 Chromium、Bento HTTPS 门户和 Gateway 参与验证。两个服务副本共用 PostgreSQL，入口按请求轮询。Workspace Provider 使用替身，文件经实际 Gateway 从受控私有后端读回。

## 版本与验证条件

保存记录的 [PR #56](https://github.com/thundax-lyp/bento/pull/56) 最终候选为 `b58ee736d391`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 复测

准备本次实验独立数据库和 Chromium。测试创建并清理自己的 PostgreSQL schema、监听器和文件目录。以下变量指向测试资源。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race ./internal/server -run '^TestPortalLoginLogoutAcrossReplicasBrowser$' -count=2 -v

BENTO_AUTH_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
BENTO_GATEWAY_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
  go -C apps/bento-server test -race ./internal/server ./internal/auth ./internal/gateway \
    -run 'Test(PortalLoginFailures|SameEmailIdentityIsolation|LoginLifecycle|Gateway(Postgres)?)$' -count=1 -v
```

## 隔离验证与目标验收

2026-12-10 连续两轮 Chromium 复测通过。每轮登录和独立会话均由副本 1 发起、副本 0 完成回调，重登由副本 0 发起、副本 1 完成回调。

- 真实浏览器经门户根路径登录。响应标记证明登录发起和回调分别由两个副本处理。刷新保留会话，从门户进入 Workspace 后可经 Gateway 读回测试文件。
- 浏览器以同一身份独立登录，获得另一份会话。通过门户登出主会话后，向两个副本重放门户 Cookie 均返回 `401`，携带旧 Gateway Cookie 的文件访问也均返回 `401`。独立登录的原会话和文件访问继续有效。
- 重登签发新会话。浏览器进入原 Workspace 并读回同一文件。数据库核对同一 issuer、subject 和成员、一个 Workspace、一次分配及两份有效会话。
- 竞态测试核对并发消费只有一份成功，过期状态不可用，后续登录回收过期状态，发行方、客户端或回调地址不匹配时拒绝消费。登录失败、旧回调重放、身份隔离、既有成员撤权和跨副本 Gateway 回归通过。
- `TestAdmissionHTTP/WorkspaceDisposition` 的销毁状态断言在候选及还原起始提交的登录实现时均失败。该测试此前的准入、撤权和旧会话拒绝断言已执行通过。

开发状态为「已实现」。核准目标上的组织 OIDC、实际 Ingress 与部署拓扑、原生 DSH 和原 Workspace PVC 文件仍待联合取证，验收状态保持「受阻」。管理员撤权后的跨副本存量流主动取消由 BEN-01-04 跟踪。滚动升级期间，升级前由旧副本发起的在途登录需从门户重新发起。

## 历史验收记录

BEN-01-01 已在隔离 HTTPS 门户、两个独立 Bento Server 进程、签名 OIDC 和 PostgreSQL 上完成 Chromium 复测。登录与回调落在不同副本，登出后旧门户与 Gateway 会话均被拒绝，独立登录继续有效，重登找回原 Workspace 并读回原测试文件。Workspace 使用测试后端，核准目标的组织 OIDC、Ingress、原生 DSH 与 PVC 仍待验收。
