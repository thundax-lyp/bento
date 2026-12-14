# BEN-07-02 运营权限与退出证据不足

分别核对无权限时的 403 和证据不足时保留的待确认记录。后者仍需补足证据才能继续处置。相关 PR [#151](https://github.com/thundax-lyp/bento/pull/151)。

## 2026-12-14 A 线正式验收

**BEN-07-02 通过。** 版本、临时账号、原件目录和清理见[本批记录](BEN-02-02-OPEN-VERIFICATION.md#账号准备与复跑)。使用常驻 Keycloak、运营角色、真实 PostgreSQL、Sandbox 和 CSI，未修改常驻成员绑定。

1. `LABEL=pending bash "$y/run.sh" allocate`，核对 `bound07` 后执行 `bash "$y/change.sh"`，仅删除匹配临时 UID 的 Pod。Workspace db2d099d 的原实例 e269c055 由控制器同名重建为 96ec80a5。记录 `changed`。用 `bash "$y/run.sh" ops` 核对普通成员查询返回 403 空响应。初次脚本误将空响应按 JSON 解析，修正后见 `ops-1797223723`。
2. 运营通过「Workspace 处置查询」核对归属、提交和确认退出，收到 202。操作 46ed4b3a 保持 pending_confirmation，未确认写入权回收。页面提示核对原实例、卷、绑定版本及旧写入权回收。另一临时样本 744b8343 的 Pod 已终止，操作 c7f635c7 仅提示核对写入权回收。执行 `bash "$y/run.sh" audit` 两次，见 `audit-1797223749` 和 `audit-1797223826`。两次页面、处置接口和原操作的待核对项一致，均未显示成功。原绑定未被替换。替换 Pod 和卷保留，Sandbox 代数仍为 1。就绪以 `ready07` 的 DependenciesReady 和 Pod 1/1 为准，state.sh 的首个 condition 并非 Ready 条件。
3. `bash "$y/run.sh" roles` 由独立普通成员 peer 访问管理页、该临时成员处置查询、退出提交，均为 403 空响应，原操作为 404，四项均 no-store 且无目标身份、绑定、操作信息。见 `roles-1797223795`。用 `bash "$y/state.sh"` 获取的 `rolesbefore`、`rolesafter` 和 `final-state` 相同，退出和撤权均为两条，未新增取回、销毁或后端资源变动。对照 `changed` 与 `after07` 也未发现运营操作误停替换实例。

本行结论限定在拒绝和持续待确认。未把临时清理计为产品恢复成功。缺绑定及证据恢复后的收口仍仅有下方隔离记录。

## 早期隔离验收

## 执行范围

2026-12-11 在 C 线 checkout 执行，起始提交为 `1e06602c3b89d551cdf86af59c550133075e5e13`，任务分支为 `codex/ben-07-02`。本次验证 A04 的 BEN-07-02 开发阶段。使用专属临时 PostgreSQL 17.12 进程及 Unix socket，各场景使用独立 PostgreSQL schema。Bento 生产路由、门户 JavaScript、Bento 会话、退出受理和关停 Worker 实际运行。测试 OIDC 使用签名令牌。Chromium 158.0.8127.18 通过回环 HTTPS 访问 Bento 测试服务器，测试上下文接受本地证书。

Provider 替身记录 Ensure、Inspect 和 Stop，按场景给出缺记录、替换实例、写入权未确认和恢复证据。覆盖 Bento 按返回证据进行的读写决策。真实 Kubernetes、运行时和 CSI 证据留待核准目标联验。销毁受理、卷绑定工程和 DSH PDF 导入归其他交付线。

## 复跑

在仓库根目录执行。数据库连接需允许创建和删除测试 schema。

```sh
export BENTO_AUTH_TEST_DATABASE_URL='<C 线独占 PostgreSQL URL，连接参数 timezone=UTC>'
export BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core 1.61.1 的绝对 index.mjs 路径>'
export BENTO_TEST_CHROMIUM='<Chromium 可执行文件绝对路径>'
go -C apps/bento-server test -count=1 -v -run '^(TestDispositionEvidenceBrowser|TestPortalBindingMismatch)$' ./internal/server
npm run check
```

[Go 验收入口](../../../apps/bento-server/internal/server/disposition_browser_test.go) 启动测试环境和关停 Worker。[浏览器步骤](../../../scripts/acceptance/ben-07-02-browser.mjs) 驱动真实页面，输出 Workspace、原退出操作和关停操作 ID。测试退出清理浏览器、HTTPS 监听器、Worker 和独立测试 schema。临时 PostgreSQL 进程由本线收尾。

## 结果

| 场景                     | 隔离环境观察                                                                                                                                                                                    |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 普通成员直接访问管理入口 | 页面、他人 Workspace 处置查询和符合格式的退出提交均为 `403`。未泄露目标标识、绑定或操作 ID。前后 Provider 计数、退出记录、撤权记录和目标会话一致。原退出操作按 ID 拒绝为 `404`。                |
| 缺绑定                   | 门户和原退出操作保持待确认。提示核对原实例、卷、版本和写入权回收。Worker 观察原分配，未向 Provider 下发停止。                                                                                   |
| 观测到错绑定             | 在正常入口观测到替换实例后，原记录未被替换。门户和原操作显示同一待确认及待核对项，Worker 未停止替换实例。                                                                                       |
| 写入权尚无确认           | 原绑定已记录，Stop 返回待确认。门户和原操作只提示核对写入权回收，关停记录没有进入成功，Workspace 没有释放。                                                                                     |
| 三种故障恢复             | 各场景未提前开放授权取回，直接受理返回 `409` 且无持久取回或销毁记录。证据恢复后 Worker 针对原关停操作和原实例、卷、版本完成。原退出 ID 的两处投影一致变为已完成及保留，待核对项移除，无新分配。 |

当时目标部署的运营权限映射、现场绑定和实际运行时写入端与存储回执仍待联合验收。Readiness 的目标验收维持受阻。

## 回归边界

`TestDispositionEvidenceBrowser` 的三个场景、`TestPortalBindingMismatch`、启用隔离 PostgreSQL 的 `./internal/workspace` 测试及 `npm run check` 均通过。另在同一 PostgreSQL 进程下为基线和候选分别使用全新数据库复跑两项既有测试。两者均在 `TestAdmissionHTTP/WorkspaceDisposition` 的替换 Workspace 分配调用次数断言失败，日志显示两次 Ensure 使用相同的替换 Workspace 和分配键。两者的 `TestWorkspaceExitBrowser` 也都在取回的「可领取」提示超时。基线以 Go overlay 使用起始提交的退出读取与门户文件，复跑保留了两项既有测试的代码。这两项测试用于区分基线差异，未计入本场景通过证据。

## 历史验收记录

2026-12-11，BEN-07-02 在隔离 Chromium、HTTPS、签名测试 OIDC 和 PostgreSQL 17 上通过。普通成员直接调用运营入口未产生 Provider 请求或持久处置。缺绑定、错绑定和写入权无确认时，门户与原退出操作一致显示待确认和待核对项。缺绑定和错绑定期间未下发停止，三个场景均未开放取回。证据恢复后均按原操作回读确认结果。Provider 使用可观测替身，核准目标的运营角色和实际后端证据仍待联验。
