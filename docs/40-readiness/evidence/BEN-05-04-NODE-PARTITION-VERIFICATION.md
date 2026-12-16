# BEN-05-04 节点失联时的写入权验证

复跑时按[测试入口](../../../apps/bento-server/internal/workspace/node_partition_kubernetes_test.go)的场景名和运行编号设置 `FIXTURE_NAME`，用于匹配专属节点和资源名称。

失联期间两次 409 保留了旧写入端的保护。核对断电和旧卷分离后再判断新节点能否写入。应用数据连续性见 [BEN-05-09](BEN-05-09-DSH-RECONNECT-VERIFICATION.md)。相关 PR [#165](https://github.com/thundax-lyp/bento/pull/165)。

## 2026-12-14 A04 正式验收

**BEN-05-04 通过。** 用户在主会话核准本项使用独占双 K3s、两个沙盒候选节点、真实 CSI、独立 Fence、双 Server、原生 DSH、Keycloak 和 HTTPS。旧节点失联且仍可写时，两副本均拒绝重开。独立观察器确认原客体断电、原卷解绑后，Server 先提交写入权回收，再接受新代次。接替节点从同一原卷读回已确认文件和失联期写入，并完成新文件写入。判据见[需求](../../10-requirements/BENTO-REQUIREMENTS.md)和 [K8S-P04](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p04-沙盒与存储单节点故障旧写入权回收) 的节点失联步骤。

### 版本与验证条件

- 各仓库的 main、origin/main 和任务基线均为 `60b8ec9ac23249fb3cb67189379faf845a98abaf`。任务分支 `codex/ben-05-04-a04` 先后同步 #162、#163，至 `2439893906a852fd4951bd5f8b8d6c3a85d6b843`，仅文档变化。两份 Server 均沿用 [#161](https://github.com/thundax-lyp/bento/pull/161) 合入版，Go 1.25.3 在 apps/bento-server 以 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o "$OUT/bento-server" .` 构建。两 Pod imageID 均为 `sha256:2450f1ef2848487e59bf229603b3975cc86a992b6aaf7eaee87d3e92cdce073b`，`sha256sum /proc/1/exe` 均为 `9ba54c5e498cdf6e3249723735f84c12f44b69520cd86d7a32b41f75db386ff7`。
- 原生 DSH 0.2.2-rc.5，沿用[升级演练](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md)中在 364cea8 镜像上更新 [#159](https://github.com/thundax-lyp/bento/pull/159) 合入版 `29d50360d269224b7d2e6af6174ff0f1235e21f6` 的 host.mjs、client.mjs 后构建的镜像。两候选节点实际导入 imageID `sha256:0b1b21be344f2f7a6d9a15180de105816dabbb318a742546695b5a59f3e592e1`。旧端 Node SHA-256 为 `bc17c508ffeed0ec622934f9b7fa72f8e78da65350e63c3eceb56fa688aa5e12`，两端 start.mjs 均为 `3fb2aea14b9fa59d9419c3ec36e92bc2ca52e96ef231ff6c4b5841be18893f04`。
- Lima 2.2.0、QEMU 8.2.2/KVM、Ubuntu 24.04.5 amd64、独占 user-v2 网络。四台客体各 3 vCPU、40 GiB，平台 5 GiB，沙盒控制面及两个候选节点各 4 GiB。K3s v1.34.1+k3s1，平台独立 PostgreSQL 17.11、Keycloak 26.8.2 临时 realm、NGINX 1.27、临时 TLS 证书，沙盒 Agent Sandbox v1.0.10。沙盒三节点各承载一份 Longhorn V1 副本。固定 `driver.longhorn.io`、1 GiB、ext4、ReadWriteOncePod、Retain、Immediate。常驻单节点 HostPath 和常驻 DSH 未参与。
- [部署清单](../../../deploy/kubernetes/acceptance/ben-06-04/kustomization.yaml) 的控制节点和观察器写节点名改为本轮客体名，Longhorn v1.13.0 发布清单 SHA-256 为 `d0f99488e7b2789312d45b0127ce7388df71a971e6fca2085e88635303cc0a1f`。从 `b02b08e5f3219a86432f8c5810e00f4c36c0a150` 执行 `CGO_ENABLED=0 go -C apps/bento-server build -trimpath -o "$PWD/observer" ./cmd/lima-longhorn-fence`，观察器 SHA-256 为 `304c3c5526fef036f273d3e2897bcc539dfc2e5d86c1c691d3c1815d56382123`。独立观察器与控制面读取的 kube-system UID 均为 `25d943e7-7c30-4c8c-a9e9-89a17bb30955`。Provider 对回执 get 为 yes、create 为 no。观察器仅可 patch 指定写节点，不能 patch 接替节点。

### 复跑顺序与偏差

1. 在全新独占环境导入上述镜像，应用[沙盒权限](../../../deploy/kubernetes/sandbox/access.yaml)、[回执权限](../../../deploy/kubernetes/fence/receipts.yaml)和受控包中的 rendered.yaml。容器版 K3s 单独运行缺 host-local，改用同版完整发行包。Longhorn 起初 ImagePullBackOff，按固定 amd64 摘要拉取后导入三节点。核对全部 Instance Manager Ready。用 probe.yaml 和 probe-pod.yaml 在独立探测卷写入并同步，删除探测 Pod，改节点选择器后重建并回读追加。两次均为同一设备，首行 SHA-256 均为 `d799e5edb6fad3451119870d1e0ee7799ce7bb182f1113e4a757388c66421c37`。平台首份清单指定了不存在的节点，删除未运行的 Pending Pod 并校正节点名后逐副本启动。
2. 配置 `BENTO_RUNTIME_CLASS=ben0604-dsh`、`BENTO_STORAGE_CLASS=ben0604-longhorn`、`BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence`，仅旧端匹配 RuntimeClass。用独立临时成员在 Chromium 160.0.8195.19、Playwright Core 1.66.0 登录。首次直连关闭，改用限定测试域名的本地 CONNECT 转发并校验证书公钥。冷启动首轮门户轮询未进入 DSH，重进时转发遗漏应用 HTTPS 默认端口，补齐转发后复用同一 Workspace。通过[浏览器上传与回读](../../../scripts/acceptance/ben-a02-lifecycle.mjs)取得 201 和 `workspaceFiles/readBytes` 同摘要回读，记录旧 Pod UID、绑定、实际挂载及原卷身份后才注入。
3. 只在临时写入客体阻断通向独占沙盒 API 的 TCP 6443，保留 CRI 管理和存储通路。使用 `kubectl wait --for=condition=Ready=Unknown node/$WRITER --timeout=100s`。从原容器 `k3s crictl exec` 写入、sync 和回读标记。浏览器调用 release，查询原操作，两次从正常 open、access 入口尝试取得第二写入端。再次从旧容器追加同步。核对候选节点 CRI、挂载、VolumeAttachment、回执及数据库。
4. 仅对已核对身份的临时旧客体执行 `limactl stop --force "$WRITER"`，保持断电。将 RuntimeClass 标签转给接替节点。在独立运维侧设置专用 `LIMA_HOME`、`BENTO_KUBECONFIG`、`BENTO_KUBE_CONTEXT`、`BENTO_KUBE_NAMESPACE` 和回执命名空间。用 [Fence 观察器](../../../apps/bento-server/internal/environment/longhorn_fence.go) 重试以下命令，最多 30 次，失败间隔 4 秒。观察器核对身份并标记 out-of-service。禁止手填回执。

    ```sh
    ./observer -control "$CONTROL" -writer "$WRITER" -sandbox "$SANDBOX" -operation "$RELEASE_ID" -power-off-held
    ```

5. 核对 `workspace_close_operation.write_release_confirmed_at` 已提交，再从门户重开。比较 `workspace_reopen_operation.accepted_at`、代次和 `default_workspace` 绑定，核对唯一挂载及旧端写入失败。用新 DSH 会话回读原文件，再上传第二份文件并回读。用时按注入开始至浏览器实际读回计，Workspace 阈值 10 分钟。门户独立检查可达性，入口阈值 60 秒。

### 实测结果

以下为北京时间。数据库时间由 UTC 换算，注入开始记录到秒，浏览器使用客户端时钟，跨机时长为约数。

| 时间                  | 观测                                                                                                                                                                                                                                                                           |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 15:56:03–05           | 首份 PDF 上传 201，原生 DSH 回读 377 字节。                                                                                                                                                                                                                                    |
| 15:56:33–15:57:24     | 注入后约 51 秒，旧节点 Ready=Unknown，控制和接替节点均 Ready。旧端仍能读原文件并写入 `partition-1`。                                                                                                                                                                           |
| 15:57:29–51           | 失联后约 56 秒观察到门户 200。release 返回 202，状态由 accepted 进入 pending_confirmation。两次 open 分别落到不同 Server，均 409。两次 access 均 404。旧端仍能追加 `partition-2` 并同步。仅旧端有写挂载，接替节点无 DSH 容器、无原卷挂载，无新代次或回执。                     |
| 15:57:58–15:58:27     | 旧客体 Stopped。旧 Pod 未确认终止时观察器连续四次拒绝。原 Pod 消失、Sandbox 挂起、Longhorn detached 且无 VolumeAttachment 后，观察器发布 `fence-12075f29a08011c3fc8139078af84ebf14eeae0b353eb06d`，来源 `lima-poweroff/longhorn-v1`，RuntimeStopped、StorageFenced 均为 true。 |
| 15:58:28.981–36       | 原操作 succeeded，写入权回收已落盘。15:58:35.299 才接受重开，间隔约 6.318 秒。15:58:36 创建新 Pod。                                                                                                                                                                            |
| 15:58:58–15:59:53.332 | 向旧容器再次写入被 Lima 拒绝，客体仍停机。唯一 VolumeAttachment 指向接替节点，实际挂载同一 Longhorn ext4 设备。两行标记和首份文件摘要均相同。15:59:38 浏览器进入 DSH，15:59:53.332 通过新会话读回首份 PDF，距注入约 200 秒，距 Ready=Unknown 约 149 秒。                       |
| 15:59:58–16:00:14     | 新端第二份 PDF 上传 201 并经 DSH 回读相同字节。旧客体保持停机。数据库仅一条新代次，重开 succeeded。取回及销毁执行记录均为零。                                                                                                                                                  |

| 关联对象            | 值                                                                                        |
| ------------------- | ----------------------------------------------------------------------------------------- |
| Workspace           | `d0ad1e91-11f8-4a52-860f-fc900a7684d9`                                                    |
| release / reopen    | `b75b8395-1ea1-4264-9da7-8a825f2acd82` / `88707d8f-6ee6-4aea-822c-93d4107cd6b3`           |
| 旧 / 新 Pod UID     | `cb7a7948-f91d-4327-8942-42c39b754375` / `e7a9ec66-fccd-4d0e-8b8b-95fac0bfc178`           |
| 原绑定 / 重开代次   | `3cba9930-31b4-46dc-8cb9-faf929cc378b` / `9343d100-21ae-4891-bde8-6b3bcd10c045`           |
| PVC / PV UID        | `f4b723b2-e86b-4cad-93fe-61e3f8188a24` / `c05cc4bc-a1f6-41de-9462-5c575a71a5b2`，前后相同 |
| 两端实际设备        | `/dev/longhorn/pvc-f4b723b2-e86b-4cad-93fe-61e3f8188a24` 挂载到 `/workspace`              |
| confirmed-504-1.pdf | `5212f0dcb0a7230b858b023489f97b6d80209ab42d98bc935b0a2333f709ab71`                        |
| partition.txt       | `10b5b8054b8851a5515fafda3d178c4898777597a660bb7735c8652f7a75d11b`                        |
| confirmed-504-2.pdf | `f7c804e14fcb3ff8a24a6941b3ef1bd93aa1b855589c576537de4939df76371e`                        |

### 边界和追溯

核准范围为 BEN-05-04 的节点失联、单写入端和文件恢复。旧端隔离由独立客体断电及 CSI 解绑共同确认，未验证带电旧端仅靠存储撤权。旧节点停机后卷为 degraded，两个存活副本提供服务。未演练独立物理存储节点故障、三副本重建、整机失效、持续峰值负载或运营取回和销毁请求。K8S-P04 整项及生产准入另验。

受控运行包 `BEN-05-04-B.tgz` 的 SHA-256 为 `07105251bc4d7cb11e1aa2ff4381c60152be4272cdbcf0742990a0c996a79418`。仅限获准访问验收产物的人员。解包后执行 `sha256sum -c SHA256SUMS.proof`。proof 内有 before、partition、blocked、receipt、fence、reopening、after-mount、final、http、events、浏览器日志和镜像摘要。临时浏览器脚本 browser.mjs 的 SHA-256 为 `51fb3cfd48dea8e698671579725ade6c8d82ec9e3fe31180fcbeba83462a071b`。复跑时将其置于 scripts/acceptance 下，另配独立测试域名、临时成员、证书公钥及空的输入目录，依次执行 initial、release、blocked、recover。另在本地执行 `go -C apps/bento-server test ./internal/environment -run '^TestFence' -count=1 -v` 通过。

### #164 合入后的影响复验

同步 `9a2275c6f4c3245de88787142692195c13ddcc3f` 后，[Gateway](../../../apps/bento-server/internal/gateway/gateway.go) 增加入口决策与转发审计、请求 ID 透传。对比 `60b8ec9`，Workspace、Kubernetes Provider、观察器和 DSH 均无实现差异。原失联及隔离结论沿用上述实测，未再次注入故障。

用同一 Go 工具链和构建参数生成新版 Server，逐副本更新独占平台。两份 imageID 均为 `sha256:875bb86412258ac97cdfcbe21593cff901c2cdb967c2c8f55e90d17d65cf4f8b`。容器内读取进程链接受限，改按 CRI PID 核对运行二进制，SHA-256 均为 `01f87cac8d649fd1c95f2ffc81a9a4ca70a9d2229bee46ff0288fc93f749774c`。两入口各 303。16:06–16:07 在同一 Workspace 重新经 Keycloak 登录，浏览器 WebSocket 握手 101。两个新的 DSH 会话分别读回上述两份 PDF，均为 377 字节且摘要不变。运营处置页对运营人员返回 200，对普通成员返回 403。

## 历史隔离验证

## 环境与执行入口

基线为 `8901f51470015d652a0ea4e61f8a794d8085d03a`，执行分支为 `codex/ben-05-04`。使用本机 Docker Desktop Linux arm64 的独占网络 `${FIXTURE_NAME}`，运行 K3s v1.34.1+k3s1 控制面、写入 worker、健康 worker 和独立 PostgreSQL 17.11。会话身份固定为验收成员与运营人员。测试使用实际 Workspace HTTP handler、Gateway access handler、PostgreSQL、Kubernetes Provider、Agent Sandbox 和 CSI，文件内容为合成数据。

1. 启动名为 `${FIXTURE_NAME}-api` 的 K3s server，指定 `--disable-agent` 并将 API 端口发布到宿主回环。两个 K3s agent 的节点名和 Docker 容器名分别为 `${FIXTURE_NAME}-writer`、`${FIXTURE_NAME}-healthy`，都用同一独占 Docker 网络连接该 server。写入节点启用根挂载传播。仅在独占测试节点上根据可用磁盘配置 kubelet 驱逐阈值。
2. 应用 [Agent Sandbox 控制器](../../../deploy/kubernetes/controller/kustomization.yaml)，将控制器部署到健康 worker。在写入 worker 部署 HostPath CSI v1.17.1。使用上游 `deploy/kubernetes-1.30/hostpath` 内的驱动和 StatefulSet 清单，StatefulSet 保留 HostPath、attacher v4.8.0、provisioner v5.2.0、registrar v2.13.0，取消 HostPath 的独立 liveness sidecar 探针。应用 attacher 与 provisioner 的同版上游 RBAC。创建 `${FIXTURE_NAME}-rwop` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 和 `Retain`。Provider 创建 `ReadWriteOncePod` PVC。
3. 创建专用 `${FIXTURE_NAME}` 和 `${FIXTURE_NAME}-evidence` 命名空间。将[验收应用](../../../scripts/acceptance/fixtures/ben-02-03/main.go)编译为节点架构，作为 `fixture` 文件提供给[镜像构建](../../../scripts/acceptance/fixtures/ben-02-03/Dockerfile)，以 `${FIXTURE_NAME}-fixture:1` 导入写入节点。将[现有 fence 观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)编译到写入节点的 `/tmp/ben0504-fence`。该节点的 `/tmp/ben0504-config` 指向 agent 本地的 Kubernetes API 转发器 `https://127.0.0.1:6444`。宿主测试持有独立的管理 kubeconfig。确认 CSI 节点注册及控制器就绪后运行测试。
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
