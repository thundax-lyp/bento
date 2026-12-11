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

## 2026-12-11 server-007 隔离双 K3s 联验

本轮在 C 线从 `fd18a34ce8030c8021897d2bf0f3cf889202aa66` 构建 Bento Server 与 `hostpath-fence`，两套 K3s 均为 `v1.34.1+k3s1`，分别使用独占数据卷和 Pod、Service 网段。通过回环 `127.0.0.1:18084` 上的实际 HTTPS 门户、Keycloak `26.8.2` 和浏览器登录同款的授权码流程访问。curl 校验证书并保存短期会话，实际 Gateway 转发测试应用的 SSE。绑定、关停和凭证读取使用 Kubernetes Provider，状态由 PostgreSQL 17 持久化，原卷由 HostPath CSI `v1.17.1` 提供。应用使用能完成 Gateway 握手和发送 SSE 的测试镜像。

| 场景                         | 现场观察                                                                                                                                                                                                                                                                                                                                                                               |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 活动连接退出                 | Alice 的实际 SSE 已收到数据，运营退出返回 `202` 后连接立即中断。旧环境会话、新访问和重开返回 `401`，已签发未兑换的旧票据返回 `404`。节点回执到达前取回返回 `409`，到达后同一退出记录进入 `retained`。原 PVC/PV UID 和文件摘要一致。原幂等键重投返回同一退出 ID。                                                                                                                       |
| 首次打开与退出并发           | 在本轮独立沙盒节点暂缓调度，Bob 的首次打开已返回 `202`，原 Pod 已创建但还未调度，数据库尚无实例绑定。退出受理后，旧会话查询、轮询原打开操作、访问和重复打开均返回 `401`。恢复调度后，原分配键、Pod UID 与 PVC/PV UID 归入该退出关联的关停记录。                                                                                                                                        |
| 写入权未知时销毁             | Carol 的有效销毁请求返回 `202`，立即锁定并显示 `pendingChecks: ["write_release"]`。同键重投返回同一操作，工作器重试后仍未固定删除目标。取回返回 `409`，数据库无取回操作，Kubernetes 审计无 PVC 删除，原卷和标记摘要保持。                                                                                                                                                              |
| 未观察到挂载即关停           | 首次 Bob 试验中，Pod 调度后即被关停，事件有卷附加，未见节点挂载。节点观察器报告 `original CSI unpublish is unconfirmed`。原退出仍待确认，原 Pod UID 已归入关停记录。此时间线中保留数据，未观察到退出进入保留。                                                                                                                                                                         |
| 迟到的原绑定在可信释放后继续 | 新测试数据库中的 Bob 复跑只暂缓 Kubernetes Provider 对该轮 Sandbox 提交 `Suspended`。原 Pod 完成分配和 CSI 挂载，原退出仍待确认且取回返回 `409`。解除这条临时规则后，工作器通过原关停记录停止同一 Pod。匹配原绑定的 CRI/CSI 回执到达后，同一退出 ID `817d1982-9b87-42bb-b3af-4b07d64d3987` 进入 `retained`。只有一条原打开记录，重开、取回、销毁记录均为零，原 PVC/PV 和文件摘要一致。 |

### 复跑与证据

原件在 `server-007:/home/ser-zj/bento-dev/bento-l4/ben0904-fd18a34/`。部署复用 [C 线双 K3s 拓扑](BEN-10-02-DESTRUCTION-BINDING-VERIFICATION.md#复跑与证据)，更换独占资源前缀、网段、证书和合成账号。复跑使用新数据库，通过 `scenario.mjs` 检查活动流与未挂载关停，通过 `destruction-wait.mjs` 单独观察写入权未知时的销毁受理与工作器重试，通过 `late-mounted.mjs` 验证原绑定挂载后的恢复。运行时使用 `BEN0904_DATABASE=<对应隔离数据库> node <脚本>`，每轮先核对 HTTPS、节点和存储状态。Carol 的销毁测试保留等待状态至环境清理。

- `evidence/scenario-04.jsonl`、`scenario-05.jsonl`、`scenario-06.jsonl` 连续记录同一数据库中 Alice 的打开、退出和回执回读，以及首次 Bob 的迟到绑定。中途修正了取证脚本的数据库选择和回执输出读取。原现场状态连续保留。
- `evidence/late-mounted-02.jsonl`、`destruction-wait.jsonl` 记录有界复跑和销毁等待。原 Pod/PVC/PV 快照、两份可信回执、首次 Bob 观察器日志、PVC 删除审计及两库生命周期表导出均在 `evidence/`。
- `sha256sum -c --quiet evidence/SHA256SUMS` 通过，清单摘要为 `dd38325ea1682432cb620f328a63139b4646c60ab454df79049549a653371339`。清理回读见 `evidence/cleanup.log`，C 线 `18084` 已释放。

活动连接、迟到原分配接管、写入权未知的保护，以及有可信释放回执后的原操作恢复，在核准隔离条件下通过。生产 P03 仍受阻，具体余项包括未挂载即关停的可信释放、目标 CSI 与原生 DSH、后端网络失联以及多副本撤权。
