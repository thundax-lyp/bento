# BEN-09-03 运营退出联验

本记录覆盖 BEN-A03 中的 BEN-09-03 正常退出。两名成员和一名运营人员使用独立的测试身份，接入隔离 HTTPS、PostgreSQL、Kubernetes Provider 和原生 DSH。

## 原卷取回后销毁

独立隔离通过。同一退出操作的写入权回收证据、运营取回及领取审计、销毁锁拒绝和原卷在线删除已在同一浏览器运行中串联核对。目标环境、物理容量核算、备份和真实外部交接仍受阻。 [联合实测](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#ben-a03-原卷取回后销毁联验)

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 [`7b45cf1d78c9`](https://github.com/thundax-lyp/bento/commit/7b45cf1d78c9c43b02dca2e738331871a5805f97)。该次浏览器运行的采集窗口为 2026-12-10 03:51:04.498–03:52:42.859 UTC。其他轮次按各自记录。

## 实验步骤与复跑入口

1. 部署 Bento Server、Agent Sandbox Controller、支持 `ReadWriteOncePod` 的 CSI 和仓库内的 DSH 镜像。隔离 HostPath 的 StorageClass 使用 `volumeBindingMode: Immediate` 和 `reclaimPolicy: Retain`。Provider 取得 PVC/PV UID 后才创建 Sandbox。启用 [可信回执配置](../../../deploy/kubernetes/fence/receipts.yaml)。在节点运行适用的观察器，服务端身份只能读取回执。隔离 K3s HostPath 使用 [节点观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go) 和 [对应权限](../../../deploy/kubernetes/fence/hostpath-isolated.yaml)。
2. 根据 [浏览器示例](../../../scripts/acceptance/ben-a03-exit.example.json)、[绑定观察示例](../../../scripts/acceptance/ben-a02-kubernetes.example.json) 和 [退出取证示例](../../../scripts/acceptance/ben-a03-kubernetes.example.json) 准备外部配置。绑定观察身份可列 Pod 和回执，读取 PVC/PV。数据库观察身份只读退出记录及关闭操作关联。簇内文件校验身份可在专用测试命名空间创建、读取和删除临时 Pod，并读取绑定和 Pod 日志。
3. 门户和沙盒使用同站点的 HTTPS 域名，使原生 DSH 的 Strict Cookie 随首次跳转发送。准备一个不超过 64 KiB 的 PDF，为三名账号设置浏览器配置引用的环境变量。将观察器与本次退出关联，保持回执发布受控，直到脚本已经回读原操作的 `pending_confirmation`。隔离 HostPath 可在 Kubernetes 配置中设置 `isolatedObserverCommand`，命令从标准输入接收持久关闭目标，并在原节点上调用观察器；目标节点提供 CRI 与 CSI 事实。
4. 从仓库根目录运行下列命令。证据路径必须是新文件。

    ```sh
    node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"
    ```

5. 本机可通过下列命令使用签名测试 OIDC 和 HTTPS 浏览器入口。它启动实际 Bento handler、Gateway、Kubernetes Provider 和关闭工作器。设置 `BENTO_A03_BROWSER_CONFIG`、`BENTO_A03_EVIDENCE`、`BENTO_AUTH_TEST_DATABASE_URL`、`BENTO_KUBECONFIG`、`BENTO_KUBE_CONTEXT`、`BENTO_STORAGE_CLASS`、`BENTO_DSH_IMAGE` 和浏览器配置引用的只读 DSN。测试身份按[浏览器入口的测试约定](../../../apps/bento-server/internal/server/exit_browser_test.go)配置。该进程应运行在能够直接访问沙盒 Pod IP 的私网中。

    ```sh
    go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server
    ```

### 容器化 K3s 的 CSI 挂载

HostPath 容器的 `pods` 和 `plugins` 路径需要双向传播。如果 CSI Pod 因 `not a shared mount` 无法启动，在已确认归属的隔离节点容器内部给这两个路径建立独立的 bind mount 并设为 shared。用 `kubectl get csinodes` 确认驱动登记，再完成一个 `ReadWriteOncePod` PVC 的实际挂载检查。操作范围为该节点容器的 mount namespace。

## 验收和清理

核对浏览器证据中的退出操作 ID、关联关闭操作 ID、原 Pod/PVC/PV UID、CSI 卷句柄、回执时间及只读文件 SHA-256。确认旧会话和入口拒绝、WebSocket 实际关闭、运营页显示保留截止与工单渠道，第二位成员的绑定和文件内容仍一致。

簇内文件校验由临时 Pod 校验只读挂载并输出大小和摘要，脚本删除该 Pod。验收过程中保留原卷。归档后只清理当前独立测试栈及其临时资源。授权文件取回与实际销毁属于 BEN-A03 的其他验收场景。

失败时用证据的阶段和原操作定位阻断。第一次退出已撤销成员身份，复跑应使用新的测试数据库或新的专用测试成员和 Workspace，避免沿用待确认的旧操作。

## 2026-12-10 实测结果

隔离 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17、Chromium 158 和 DSH 0.2.2-rc.5 上，八项联合断言通过。签名测试 OIDC 用于身份签发，实际 Bento 通过私网直连沙盒 Pod。

| 检查                       | 观测结果                                                                                      |
| -------------------------- | --------------------------------------------------------------------------------------------- |
| 两成员从门户打开各自的环境 | 两个原生 WebSocket 均返回 101，Workspace 和 PVC/PV 绑定独立。                                 |
| 两成员写入并读回 PDF       | 读回 414 字节，校验摘要与源文件一致。                                                         |
| 运营提交退出并查询同一操作 | 门户显示 `pending_confirmation`。                                                             |
| 原登录与应用连接失效       | 旧会话、旧票据、环境访问和重新登录分别返回 401、404、401、403，原 WebSocket 在 68 ms 内关闭。 |
| 节点观察器确认旧写入端释放 | CRI 停止与原卷 CSI 卸载回执匹配。                                                             |
| 运营刷新退出操作           | 原操作显示 `retained`，保留截止为 `2026-12-10T04:52:24.998182Z`（UTC）。                      |
| 从原卷只读复核             | 原 PVC/PV 仍在，读回 414 字节且摘要一致。                                                     |
| 对照成员继续工作           | 原 Workspace、实例、卷及 PDF 不变，WebSocket 仍返回 101。                                     |

- 退出操作 ID · `cd6ea4ca-a715-4643-a5fa-1b53a843a59c`
- 关闭操作 ID · `57b8d423-0f5a-42fe-88fc-0d447580f954`
- CSI 卷句柄 · `eeb824f4-f44c-11f1-9bcd-62250ea644d3`
- 回执来源 · `k3s-cri/hostpath-csi`
- PDF SHA-256 · `1084f12c2d71821345e66ce02cd9ccd2d3f9e521cd0c3552dfc1c43f73a64e70`

核准双集群、跨副本断连、对外授权取回和销毁的联合验收仍待完成。

## 其他轮次

`caea503` 的隔离 PostgreSQL 回归覆盖首次分配尚未绑定时退出、恢复旧退出记录、拒绝迟到的分配重试，以及晚到绑定确认后先持久化再停止。错卷、尚未就绪或缺少释放凭证时仍待确认，取回渠道保持关闭。这条竞态未在实际 K3s 重放。

2026-12-09，在实际 Bento Server、Keycloak 26.8.2、PostgreSQL 17、隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，普通成员和跨来源退出请求被拒且无状态变化。运营人员受理后，被退出成员的两个会话、旧入口票据和重新登录均被拒，另一账号仍可使用 Workspace。相同请求复用同一退出操作，缺少停止回执时保持待确认。`7e5dea0` 的回归还覆盖准入名单变化后重投原退出操作。重新加入的生产场景待 P03 取证。

节点观察器确认原写入端停止及原卷卸载后，运营查询显示保留，原 PVC/PV 和测试文件仍在。45 秒测试保留期到期后隐藏取回渠道，身份继续保持撤销。PostgreSQL 竞态测试和 Gateway WebSocket 测试还覆盖在途重开保持关闭、同进程连接取消及隔离。目标环境的跨副本断连、授权取回交付与销毁仍待验收。 [退出测试](../../../apps/bento-server/internal/workspace/exit_test.go) · [Gateway 测试](../../../apps/bento-server/internal/gateway/gateway_test.go)

## 历史验收记录

- **BEN-A03 退出和取回**。撤权、关闭活动连接、回收写入权并进入保留状态；核对授权范围内交付和到期拒绝。 隔离浏览器和 K3s 已联合验证正常退出、原卷保留、运营授权受理和隔离领取。超期拒绝另有隔离证据。目标环境、运营对外交付和相关联合验收仍待完成。
