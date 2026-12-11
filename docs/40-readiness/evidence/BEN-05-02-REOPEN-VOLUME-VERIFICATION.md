# BEN-05-02 重开原卷验证

## 环境与验收范围

- 起始提交 `9cffe836777695eb0bccd352b487011bedd60ff3`。C 线 `codex/ben-05-02` 使用独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11。集群只有一个节点。
- [验收测试](../../../apps/bento-server/internal/workspace/reopen_kubernetes_test.go)挂载 Server 的实际 Workspace HTTP handler、Gateway access handler、PostgreSQL 存储和 Kubernetes Provider。会话身份由测试固定，文件由测试容器内写入和读回。测试按持久化的计划时间调用生产关停与重开 worker 的单次推进方法。
- A04 目标环境仍需核对实际 CSI、部署身份、原生 DSH 浏览器文件路径以及不删除原卷的故障恢复过程。[A04 验收要求](../../10-requirements/BENTO-REQUIREMENTS.md#生产上线验收)

## 复验

1. 在独占 Docker 节点 `bento-c-ben0502` 中启动 K3s，通过回环发布 API 端口并配置 `default` context。应用[控制器清单](../../../deploy/kubernetes/controller/kustomization.yaml)，创建 `bento-c-ben0502` 和 `bento-c-ben0502-evidence`。本次在独占节点容器内执行 `mount --make-rshared /` 启用挂载传播。使用 HostPath CSI 的 `default/csi-hostpathplugin-0`，保留 HostPath v1.17.1、attacher v4.8.0、provisioner v5.2.0 和 node-driver-registrar v2.13.0，应用 attacher 和 provisioner 同版本上游 RBAC 后确认节点已注册该驱动。创建 `bento-c-ben0502-rwop` StorageClass，选择 `hostpath.csi.k8s.io`、`Immediate` 和 `Retain`。
2. 用[验收应用 Dockerfile](../../../scripts/acceptance/fixtures/ben-02-03/Dockerfile)构建并导入 `bento-c-ben0502-fixture:1`。编译匹配节点架构的[节点观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)，放在节点容器的 `/tmp/bento-c-fence`。隔离观察器从节点 kubeconfig 核对原 CRI 与 CSI 卸载并发布回执。
3. 为同一 API 配置另一份 kubeconfig，使用工作负载命名空间内的短期 ServiceAccount token。授权读取 Sandbox，核对 `auth can-i get pvc` 返回 `no`。实际管理员观测持续使用原 kubeconfig。启动专用 PostgreSQL，测试会自行创建并清理独立 schema。
4. 运行以下命令。每次完整重跑使用全新的独占集群或已清理的测试资源。其他独占节点通过 `BENTO_REOPEN_TEST_NODE` 指定容器名、节点名和工作负载命名空间，并使用同名前缀的镜像、回执命名空间和 StorageClass。

```sh
BENTO_REOPEN_TEST_KUBECONFIG=<正常配置路径> \
BENTO_REOPEN_TEST_RESTRICTED_KUBECONFIG=<限权配置路径> \
BENTO_WORKSPACE_TEST_DATABASE_URL=<隔离数据库连接串> \
go -C apps/bento-server test ./internal/workspace \
  -run '^TestReopenOriginalVolumeKubernetesHTTP$' -count=1 -v
```

## 验收边界

Provider 原卷不可观测阶段使用真实 Kubernetes API 的 PVC GET `Forbidden`，由于管理员观测一直可用，可分别核对 PVC/PV 仍存在且 UID 一致。本阶段保留原 PVC/PV 和底层字节，未执行删除或实际 CSI 挂载失败注入。Provider 对缺卷和同名替换卷的既有拒绝证据见[独立测试](../../../apps/bento-server/internal/environment/stop_integration_test.go)。

Server 绑定不符阶段以替身返回归属一致的就绪观测，分别报告不同卷和不同挂载卷。两次均通过同一重开操作推进，真实 Kubernetes 资源由管理员独立观察。恢复阶段切回正常 Provider，由真实 CSI 重新挂载原卷。

## 2026-12-11 执行结果

| 步骤                                          | 实际结果                                                                                                                                                                                  |
| --------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 打开、写入测试文件并释放                      | 初始 access 返回 HTTP 200。释放操作成功，节点回执来源 `k3s-cri/hostpath-csi`，`RuntimeStopped` 和 `StorageFenced` 均为 true。确认原 Pod 消失、原卷保留。                                  |
| 从默认 Workspace 入口重开，限权身份读取原 PVC | 重开返回 HTTP 202，原 PVC GET 返回 `Forbidden`。摘要保持 `released`，无 AppURL，access 返回 HTTP 404。Kubernetes 中只有原 PVC、原 PV，未创建新 Pod。                                      |
| 注入错卷与错挂载观测                          | 两次均未发布新绑定。摘要保持 `released`、无 AppURL，access 返回 HTTP 404。原 Pod 仍未重建，PVC/PV 清单及 UID 不变。                                                                       |
| 重投与恢复                                    | 三次不确定观测后，同键返回相同操作及 `pending_confirmation`，竞争键返回 HTTP 409。恢复后同键仍返回原操作，状态为 `succeeded`。摘要变为 `ready`、access 返回 HTTP 200，新 Pod 引用原 PVC。 |
| 基础回归                                      | 新联验 `PASS`（87.23 秒）。独立 PostgreSQL 上既有 `TestReopenReservesAndPublishesOriginalVolume` 的 stop/release 两条路径均通过。                                                         |

| 核对项               | 实际值                                                                                                                                           |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| Workspace            | `288cd54d-cda4-4446-a9b3-3eb4e14530d5`                                                                                                           |
| 释放操作             | `5b4ee562-6be9-40df-a7a0-8b3fdaaf05b8`                                                                                                           |
| 重开操作             | `fb9a1427-ef9c-47d2-aa31-0296b68b66c9`                                                                                                           |
| 重开预留代次         | `88b3fad9-4c7c-4647-8654-2e43aecebce4`                                                                                                           |
| 原 PVC/PV UID        | `0501b23d-07d6-44c8-9040-e236d0f307e8` / `ffb0a08d-48d3-4c58-9144-0b2ef3f42ffd`                                                                  |
| Pod UID              | `a0060c73-4352-4ffd-aeef-832b3c6573c2` → `e24191bf-8e88-4ef8-b0f3-ca9d0e165db9`                                                                  |
| 绑定版本             | `9ffd427e-5b1e-4507-8989-c76738014154` → `9ffd427e-5b1e-4507-8989-c76738014154/364da058630fb1296b4120cbdc9c1c7a7028c05e944be28e412ab9b067e5e229` |
| 同路径与前后 SHA-256 | `/workspace/reopen-proof.txt` · `5bef8b869f48220c7763d8092fb90056499126252ce3189921ccf24767f6d0d9`                                               |

## server-007 独占复跑

2026-12-11 10:43:33（北京时间），在 `server-007` 的 C 线目录 `/home/ser-zj/bento-dev/bento-l4/ben0502` 启动正式复跑。`scenario.log` 首两行记录启动时间、主机、资源和实际 Go 测试入口。节点与命名空间为 `bento-l4-ben0502`，PostgreSQL 容器为 `bento-l4-ben0502-db`。环境为 Linux amd64，K3s、Agent Sandbox、HostPath CSI 和 PostgreSQL 版本与本机验收相同。镜像在本机拉取后导入独占 K3s。

```text
BEN-05-02 start=2026-12-11T10:43:33+08:00 host=server-007 node=bento-l4-ben0502 postgres=bento-l4-ben0502-db
=== RUN   TestReopenOriginalVolumeKubernetesHTTP
--- PASS: TestReopenOriginalVolumeKubernetesHTTP (76.49s)
```

以 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go -C apps/bento-server test -c -o <产物路径> ./internal/workspace` 生成并上传验收二进制。两端 SHA-256 均为 `7d2f06a6b8c201e36e8a6e8c956c9285a059b2f330cf67f2bcf97ff3c1f1060c`。远端设置上节环境变量和 `BENTO_REOPEN_TEST_NODE=bento-l4-ben0502`，执行 `./workspace.test -test.run '^TestReopenOriginalVolumeKubernetesHTTP$' -test.count=1 -test.v`。首次启动因 Kubernetes CLI 的 stderr 警告干扰节点名校验而在发起 Workspace 请求前退出。正式复跑读取 stdout 并在错误时保留 stderr。

| 核对项               | 实际值                                                                                                                                           |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| Workspace            | `0e2a4e7c-5633-4cda-8214-58c8757f58ed`                                                                                                           |
| 释放操作             | `69aa3d79-6173-4d0d-acb0-6943990b83a8`                                                                                                           |
| 重开操作及预留代次   | `4d7e05c0-c576-425c-8460-58dcd60c4bfd` / `01274693-f66e-4c21-9146-1fa5b92719d5`                                                                  |
| 原 PVC/PV UID        | `f72650aa-f869-4880-93e4-4487e3282a25` / `663ff74e-bae3-4f73-8f94-0d8a7a55ca70`                                                                  |
| Pod UID              | `9d47f588-94f9-44d7-bdd4-cb4b699ba518` → `09f195d2-3416-4aa9-8e64-03b0b813c666`                                                                  |
| 绑定版本             | `44d56278-e899-4db4-a03b-fbd67af83723` → `44d56278-e899-4db4-a03b-fbd67af83723/ce2a86b7067899cc465c810bfd2de7ee3d06e219e8f5474fc0224525a122a154` |
| 同路径与前后 SHA-256 | `/workspace/reopen-proof.txt` · `7f8abba1851797673cd5cea5b748f07d1c6196d26dfc7c3016258c3a105bd833`                                               |

PVC GET 被拒绝与两次错绑观测均通过同一操作重投，保持待确认且 access 为 HTTP 404。Kubernetes 保留原 PVC/PV 且未创建写入 Pod。恢复后同一操作完成，access 为 HTTP 200。

## 历史验收记录

历史 Provider 重开使用[Provider 回归入口](BEN-04-01-STOP-REOPEN-VERIFICATION.md#历史验收记录)。

2026-12-09，基于 `89f47e3` 的 Kubernetes 重开候选改动通过[隔离验收](../../../apps/bento-server/internal/environment/stop_integration_test.go)。K3s v1.34.1、Agent Sandbox v1.0.10 与 CSI HostPath v1.17.1 上，先确认旧写入端停止，再用同一预留重开，获得新 Pod UID 和绑定版本，原 PVC/PV 与原路径的测试文件 SHA-256 不变。重试复用新绑定；缺卷、同名替换卷和旧证据不匹配均保持关闭。测试文件由容器内写入，目标 CSI、HTTP 生命周期装配和原生 DSH 浏览器 PDF 路径仍待验证。

2026-12-11，BEN-05-02 通过隔离 Kubernetes、PostgreSQL 和 Server HTTP 重开验收。原卷暂不可观测或 Server 收到错绑观测时，重开保持待确认且 Gateway 不签发入口。同键重投沿用原操作，恢复后新写入端挂载原 PVC/PV 并读回同路径同摘要文件。A04 目标环境仍受阻。
