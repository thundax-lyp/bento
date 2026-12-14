# BEN-01-01 正常登录与登出

登录与退出沿用核准 MVP 记录。补验以重新登录后能否读回原 PDF 为准，区分登录成功和工作区复用。相关 PR [#150](https://github.com/thundax-lyp/bento/pull/150)。

## 2026-12-14 正式验收判定

[核准 MVP 的 BEN-A01 实测](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md#2026-12-11-核准-mvp-目标)支持本场景通过。原轮已验证旧会话被拒、连接关闭、邻居不受影响和重登归属。以下 A 线补验在同一次运行中核对保存、登出、重登与文件内容。

### A 线正式补验

2026-12-14 12:21:41–12:22:46（北京时间），受控主机的 bento-l2 常驻隔离环境，入口 18082。双 K3s v1.34.1-k3s1、PostgreSQL 17、Keycloak 26.8.2、DSH 镜像标签 `364cea8`，Node.js 22.23.2、Playwright Core 1.66.0 和 Chrome for Testing 160.0.8195.19 走受信 HTTPS。两台就绪 Server 副本均为 `805f4ec730875433438e9089eb7a177d0d53c206`，镜像 ID `sha256:bd0934e5128175160cf3bc325134e5af89c1c89939bc58dd50695d72936edc3c`。与文档基线 `39886ee` 对比，apps、deploy、scripts 无差异。

1. 原成员登录回调 303，刷新 200。原生 DSH 导入新生成的 405 字节 PDF，保存返回 201，登出前从应用读回。
2. 同一浏览器上下文提交 POST /logout 得到 303。先不跟随 /login，旧 WebSocket 关闭，门户概览及原应用均返回 401。再访问 /login，Keycloak 单点登录回调 303，概览恢复 200。登出撤销的是 Bento 会话，身份提供方仍可重新认证。
3. 另开全新浏览器上下文，以同一账号重新填写登录表单。两次进入原环境均为入口 200、兑换 303、文档 200、7 个资源及 WebSocket 101。前后快照一致，Workspace `9ccc6953-78fc-4e0c-8806-e85a7adb2da6`、Pod UID `5246137f-5c0a-4927-8def-eb4e4f8362ed`、卷绑定 `442d039c-c101-4f95-a92f-d1f278ae4f27/71a03c44-20d0-482f-9319-34e9f9d8da5e` 和代次未变。
4. 从原路径 `/workspace/relogin-35c00251-2c55-49ae-8eeb-b038c9c3c90f.pdf` 读回 405 字节。输入、登出前读回、重登后读回及原 Pod 内独立计算的 SHA-256 均为 `66d9ca9451225aef108056e29bd4817ca3065ff7b8e54198f758f5d9ecfc87e5`。

### 复核和重跑

受控主机的 `$RUN_ROOT/acceptance-base-20261214/a01-relogin-39886ee/` 内，`SHA256SUMS` 摘要为 `31d8a8002fb698c0e22bff982544703c936f93f16febec2f3160e5d69330bb2c`。执行 `sha256sum -c SHA256SUMS --quiet` 通过。按该目录 RUNBOOK.md 从上一级运行 verify.mjs，核对 `run-1797222100` 的 result.json、before、after 和重建输入，再与 pod.sha256 对照。重跑入口为 `bash a01-relogin-39886ee/run.sh`，每轮使用独立目录和新文件名。

保留前三次未通过的探针记录。第一、三轮跟随登出跳转后才检查门户，观察到 200，无法据此判断旧会话。第二轮在上传前因脚本提前引用应用地址退出。最终轮分开检查跳转前后的响应。未变更服务、绑定或原有文件。该结论限于核准场景，生产组织 OIDC 与生产配置另验。

## 历史验证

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
