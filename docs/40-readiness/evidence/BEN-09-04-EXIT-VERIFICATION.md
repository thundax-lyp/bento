# BEN-09-04 退出中的活动连接、首次分配和后端失联

变更基线为 `b8263f2`（含 #49）。实验使用隔离 PostgreSQL、Chromium、回环 HTTPS、签名测试 OIDC 和可控上游。测试结束后回收数据库与临时资源。

## 版本与验证条件

保存记录的 [PR #52](https://github.com/thundax-lyp/bento/pull/52) 最终候选为 [`87917271df0c`](https://github.com/thundax-lyp/bento/commit/87917271df0c51f34ad81bdcea6139a895b690c6)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 实验步骤

在仓库根目录执行下列命令。先启动专用 PostgreSQL 17，创建一个空数据库。每次浏览器运行使用空数据库，以免前次的测试 OIDC 发行方和成员数据干扰。

```sh
export BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>'
export BENTO_TEST_PLAYWRIGHT_MODULE='<absolute path to playwright-core/index.mjs>'
export BENTO_TEST_CHROMIUM='<absolute path to Chromium executable>'
go -C apps/bento-server test -race -count=1 -v -run '^TestWorkspaceExitBrowser$' ./internal/server
go -C apps/bento-server test -count=1 -v -run '^TestKubernetesInspectStopBindingWithoutDSHReadiness$' ./internal/environment
npm run check
```

[浏览器入口](../../../apps/bento-server/internal/server/exit_browser_test.go)启动实际 Bento 路由、Gateway 和退出工作器。[操作脚本](../../../scripts/acceptance/operations-exit.mjs)从成员打开入口和运营处置页面发起操作。浏览器输出活动成员和迟到分配场景的退出操作 ID，Go 测试用数据库记录对应原绑定、停止操作和分配次数。

## 验收结果

| 场景                | 证据                                                                                                                                                                   |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 活动连接期间退出    | 流式响应已开始。运营受理退出后，上游观察到请求取消，旧 Gateway、门户和 Workspace 会话均返回 `401`，同一成员重新登录返回 `403`。                                        |
| 停止结果未知        | 故障注入后，运营页面显示「退出清理待确认」。有正式销毁确认的销毁请求与合法取回请求均返回 `409`。                                                                       |
| 首次打开与退出重叠  | 初始分配已受理，打开回执与后端绑定尚未可见时，从运营页面受理退出。旧会话无法获取 Workspace、重投打开或轮询原打开操作，替身 Provider 每个成员仅收到一次分配。           |
| 迟到实例及恢复      | 后端恢复查询后返回原分配的未就绪实例。退出工作器使用数据库记录的原退出停止操作、实例、版本和卷。停止返回错误时保持待确认，可信释放后同一操作进入保留。                 |
| Kubernetes 绑定识别 | [适配器测试](../../../apps/bento-server/internal/environment/stop_binding_test.go)断言已调度但未就绪的 Pod 可识别为停止目标，归属及卷须匹配。应用访问仍要求 DSH 就绪。 |

开发状态为已实现，核准目标验收状态为受阻。Chromium 使用真实 Gateway 活动连接，后端失联和恢复使用可控替身，Kubernetes 适配器使用 API 响应夹具。目标 P03 仍需在目标 HTTPS、Kubernetes、运行时和 CSI 上执行同样的时间线，记录原 Pod UID、PVC/PV、运行时退出和写入权回收凭证。

## 历史验收记录

2026-12-10，BEN-09-04 在隔离 PostgreSQL 17、签名测试 OIDC 和 Chromium 上通过正常入口回归。运营退出关闭实际 Gateway 活动流，旧会话和入口返回 `401`。停止结果未知时显示「退出清理待确认」，取回和销毁均返回 `409`。首次打开的响应在途时受理退出，迟到的未就绪实例归入原退出操作，后续打开和轮询未触发新分配。恢复后仅在原绑定确认释放时进入保留。浏览器场景使用 Provider 替身注入失联及恢复，Kubernetes 适配器另核对了未就绪 Pod 的原绑定识别。目标 Kubernetes、运行时及 CSI 的 P03 全量故障实测待完成。

2026-12-11，隔离 Chromium 回归按当前接口核对写入权未知场景的销毁行为。有效销毁请求返回 `202` 并加锁，退出仍待确认，旧写入权确认回收前工作器未固定删除目标或调用删除。锁定后禁止取回和重开。独立成员继续验证活动流撤销、退出后取回及迟到分配和恢复。环境和删除证据边界见 [BEN-10-03 浏览器回归](BEN-10-03-DESTRUCTION-PROTECTION-VERIFICATION.md#b-checkout-浏览器回归)。
