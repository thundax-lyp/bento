# BEN-06-04 沙盒节点与存储节点故障恢复

## 声明的环境

A 线目标为 MASTER 核准的独立 Linux 演练环境，以 `4d2dfab36d69bbf230f21d5a56b21fb398392d87` 为基线，从 `bento-a` 任务分支执行。四台 Lima 2.2.0 VZ 客体均为 Ubuntu 24.04.4 ARM64、Linux 6.8.0-134、4 vCPU、4 GiB，使用任务专用 user-v2 私网。控制 VM 承载 K3s API、Agent Sandbox 控制器与 PostgreSQL 16.16。三个 worker 分别为原写入端、接替端与仅存储端，每台保存一份 Longhorn V1 副本。只停止对应故障角色的 VM，控制面 `kube-system` UID 始终为 `cdbbe7ea-fc71-4395-a715-45a09ef4e798`。

- K3s `v1.34.1+k3s1`、Agent Sandbox `v1.0.10`、Longhorn `v1.13.0`。Longhorn 原始发布清单 SHA-256 为 `d0f99488e7b2789312d45b0127ce7388df71a971e6fca2085e88635303cc0a1f`。启用 `iscsi_tcp` 和 `iscsid`。使用 [验收部署清单](../../../deploy/kubernetes/acceptance/ben-06-04/kustomization.yaml) 中的动态存储类，三副本、ext4、`Retain` 与 `Immediate`，Provider 请求 `ReadWriteOncePod`。
- DSH `0.2.2-rc.5`，两台沙盒候选节点导入同一个 ARM64 镜像，索引摘要 `sha256:031c006a6cdf634e9939ebe5efcf26b3b201f31e07769abcae06bfc74d06274d`。Go 1.25.3 构建实际 Bento Handler，Playwright 1.66.0 驱动 Chromium 158.0.8127.108，通过签名的隔离 OIDC 身份登录实际门户。Gateway 经控制 VM 到 Provider 解析的确切 Pod IP。浏览器在 DSH 源内调用真实 PDF 导入入口并核对 201 回执，再用原生 `workspaceFiles/readBytes` 计算回读 SHA-256。
- 本轮演练覆盖独立 Linux VM 单故障。生产双集群、物理宿主与存储故障域，以及长期运行的带外隔离控制器仍须在正式环境核准和联验。

## 复跑

1. 在专用 Lima 私网启动 `ben0604-control`、`ben0604-writer`、`ben0604-standby`、`ben0604-storage`。三个 worker 测得可运行 iSCSI。只给这三个 worker 标注 `node.longhorn.io/create-default-disk=true`，并只给原写入 worker 标注 `ben0604-dsh=true`。在核对明确的专用 kubeconfig 和控制面 UID 后，用 `kubectl apply -k deploy/kubernetes/acceptance/ben-06-04` 安装候选配置，并应用 [Provider 权限](../../../deploy/kubernetes/sandbox/access.yaml) 和 [回执权限](../../../deploy/kubernetes/fence/receipts.yaml)。等待所有节点的 Longhorn CSI 注册。
2. 对每轮使用空 `bento-sandbox` 和回执命名空间及独立数据库 schema，确认故障前原卷在三个 worker 上各有一份运行副本。测试运行器在专用 Lima 环境断电，由 Kubernetes 观测原卷解绑并通过受信的一侧发布回执。沙盒节点失联轮先观察 `pending_confirmation` 与重开 409，确认节点断电后才加 `out-of-service` 污点。存储节点失联轮先观察卷降级及原实例仍可读，再通过门户停止该写入端。
3. 沙盒轮根据专用 VZ 实例的停机状态与匹配的 Longhorn 卷解绑判定回收。存储轮同时核对旧 Pod 的 CRI 容器消失、旧 CSI 挂载路径已移除、后端已解绑。回执绑定原关停操作、原节点 UID、实例、卷和绑定版本。门户关停成功后才为接替节点启用 DSH 调度，重开并读回原文件。独立核对 PostgreSQL 已落盘的回收时间与引用同一关停的成功重开代次。
4. 每轮复核目标节点仍停机和控制面身份未变。先清理本轮合成 Workspace 并等待卷解绑，再恢复故障 VM、撤去本轮污点、恢复写入节点标签，清理本轮 PVC、PV、Longhorn 卷与对应回执。下一轮重新确认四节点 Ready、三个副本可用后执行。

```sh
LIMA_HOME=<独占 Lima 目录> \
BENTO_BEN0604_KUBECONFIG=<独占 kubeconfig> \
BENTO_BEN0604_FAULT=<sandbox 或 storage> \
BENTO_AUTH_TEST_DATABASE_URL=<独占 PostgreSQL DSN> \
BENTO_TEST_PLAYWRIGHT_MODULE=<playwright-core/index.mjs 绝对路径> \
BENTO_TEST_CHROMIUM=<Chromium 可执行文件> \
go -C apps/bento-server test -run '^TestNativeDSHSingleNodeRecovery$' -count=1 -v ./internal/server
```

## 沙盒节点失效

北京时间 2026-12-12 16:09:51.787 强制停止 `ben0604-writer`，门户摘要于 16:09:57.068 返回原 Workspace，耗时 **5.281 秒**。关停操作 `51be0067-78f6-4579-b4aa-6777df61eab7` 在旧端停机但原卷尚未解绑时处于待确认，重开返回 409。加 `out-of-service` 污点后，核对旧 Pod 清理、Longhorn 解绑及原 VolumeAttachment 消失，由 `lima-poweroff/longhorn-v1` 在 16:10:59.463 发布回执。数据库在 16:11:00.253 确认写入权回收，之后重开 `b07bad06-7993-4417-ad1c-2e2735244e1f` 使用新代次 `544cb232-1f5a-4be1-a199-edd2c5b7f902`。

| 证据              | 实测                                                                                                      |
| ----------------- | --------------------------------------------------------------------------------------------------------- |
| 原 Pod → 接替 Pod | `3e1f75ac-9255-417a-bf91-34dcb1253951` → `ac636bf5-734d-4c68-8578-0bee4c70ebeb`，调度到 `ben0604-standby` |
| PVC UID / PV UID  | `30ef4a7e-a444-4174-8fe8-909bdbb1283e` / `91665bea-aea4-4310-9a1f-3a8cad19c171`                           |
| CSI handle        | `pvc-30ef4a7e-a444-4174-8fe8-909bdbb1283e`                                                                |
| 确认文件          | `/workspace/ben0604-6b976b48-fc42-4749-a1cf-7b5f48bc50dc.pdf`，62 字节                                    |
| 故障前后 SHA-256  | `77d3cd4dc0b8843c2f157a22e09ca70f9b76f9907ee4ade436d6b84085ffea05`                                        |
| Workspace 恢复    | 16:11:29.793，**98.006 秒**。浏览器从原生 DSH 读回相同字节，旧 VM 仍停机。已确认文件丢失 0/1。            |

## 存储节点失效

恢复原写入 VM 与三副本健康基线后，另建 Workspace。北京时间 2026-12-12 16:12:55.734 强制停止独立副本节点 `ben0604-storage`。门户摘要在 16:12:56.065 返回，耗时 **0.331 秒**。Longhorn 卷降级时，原写入 Pod 仍在运行，原生 DSH 在 16:13:42.676 从原卷读回确认文件，距故障 **46.942 秒**。随后从门户停止原写入端。关停操作 `9a64114d-9408-434e-a358-14b19ad50234` 在 16:13:55.840 得到 `lima-cri/longhorn-v1` 回执，数据库在 16:13:56.655 确认回收。之后重开 `26a34397-8aff-4daf-94cc-745bedf910a9` 使用新代次 `019113aa-6dc3-41e3-88fe-0512abe37e0d`。

| 证据                             | 实测                                                                                                      |
| -------------------------------- | --------------------------------------------------------------------------------------------------------- |
| 原 Pod → 接替 Pod                | `6e47e654-b94b-4e4b-a8e2-8fe11c1e5c57` → `081212fc-7f3e-4a45-ba40-41697c24e3ee`，调度到 `ben0604-standby` |
| PVC UID / PV UID                 | `de347c38-0bdd-437e-871a-fb89409c1a8d` / `903e5285-28d7-40d8-8888-b6b04605b8da`                           |
| CSI handle                       | `pvc-de347c38-0bdd-437e-871a-fb89409c1a8d`                                                                |
| 确认文件                         | `/workspace/ben0604-9717a6e8-85d5-42ab-9bb8-ed9a5162a944.pdf`，62 字节                                    |
| 故障前、降级期间与重挂后 SHA-256 | `ad4a034d84be6fb5ef9e80f8abafb8a7fa4ab09e6712a06ea3176f75ba40744d`                                        |
| Workspace 恢复                   | 16:14:24.336，**88.602 秒**。故障存储 VM 仍停机，浏览器从原生 DSH 读回相同字节。已确认文件丢失 0/1。      |

## 判定与修复

在本轮声明的独立 Linux 目标中，BEN-06-04 **通过**。两轮均满足入口 ≤60 秒、Workspace ≤10 分钟，原卷跨节点复挂，原确认文件字节保持一致，恢复 RPO 为 0。以控制面同一 UID、旧端隔离回执、数据库关停确认和新代次以及浏览器回读作为证据。

沙盒轮预演发现死节点上的流式 `kubectl exec` 可超过 API 请求超时，约 57 秒才返回门户摘要，同时门户隐藏了未就绪环境的停止按钮。为启动令牌探测设置本地进程超时，并为已有绑定、未就绪的 Workspace 保留停止和释放入口。绑定待核对仍按现有保护处理。另一次预演完成原卷复挂且 Pod 内读到相同 SHA-256，浏览器在新文档就绪前未完成 RPC。正式复跑等待实际文档和原生文件服务再读回，两轮均通过。
