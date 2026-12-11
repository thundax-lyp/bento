# BEN-05-04 节点失联时的写入权验证

## 环境与执行入口

基线为 `8901f51470015d652a0ea4e61f8a794d8085d03a`，执行分支为 `codex/ben-05-04`。使用本机 Docker Desktop Linux arm64 的独占网络 `bento-a-ben0504`，运行 K3s v1.34.1+k3s1 控制面、写入 worker、健康 worker 和独立 PostgreSQL 17.11。会话身份固定为验收成员与运营人员。测试使用实际 Workspace HTTP handler、Gateway access handler、PostgreSQL、Kubernetes Provider、Agent Sandbox 和 CSI，文件内容为合成数据。

1. 启动名为 `bento-a-ben0504-api` 的 K3s server，指定 `--disable-agent` 并将 API 端口发布到宿主回环。两个 K3s agent 的节点名和 Docker 容器名分别为 `bento-a-ben0504-writer`、`bento-a-ben0504-healthy`，都用同一独占 Docker 网络连接该 server。写入节点启用根挂载传播。仅在独占测试节点上根据可用磁盘配置 kubelet 驱逐阈值。
2. 应用 [Agent Sandbox 控制器](../../../deploy/kubernetes/controller/kustomization.yaml)，将控制器部署到健康 worker。在写入 worker 部署 HostPath CSI v1.17.1。使用上游 `deploy/kubernetes-1.30/hostpath` 内的驱动和 StatefulSet 清单，StatefulSet 保留 HostPath、attacher v4.8.0、provisioner v5.2.0、registrar v2.13.0，取消 HostPath 的独立 liveness sidecar 探针。应用 attacher 与 provisioner 的同版上游 RBAC。创建 `bento-a-ben0504-rwop` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 和 `Retain`。Provider 创建 `ReadWriteOncePod` PVC。
3. 创建专用 `bento-a-ben0504` 和 `bento-a-ben0504-evidence` 命名空间。将[验收应用](../../../scripts/acceptance/fixtures/ben-02-03/main.go)编译为节点架构，作为 `fixture` 文件提供给[镜像构建](../../../scripts/acceptance/fixtures/ben-02-03/Dockerfile)，以 `bento-a-ben0504-fixture:1` 导入写入节点。将[现有 fence 观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)编译到写入节点的 `/tmp/ben0504-fence`。该节点的 `/tmp/ben0504-config` 指向 agent 本地的 Kubernetes API 转发器 `https://127.0.0.1:6444`。宿主测试持有独立的管理 kubeconfig。确认 CSI 节点注册及控制器就绪后运行测试。
4. 使用全新独占集群及 PostgreSQL 实例。测试建立独立数据库 schema。复跑前确保工作负载命名空间无旧 Pod 或 Job，证据命名空间无旧 fence 回执。测试结束后清理本轮 Docker 容器、网络、镜像和临时 kubeconfig。

```sh
BENTO_BEN0504_KUBECONFIG=<独占集群管理配置路径> \
BENTO_WORKSPACE_TEST_DATABASE_URL=<独占数据库连接串> \
go -C apps/bento-server test ./internal/workspace \
  -run '^TestNodePartitionSingleWriterKubernetesHTTP$' -count=1 -v
```

## 断言和边界

- [测试](../../../apps/bento-server/internal/workspace/node_partition_kubernetes_test.go)从实际 open 入口建立原绑定并写入文件。只在写入节点的网络命名空间丢弃发往独占 API 的 TCP 6443 流量。等待控制面将该节点标记为 `Ready=Unknown`，同时健康节点仍为 `Ready=True`。管理 API 持续可用。
- 从成员入口提交 release，按原 ID 查询及重投，核对 `pending_confirmation`、`closing`、无 AppURL 和重开 HTTP 409。以具备权限的运营身份对同一 Workspace 提交退出、销毁确认、实际销毁和取回，验证退出仍待确认，销毁及取回拒绝且没有执行记录。
- 在故障窗口通过 Docker 管理通道进入旧节点，使用 CRI 按原 Pod UID 定位旧容器，写入并同步原卷标记，再读回该标记。候选写入端从正常 Bento 重开入口申请。核对无新工作负载 Pod、原 PVC/PV UID 未变化、未产生 fence 回执。
- 恢复节点通信后，核对原操作收到匹配原 Pod、绑定、卷和关停请求的 CRI 停止与 CSI 卸载回执。在开放新写入端前独立确认旧容器已离开 CRI 运行列表、工作负载命名空间无 Pod。恢复成员资格后重开，核对唯一新 Pod 挂载原 PVC/PV，从相同路径读回相同摘要和故障期间的旧端写入标记，再在新端实际写入并确认旧端仍未运行。
- CSI HostPath 实验仅覆盖旧节点恢复后在原节点重挂。A04 仍需在核准目标环境验证真实故障域、选定 CSI 的隔离与跨节点重挂、运行时和存储回执、原生 DSH 文件访问及恢复时限。[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md)

## 2026-12-11 实测

正式复跑于北京时间 12:14 完成，场景用时 100.09 秒。首轮执行到故障期回执检查，因输出末尾换行误判，测试退出时移除了丢包规则。修正检查并清除首轮 Sandbox 后复跑通过。

| 阶段     | 查验结果                                                                                                                                                                                |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 节点失联 | 写入节点 `Ready=Unknown`，健康节点 `Ready=True`。关停同键重投沿用原操作，Gateway access 返回 404，重开、取回和销毁返回 409。                                                            |
| 旧端写入 | 通过节点本地 CRI 写入并读回原 Pod UID 标记。工作负载仍只有原 Pod，原 PVC/PV UID 不变，无 fence 回执、取回或销毁记录。                                                                   |
| 可信隔离 | 恢复节点通信后，观察器确认原容器停止及原卷 `NodeUnpublishVolume` 成功。回执来源为 `k3s-cri/hostpath-csi`，卸载时间为北京时间 12:13:33.559。重开前独立核对零工作负载 Pod、零旧运行容器。 |
| 唯一新端 | 重开成功后，唯一新 Pod 挂载原 PVC/PV，读出故障期间旧端写入的标记和同路径原文件，写入并读回新 Pod UID 标记。Gateway access 返回 200。                                                    |

| 对象             | 实测标识                                                                                                                 |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------ |
| Workspace        | `e7b9eb2c-4947-4061-ac7d-18ab9cf02d1e`                                                                                   |
| 关停、退出、重开 | `7836aaf7-1371-490a-a428-cf2ad5880f7a` / `b044712a-ba0b-4509-b758-eb77e56494c0` / `c8c30cd4-31a1-4807-a0a2-a24cebc0a0cb` |
| 旧 Pod、新 Pod   | `5bd273e1-699a-495b-9132-4571564131c2` → `4b36bbab-472b-433f-809e-948497c3a30e`                                          |
| 原 PVC/PV UID    | `81b4862a-6416-4002-b9ac-310cdbac4bce` / `1302a915-3444-4161-b683-75d0166205be`                                          |
| 同路径和 SHA-256 | `/workspace/partition-proof.txt` · `66f2027be5728beba9498a093c3a1cd1e0f8f5f5d06a774d97376b306b3f0d88`                    |

## 历史验收记录

2026-12-11，BEN-05-04 通过隔离双 worker Kubernetes、PostgreSQL 和 Server HTTP 联验。旧节点失联后仍可从本地 CRI 写原卷，关停保持待确认，重开、取回和销毁均被拒绝。恢复节点通信并确认 CRI 停止与 CSI 卸载后，唯一新 Pod 挂载原 PVC/PV，并从同路径读回相同摘要。A04 目标环境仍受阻。
