# BEN-10-04 删除异常与分项对账联合验证

## 隔离环境与复跑

1. 从 `74f52f1` 的 C 线 checkout 启动本轮专用 Docker K3s v1.34.1+k3s1 和 PostgreSQL 17.11。Kubernetes 节点、容器名和主机名均为 `bento-c-ben1004`，数据库容器为 `bento-c-ben1004-db`。API 和数据库只映射到回环地址。使用新节点和数据库，运行结束后删除本轮专用容器及其存储。
2. 按 [BEN-10-02 组件安装](BEN-10-02-DESTRUCTION-BINDING-VERIFICATION.md#隔离复跑)部署 Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和 `Immediate`、`Delete` 的 `bento-c-ben1004` StorageClass。导入 `bento-c-ben1004-fixture:1`，将 Linux 节点观察器复制到 `/tmp/ben1004-fence`。开启 PVC `delete` 和 `deletecollection` 的 Request 审计，输出到节点内的 `/tmp/ben1004-audit.jsonl`。
3. 将 `BENTO_BEN1004_KUBECONFIG` 指向该节点的可信回环 HTTPS kubeconfig，context 为 `default`。将 `BENTO_BEN1004_DATABASE_URL` 指向临时 PostgreSQL。执行：

    ```sh
    go -C apps/bento-server test ./internal/server -run '^TestDestructionReconciliationKubernetesHTTPS$' -count=1 -v
    npm run check
    ```

4. [联合入口](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)在签名测试 OIDC、实际 Bento Server HTTPS 路由与持久工作器上运行。它为每轮创建独立的数据库 schema 和 Kubernetes 命名空间，正常分配两位成员的 RWOP 卷。节点观察器关联原 Pod、CRI 停止及 CSI 卸载。工作器使用仅限本轮目标 PVC 的删除身份。TLS 代理验证原 UID 与资源版本前置条件，控制两次删除提交。测试用 PVC finalizer 暂停对象移除，用观察入口的闸门分次交付实际目录检查和 CSI 回执。闸门期间不写入伪造回执。

## 检查结果

2026-12-11，C 线联合复跑通过，耗时 83.71 秒。Workspace 为 `2a331b3a-a013-4d87-84f1-08d91049cf2d`，原销毁操作为 `60af714a-fbe6-4569-af75-b2f275db6886`。原 PVC UID 为 `5c804a03-76d1-4074-89d9-7a52bf2a5888`，同名替换 PVC UID 为 `d77bd6b3-bfde-41a2-8b42-5d9e32d2339f`。同一隔离集群上的 Provider 回归通过，耗时 44.34 秒。

| 时点                           | 实测断言                                                                                                                                  |
| ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- |
| 受理、首次请求未转发           | 调用返回 `202`，原操作可从运营查询找到。原 PVC 仍为同一 UID 且未开始删除。恢复登录资格后，原成员尝试打开 Workspace 返回 `409`。           |
| DELETE 成功、响应中断          | Kubernetes 审计仅有一次受限工作器身份提交且成功的 DELETE。原 PVC 进入 Terminating。工作器再次运行，原操作保持锁定，两类回执均待确认。     |
| 原 PVC/PV 已消失、观测超时     | 运营查询和原操作仍报告在线删除待确认，原绑定仍指向原 PVC/PV UID。                                                                         |
| 后端目录缺失、CSI 回执暂不提供 | 在线删除确认，CSI 回收、容量及备份待确认。                                                                                                |
| 核验原 CSI 回执                | 原卷的真实 DeleteVolume 回执持久化，CSI 回收确认，在线删除确认时间保持不变。容量与备份仍待确认。                                          |
| DELETE 后同名重建与重投        | 重投返回原操作，无额外销毁操作、分配、重开或 PVC DELETE。同名新卷和邻居卷的绑定与标记字节保持不变。普通成员无法读取运营处置查询或原操作。 |

[Provider 级回归](../../../apps/bento-server/internal/environment/destruction_integration_test.go)另验证真实 CSI 回执重投的去重键。历史提交 `a1ac4ff` 的测试曾以模拟计量信号验证容量去重键稳定。此次联合验证全程保持容量待确认，仅据此证明未提前确认容量回收。

## P03 剩余条件

BEN-10-04 保持「部分实现／受阻」。整行要求实际回收后更新在线容量，并单独记录备份保留和到期结果。A 线已为隔离 HostPath 持久记录原卷分配释放。核准的生产容量计量、备份保留与到期回执、生产 CSI 和目标部署仍缺整组证据。

### 2026-12-12 A 线容量回执回归

提交 `fa195a73165f6fa2e5f1f3cdb9ace053ba467845` 在 A 线真实 PostgreSQL 上通过 `TestDestructionRequestHTTP`。模拟首次提交回执丢失，后续依次观测在线删除、CSI 和迟到的容量回执。同一运营查询按证据推进，确认后工作器不再调用 Provider，原请求重投回读完全相同的结果，备份维持待确认。回执校验拒绝错 CSI 事件、超窗、缺原删除证据及不支持的计量口径。

A 线 K3s 和 HostPath 上通过 `TestKubernetesDestroyWithLocalCSI`（43.71 秒）。实际 CSI 删除完成后读取原卷容量回执，重复对账保持相同容量键和事件，未额外提交删除。原卷同名替换后拒绝操作，替换 PVC/PV 仍绑定，对照账号读回原文件。测试专用命名空间 `bento-destruction-test-a-capacity` 使用 `Immediate`、`Delete` 的 `bento-destroy-rwop` 存储类。完整浏览器联验和归档见 [BEN-10-01 A 线证据](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#2026-12-12-a-线原卷容量回收联验)。

## 历史验收记录

历史 Provider 对账使用[销毁 Provider 回归入口](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#历史验收记录)。

2026-12-09，基于 `8338168` 的 [删除对账测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在隔离 K3s v1.34.1 与 CSI HostPath v1.17.1 通过。TLS 代理分别在请求转发前和收到真实 Kubernetes DELETE 成功响应后断开，重试保持原操作和 UID，删除中及对象消失后未再发起 DELETE。原 PVC/PV 消失但后端观测超时时保持待确认。原数据目录缺失和 CSI DeleteVolume 成功分别确认在线删除和存储资源回收。同名新卷与第二账号文件保留。模拟计量证据验证重复对账的容量去重键一致，实际入账、容量计量、备份和目标环境待验。

2026-12-09，基于 `ef319c6` 的 [原卷回收回执测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在隔离 K3s v1.34.1 和 CSI HostPath v1.17.1 通过。按原销毁操作的证据起点、PV UID 和 CSI VolumeHandle 核对实际删除事件与成功的 DeleteVolume 响应。缺失、迟到或错卷的回执保持待确认，同一真实回执重投得到相同去重键。在线目录移除与 CSI 资源回收已分别确认。HostPath 的 GetCapacity 提供配置上限或按存储类型汇总的模拟容量，无法测定原卷释放的实际容量，平台容量继续待确认。目标驱动、账务入账和备份待验。[HostPath v1.17.1 实现](https://github.com/kubernetes-csi/csi-driver-host-path/blob/v1.17.1/pkg/hostpath/controllerserver.go#L356-L385)

2026-12-11，C 线在实际 Bento Server HTTPS 入口、持久工作器、PostgreSQL 与隔离 K3s／CSI 上完成 BEN-10-04 的删除异常对账联验。未转发、回执丢失和后端观测超时均继续锁定原绑定。在线处置和 CSI 回收分别推进，重投仍指向原操作，同名新卷及邻居数据保留。整行仍缺实际容量入账及备份保留和到期回执，目标 P03 保持受阻。
