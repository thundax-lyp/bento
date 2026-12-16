# BEN-10-04 删除异常与分项对账联合验证

复跑时按[测试入口](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)的场景名和运行编号设置 `FIXTURE_NAME`，用于匹配专属节点和资源名称。RBD 场景另用 `RBD_FIXTURE_NAME`，取对应测试的节点名。

## 2026-12-16 应用功能验收

**BEN-10-04 功能通过。** MASTER 复核原件和测试断言，核准本次隔离环境仅用于[删除超时或局部完成](../../10-requirements/BENTO-REQUIREMENTS.md#ben-10-workspace-销毁)的应用断言。按[应用与基础设施的验收边界](../../30-designs/BENTO-DESIGN.md#应用与基础设施的验收边界)，生产 [BEN-P03](../CURRENT-READINESS.md#ben-p03-退出验收) 仍受阻。

在干净提交 `ef664e1656cbe2731028e549d2271370e7dabfdb` 用 Go 1.25.3 启动测试 OIDC、进程内 Bento HTTPS 服务和持久工作器。使用专用 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、RWOP 卷及 PostgreSQL 17.11。与 `de1a75d` 对比，服务端、Kubernetes 部署和需求无变化。复跑使用下节 HTTPS 命令及下文的 Provider、PostgreSQL 命令。三项均执行且无跳过。

- **HTTPS 与运营查询**（`TestDestructionReconciliationKubernetesHTTPS`，102.68 秒）。Workspace `47d4b35a-b8b4-4335-9d15-a9701ec096ca` 的销毁操作为 `9cee31bd-5a9a-4804-a821-6afeabce8748`。首次请求未转发，原卷仍绑定，恢复登录后重开被拒。第二次提交成功但响应丢失，PVC 终止期间仍锁定原对象。两次提交仅有一次受限工作器 DELETE，审计返回 200。成员越权处置和运营查询被拒。
- **分项确认与重投**（同一 HTTPS 测试）。PVC/PV 消失后观测超时，运营查询与原操作仍显示在线删除待确认。核实原目录移除后才确认在线删除，随后独立确认 CSI 回收。同名重建后开放迟到容量回执，数据库核对原 PV UID 派生键、CSI 回执和在线完成时间，只有一笔逻辑容量入账。重投返回原操作。替换卷与邻居卷的绑定和标记字节均保持不变。
- **原生卷与 Provider**（`TestKubernetesDestroyWithLocalCSI`，58.21 秒）。独立验证 CSI 回执重投的容量键稳定、同名替换卷仍绑定、第二账号文件不变。HTTPS 原生采样中，原 PVC/PV UID 为 `d1eb817d-1828-42ae-92f1-1113ac6a33de` / `3f9592c7-a4c0-4ab7-a5db-1e497f9ef8ec`，替换后为 `95fab560-a253-49a3-b5cd-8148af5d05dd` / `4d8dbde3-6dc3-4d59-83ce-56b26c88f734`。
- **独立备份状态**（`TestDestructionRequestHTTP`，5.19 秒）。错 CSI 事件保持待确认，匹配后停止重试。HTTPS 联验结束时备份仍待确认。数据库回归用合成投影核对保留期限和到期处置时间的独立记录与查询，未验证真实介质处置。BEN-10-05 与 K8S-P08 结论不变。

脱敏原件位于 `<证据根目录>/BEN-10-04/20261216T132425/`。`SHA256SUMS` 的 SHA-256 为 `9360c65652a5f1cd8bec1a2316b29b7b73b153ad4c98171392d6f7fbcb860fd9`。运行 `sha256sum -c SHA256SUMS` 核对 `https`、`provider`、`db`、`audit`、`native`、`run.md`、`cleanup` 七份文件均通过。临时资源已释放。

## 隔离环境与复跑

1. 从 `74f52f1` 的 checkout 启动本轮专用 Docker K3s v1.34.1+k3s1 和 PostgreSQL 17.11。Kubernetes 节点、容器名和主机名均为 `${FIXTURE_NAME}`，数据库容器为 `${FIXTURE_NAME}-db`。API 和数据库只映射到回环地址。使用新节点和数据库，运行结束后删除本轮专用容器及其存储。
2. 按 [BEN-10-02 组件安装](BEN-10-02-DESTRUCTION-BINDING-VERIFICATION.md#隔离复跑)部署 Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和 `Immediate`、`Delete` 的 `${FIXTURE_NAME}` StorageClass。导入 `${FIXTURE_NAME}-fixture:1`，将 Linux 节点观察器复制到 `/tmp/ben1004-fence`。开启 PVC `delete` 和 `deletecollection` 的 Request 审计，输出到节点内的 `/tmp/ben1004-audit.jsonl`。
3. 将 `BENTO_BEN1004_KUBECONFIG` 指向该节点的可信回环 HTTPS kubeconfig，context 为 `default`。将 `BENTO_BEN1004_DATABASE_URL` 指向临时 PostgreSQL。执行：

    ```sh
    go -C apps/bento-server test ./internal/server -run '^TestDestructionReconciliationKubernetesHTTPS$' -count=1 -v
    npm run check
    ```

4. [联合入口](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)在签名测试 OIDC、实际 Bento Server HTTPS 路由与持久工作器上运行。它为每轮创建独立的数据库 schema 和 Kubernetes 命名空间，正常分配两位成员的 RWOP 卷。节点观察器关联原 Pod、CRI 停止及 CSI 卸载。工作器使用仅限本轮目标 PVC 的删除身份。TLS 代理验证原 UID 与资源版本前置条件，控制两次删除提交。测试用 PVC finalizer 暂停对象移除，用观察入口的闸门分次交付实际目录检查和 CSI 回执。闸门期间不写入伪造回执。

## 检查结果

2026-12-11，联合复跑通过，耗时 83.71 秒。Workspace 为 `2a331b3a-a013-4d87-84f1-08d91049cf2d`，原销毁操作为 `60af714a-fbe6-4569-af75-b2f275db6886`。原 PVC UID 为 `5c804a03-76d1-4074-89d9-7a52bf2a5888`，同名替换 PVC UID 为 `d77bd6b3-bfde-41a2-8b42-5d9e32d2339f`。同一隔离集群上的 Provider 回归通过，耗时 44.34 秒。

| 时点                           | 实测断言                                                                                                                                  |
| ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- |
| 受理、首次请求未转发           | 调用返回 `202`，原操作可从运营查询找到。原 PVC 仍为同一 UID 且未开始删除。恢复登录资格后，原成员尝试打开 Workspace 返回 `409`。           |
| DELETE 成功、响应中断          | Kubernetes 审计仅有一次受限工作器身份提交且成功的 DELETE。原 PVC 进入 Terminating。工作器再次运行，原操作保持锁定，两类回执均待确认。     |
| 原 PVC/PV 已消失、观测超时     | 运营查询和原操作仍报告在线删除待确认，原绑定仍指向原 PVC/PV UID。                                                                         |
| 后端目录缺失、CSI 回执暂不提供 | 在线删除确认，CSI 回收、容量及备份待确认。                                                                                                |
| 核验原 CSI 回执                | 原卷的真实 DeleteVolume 回执持久化，CSI 回收确认，在线删除确认时间保持不变。容量与备份仍待确认。                                          |
| DELETE 后同名重建与重投        | 重投返回原操作，无额外销毁操作、分配、重开或 PVC DELETE。同名新卷和邻居卷的绑定与标记字节保持不变。普通成员无法读取运营处置查询或原操作。 |

[Provider 级回归](../../../apps/bento-server/internal/environment/destruction_integration_test.go)另验证真实 CSI 回执重投的去重键。历史提交 `a1ac4ff` 的测试曾以模拟计量信号验证容量去重键稳定。此次联合验证全程保持容量待确认，仅据此证明未提前确认容量回收。

### 2026-12-12 迟到回执回归

在任务仓库的 `codex/ben-10-04-destruction-reconciliation` 分支，从 `25f2c43` 开始。沿用上述隔离拓扑，在专用 K3s 和 PostgreSQL 实例运行联合入口。销毁工作器在有原操作提交检查点、原 PV 已消失且同名 PVC 已绑定到另一 PV 时继续观察原卷。迟到的容量回执必须与已持久化的 CSI 回执一致，原 PV UID 派生唯一入账键。

- HTTPS 联验沿用 `TestDestructionReconciliationKubernetesHTTPS`。分别打开路径、CSI 和容量三道观测闸门，容量闸门在同名 PVC 重建后打开。从运营处置和原操作入口核对状态，再查数据库验证只入账一次、CSI 回执及在线删除时间保持一致。
- Provider 回归使用 `BENTO_DESTRUCTION_TEST_KUBECONFIG`、`BENTO_STOP_TEST_NODE`、`BENTO_DESTRUCTION_TEST_NAMESPACE` 和 `bento-destroy-rwop` StorageClass，运行 `go -C apps/bento-server test ./internal/environment -run '^TestKubernetesDestroyWithLocalCSI$' -count=1 -v`。
- PostgreSQL 回归设置 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向隔离库，运行 `go -C apps/bento-server test ./internal/workspace -run '^TestDestructionRequestHTTP$' -count=1 -v`。覆盖错 CSI 事件维持待确认、匹配回执推进、已入账后停止重试，以及复用备份投影报告保留期和到期处置时间。备份查询回归使用测试数据，真实介质证据见 BEN-10-05。

在 K3s v1.34.1+k3s1、HostPath CSI v1.17.1 和 PostgreSQL 17.12 上，HTTPS 联验通过（95.08 秒），Provider 回归通过（45.69 秒），PostgreSQL 回归通过（0.47 秒）。原操作为 `52c9b5d0-4e1a-445c-afed-603399f0acf3`，原 PV UID 为 `94f892a4-7877-4015-bea2-fa364287bbd6`，替换 PV UID 为 `55e1c4aa-b23b-4403-b390-7c37fc598210`。两次提交只产生一次 Kubernetes API DELETE。替换卷和对照卷的标记字节均保留。原操作独立确认在线删除、CSI 回收和容量，备份保持待确认。

## P03 剩余条件

BEN-10-04 开发为「已实现」，生产 P03 仍为「受阻」。按原卷逻辑分配量入账。隔离 HostPath 和 Ceph RBD 均具备持久对账路径。[生产存储默认方案](../KUBERNETES-PRODUCTION-CHECKLIST.md#p01-默认方案与选型依据)采用 Rook/Ceph RBD CSI 和 `Retain`，目标环境仍需联验固定版本、三副本块池、原写端隔离、实际授权及备份清册。

备份沿用 [BEN-10-05 的签名清册及处置回执](BEN-10-05-BACKUP-RETENTION-VERIFICATION.md)。在线删除与 CSI 回执、容量记录、备份投影继续独立更新。现有 [销毁访问配置](../../../deploy/kubernetes/destruction/access.yaml)隔离 PVC 删除与回执读取身份，[HostPath 发布入口](../../../apps/bento-server/cmd/hostpath-destruction/main.go)供独立存储观察者发布原卷回执，运行时通过 `BENTO_DESTRUCTION_EVIDENCE_NAMESPACE` 取得证据。

### Ceph RBD 复跑

- 准备单节点 Linux K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、Ceph 19.2.3、Ceph CSI v3.15.0、external-provisioner v5.1.0 和 PostgreSQL 17。将节点及测试镜像名分别设为 `${RBD_FIXTURE_NAME}` 和 `${RBD_FIXTURE_NAME}-fixture:1`。测试镜像使用 [隔离 HTTP 沙盒定义](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile)。启用 PVC DELETE 请求审计，输出到 K3s 节点内的 `/tmp/ben1004-audit.jsonl`。
- 在独立 Ceph 池 `bento` 配置动态 `Retain`、`Immediate`、RWOP 的同名 StorageClass `${RBD_FIXTURE_NAME}`。Ceph CSI provisioner 启用 `HonorPVReclaimPolicy`。在 Linux 节点加载内核 RBD 模块，若 K3s 运行在容器内，向节点容器及 CSI 插件提供实际映射设备。观察端通过 [镜像定义](../../../deploy/images/rbd-destruction/Dockerfile)构建，将发布入口放在测试专用 Ceph 容器 `${RBD_FIXTURE_NAME}-ceph` 的 `/tmp/rbd-destruction`，配置池只读客户端 `bento-observer` 和同版本 `kubectl`。测试按隔离命名空间签发短期 token，运行时绑定到原 PV。
- 配置 `BENTO_BEN1004_RBD_KUBECONFIG` 和 `BENTO_BEN1004_RBD_DATABASE_URL`。保持当前 Docker 上下文指向测试栈，运行 `go -C apps/bento-server test ./internal/server -run '^TestDestructionRBDKubernetesHTTPS$' -count=1 -v`。工作器由实际 HTTPS 运营路由受理和驱动，使用可信 Ceph 查询、真实卷和 PostgreSQL。生产部署按下节配置。

### 2026-12-12 容量回执回归

提交 `fa195a73165f6fa2e5f1f3cdb9ace053ba467845` 在真实 PostgreSQL 上通过 `TestDestructionRequestHTTP`。模拟首次提交回执丢失，后续依次观测在线删除、CSI 和迟到的容量回执。同一运营查询按证据推进，确认后工作器不再调用 Provider，原请求重投回读完全相同的结果，备份维持待确认。回执校验拒绝错 CSI 事件、超窗、缺原删除证据及不支持的计量口径。

K3s 和 HostPath 上通过 `TestKubernetesDestroyWithLocalCSI`（43.71 秒）。实际 CSI 删除完成后读取原卷容量回执，重复对账保持相同容量键和事件，未额外提交删除。原卷同名替换后拒绝操作，替换 PVC/PV 仍绑定，对照账号读回原文件。测试专用命名空间 `bento-destruction-test-a-capacity` 使用 `Immediate`、`Delete` 的 `bento-destroy-rwop` 存储类。完整浏览器联验和归档见 [BEN-10-01 证据](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#2026-12-12-原卷容量回收联验)。

### Ceph RBD 部署配置

- 在沙盒集群配置专用 StorageClass `bento-workspace-rbd`，使用 `Immediate`、`Retain`、RWOP 和支持动态 PV 删除 finalizer 的 CSI provisioner，配置删除 Secret 和可信的原写入端隔离观察器。依次应用 [销毁权限](../../../deploy/kubernetes/destruction/access.yaml)和 [RBD 观察权限](../../../deploy/kubernetes/destruction/rbd-access.yaml)，核对 admission policy 对专用卷放行、对其他卷拒绝。
- 从 [镜像构建定义](../../../deploy/images/rbd-destruction/Dockerfile)构建观察镜像。观察者使用独立的 `bento-rbd-observer` kubeconfig 和 Ceph 只读客户端。Ceph 客户端具备 MON 读权限和专用池的 `profile rbd-read-only`，由 `CEPH_ARGS` 选择。配置 `BENTO_RBD_CLUSTER_ID`（StorageClass 的 ClusterID）、`BENTO_RBD_FSID`（Ceph 实际 FSID）、`BENTO_RBD_POOL` 和可选 `BENTO_RBD_NAMESPACE`。另设 `BENTO_KUBECONFIG`、`BENTO_KUBE_CONTEXT`、`BENTO_KUBE_NAMESPACE=bento-sandbox` 和 `BENTO_DESTRUCTION_EVIDENCE_NAMESPACE=bento-destruction-evidence`，工作器和观察者使用同一证据命名空间。
- 正常运营入口受理后，按原操作读取 `workspace_destruction_operation.target` 和 Sandbox 上的 `bento.so/destruction-started-at`。Sandbox 名为 `dsh-` 加 `Released.Key` 的 SHA-256 前 16 字节的十六进制。将完整目标和原时间戳传入观察入口，例如 `jq -n --argjson target "$target" --arg started "$started_at" '{Target: $target, StartedAt: $started}' | rbd-destruction`。核对首次分配回执与原操作、PV 名和 UID 后，为 `bento-sandbox:bento-destruction-deleter` 创建仅授权该 PV 名的 `get,patch` ClusterRole 和 ClusterRoleBinding，并用原操作 ID 区分授权记录。
- 工作器转换原 PV 的回收策略并确认 CSI finalizer 后提交删除。PVC 或 PV 消失后继续按原操作查询，用同一输入复跑观察入口直到活动池及回收站都确认原镜像消失。确认运营查询返回 `rbd_logical_allocation_released` 和 `capacityRecoveredBytes` 后，撤销本次专用 ClusterRoleBinding 和 ClusterRole。缺失证据时保留原操作和证据 ConfigMap，将结果维持在待确认。

### 2026-12-12 Ceph RBD 实测

独立 Lima 中按单节点开发拓扑复跑。两位成员分别经正常 HTTPS 入口分配并写入真实 RBD 卷，随后原 Workspace 经退出、原写入端释放和销毁受理进入持久工作器。首次读取不到原分配回执时，操作保持待确认且 PV 继续使用 `Retain`。只读 Ceph 观察者取得原镜像证据，已发布原分配且原 PV 仍在时，拒绝发布回收结果。

授权转换完成后，原动态 CSI finalizer 出现，API 审计记录一次原 PVC DELETE。待原 PV 消失后，同名替换卷绑定到新 PV。原先的在线删除和容量查询仍待确认，直到可信观察者在活动池和回收站均确认原镜像消失。原操作 `eb6dcb37-9d92-4951-8d0e-f42531570def` 的原 PV UID 为 `b570085f-d62d-4d0c-bc10-857ccc4b1179`，替换 PV UID 为 `87203d82-054b-4f17-a9b0-63ee03722902`。原操作、运营处置查询和原请求重投均回读同一笔 `1073741824` 字节容量回收。数据库有一笔匹配原 PV UID 和 VolumeHandle 的容量记录，替换镜像标记和对照 Workspace 文件读回一致。备份维持独立待确认。

`TestDestructionRBDKubernetesHTTPS` 通过（79.78 秒），真实 PostgreSQL 的 `TestDestructionRequestHTTP` 通过（2.84 秒）。观察镜像成功构建并核对非 root 运行身份、Ceph 客户端和 kubectl 版本。用真实动态 RBD PV 以及销毁身份进行 Kubernetes 服务端试跑，专用 StorageClass 和命名空间内允许授权转换，其他命名空间拒绝转换。阶段性共享 Docker 试验中还观察到原镜像进入回收站时保持待确认，最终完成证据来自独立 Lima。

## 历史验收记录

历史 Provider 对账使用[销毁 Provider 回归入口](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#历史验收记录)。

2026-12-09，基于 `8338168` 的 [删除对账测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在隔离 K3s v1.34.1 与 CSI HostPath v1.17.1 通过。TLS 代理分别在请求转发前和收到真实 Kubernetes DELETE 成功响应后断开，重试保持原操作和 UID，删除中及对象消失后未再发起 DELETE。原 PVC/PV 消失但后端观测超时时保持待确认。原数据目录缺失和 CSI DeleteVolume 成功分别确认在线删除和存储资源回收。同名新卷与第二账号文件保留。模拟计量证据验证重复对账的容量去重键一致，实际入账、容量计量、备份和目标环境待验。

2026-12-09，基于 `ef319c6` 的 [原卷回收回执测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在隔离 K3s v1.34.1 和 CSI HostPath v1.17.1 通过。按原销毁操作的证据起点、PV UID 和 CSI VolumeHandle 核对实际删除事件与成功的 DeleteVolume 响应。缺失、迟到或错卷的回执保持待确认，同一真实回执重投得到相同去重键。在线目录移除与 CSI 资源回收已分别确认。HostPath 的 GetCapacity 提供配置上限或按存储类型汇总的模拟容量，无法测定原卷释放的实际容量，平台容量继续待确认。目标驱动、账务入账和备份待验。[HostPath v1.17.1 实现](https://github.com/kubernetes-csi/csi-driver-host-path/blob/v1.17.1/pkg/hostpath/controllerserver.go#L356-L385)

2026-12-11，在实际 Bento Server HTTPS 入口、持久工作器、PostgreSQL 与隔离 K3s／CSI 上完成 BEN-10-04 的删除异常对账联验。未转发、回执丢失和后端观测超时均继续锁定原绑定。在线处置和 CSI 回收分别推进，重投仍指向原操作，同名新卷及邻居数据保留。整行仍缺实际容量入账及备份保留和到期回执，目标 P03 保持受阻。
