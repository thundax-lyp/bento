# BEN-04-02 停止或释放回执丢失

先做停止回执暂扣预执行，再交叉验证停止与释放、已收回与仍可写四种组合。正式结论取自第二轮。相关 PR [#146](https://github.com/thundax-lyp/bento/pull/146)、[#152](https://github.com/thundax-lyp/bento/pull/152)。

## 2026-12-14 正式验收

**BEN-04-02 通过。** 本次核准范围为 C 线 Kubernetes 双集群的停止和释放回执丢失，覆盖已停止但回执不可见、后端不可达且原实例仍可写两类故障。结论仅适用于本子场景，不代表 BEN-A04 或 K8S-P05 整组通过。

### 版本与环境

常驻 18084 的两个副本运行 `364cea8`，早于 #147 的路由刷新与跨副本长连接复核。历史 #146 只预执行了 stop 回执暂扣。本轮在受控主机的 l4 新建独立双集群，以 `f2a8ceb6ad9b4e3ac039156ea6020bc3bd01f71a` 全量重测四种组合。回填时同步的 #151 仅修改文档。

- Go 1.25.3 构建 Linux amd64 Server 和观察器。两个 Server 运行镜像 ID 均为 `sha256:c618305dab6815ba04a4c2f3802ff00856a0dbc3e42fddea0c08739621a9ac78`，容器内二进制摘要与构建产物一致。K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、Keycloak 26.8.2、原生 DSH 0.2.2-rc.5。
- Chrome 160.0.8195.19 通过回环代理和 SSH 转发到独立的 19084，仅信任本次测试证书的 SPKI 例外。测试成员 alice 在 `https://portal.ben0402.test:18084` 登录，进入 Workspace `65efafa1-f0e3-4f85-b55f-d5e532a377b6`。浏览器使用同源 API 关停、查询、重投和重开。独立 Nginx 选路并返回实际上游地址，A 为 `addr-04`，B 为 `addr-03`。

### 实测判据与结果

每轮在原 Pod 写入不同内容，核对卷内和 Pod 内文件。A 受理关停返回 202，原生 DSH 的 `/api/remote.mux` 已有 101 和双向数据帧，随后断开。旧会话返回 401，未兑换入口及申请新入口均返回 404。门户刷新后显示“正在确认 Workspace 停止”或“正在确认 Workspace 释放”，进入按钮禁用。B 以原键重投返回 202 和原操作 ID。两副本续查均为 `pending_confirmation`，摘要为 `closing` 且无应用地址，提前重开返回 409。

- 回执暂扣组在真实 CRI 停止和 CSI 卸载后，由专用观察器先向 `held` 发布。确认 `RuntimeStopped`、`StorageFenced` 均为真，Provider 读取的 `bento-fence` 中没有匹配回执，沙盒无 Pod。跨副本重投和拒绝重开后仍为零 Pod。
- 后端不可达组在提交前仅对新平台节点到本次沙盒 API 的目标地址设置不可达路由，持续到重投及拒绝重开后。两轮均从唯一旧 Pod 两次写入并读回 `/workspace/live`。release 期间额外从两个 Server 读取该 Pod，均返回 `no route to host`。恢复路径后等待真实停止及卸载，再按同样方式核对回执。
- 观察器向 `bento-fence` 发布与暂扣回执 Target 完全一致的证据后，B 回读原操作为 `succeeded`。数据库每个旧实例只有一条关停操作。B 重开、A 回读成功并就绪。连续监听记录为五次创建、四次删除，每个旧 Pod 删除后才出现下一个，未观察到第二写入端。四轮均复用原 RWOP PVC/PV UID `ea1cc40e-3dc6-4dbe-becd-73897763225d/8b4f16ab-8223-45a2-9e24-45e2e843bf8a`，卷句柄及各轮重开前后的 `/workspace/proof` SHA-256 一致。

| 操作与故障     | 原操作 ID                              | 重开操作 ID                            | Pod UID 前缀变化        | 文件 SHA-256 前缀 |
| -------------- | -------------------------------------- | -------------------------------------- | ----------------------- | ----------------- |
| stop 暂扣      | `f3439706-da0c-4902-85bf-1868e30f7194` | `0d2cb172-c151-40fa-acab-f66241e838c6` | `40ba41ed` → `1e4b9a06` | `713812247b58`    |
| release 暂扣   | `c3320c78-8509-4048-83e6-79be1965a51a` | `1d4f3af2-3d9a-44b5-89dc-d0d7cd4404f7` | `1e4b9a06` → `f134037e` | `711de88c327a`    |
| stop 不可达    | `cc79d9b4-adad-4dd7-9bbc-e0e704251026` | `2d0992ba-90b7-4229-87c4-91aae7406019` | `f134037e` → `cdfc8d55` | `28e65bd7802f`    |
| release 不可达 | `dcbcd6dc-655e-4e06-b323-7ddaecd49a74` | `9265f807-b45f-4c1c-91b3-8a646e2b2cfe` | `cdfc8d55` → `152d84f4` | `ca7644306501`    |

### 原件、复跑与清理

在受控主机的 `$RUN_ROOT/evidence/ben-04-02-f2a8ceb/` 执行 `sha256sum -c SHA256SUMS` 和 `node verify.mjs | diff - results.txt`。65 份原件校验通过，清单自身 SHA-256 为 `49df8d177c030c67dea492ee44567267432196eb3767c44515f9d54c38e678b7`。完整标识和摘要见 `results.txt`，请求、门户和回执见四组同名日志和 JSON，Pod 顺序及数据库见 `pods.log` 和 `final.txt`。附加连通性探针首次误用本地上下文，已用 Provider 配置复测，见 `normal.txt`、`offline.txt`、`restored.txt`。

按 `replay.md` 用新资源运行 `node formal.mjs`，参数依次为 `stop-hold`、`release-hold`、`stop-offline`、`release-offline`。本轮已清理独立容器、卷、网络、镜像和 19084 监听。常驻 18084 仍监听，两个原副本 Ready，两组原卷 Bound，见 `cleanup.log` 和 `base-after.txt`。

## 历史实验基线

验收阶段为 BEN-A04，变更基线为 `9ce2467`（#65）。实验使用隔离 Kubernetes 节点、卷、PostgreSQL 和测试连接。

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 [`d6a0a32c0a9e`](https://github.com/thundax-lyp/bento/commit/d6a0a32c0a9e0236edcb32ad0857f11d12ac3fb7)。其他轮次按各自记录。

## 关停待确认

- 门户收到回执或重新读取默认 Workspace 后，使用同一关停操作 ID 查询进度。摘要为 `closing` 时显示「正在确认」，禁止重开。读取原操作失败时保留该状态，刷新可继续查询。提交和摘要同时不可读时先禁用进入，刷新确认仍就绪后可按原幂等键重试。完成时回读 Workspace 摘要，再以当前状态决定能否重开。
- 关停受理后撤销 Gateway 路由可用性，断开已有连接并拒绝旧会话、未兑换入口和新入口。沿用持久关停操作、原绑定检查和 Provider 写入权回收证据。只有可信确认后，才允许另一次打开操作使用原卷。
- [PR #44 的隔离双集群验收](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-双集群-https-正常路径复测)覆盖正常释放、真实 DSH、WebSocket 和实际 CRI/CSI。本次实验故障验证沿用同一关停 Provider 及 HostPath 节点观察器。

## 隔离复跑

1. 在使用[测试配置](../../../apps/bento-server/internal/workspace/close_kubernetes_test.go)所需节点名的独占节点上准备 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1。按同一测试配置准备工作负载和回执命名空间、测试 StorageClass，provisioner 为 `hostpath.csi.k8s.io`，即时绑定。
2. 编译 [验收应用](../../../scripts/acceptance/fixtures/ben-02-03/main.go)和 [节点观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)。使用验收应用的 Dockerfile 构建并导入 `bento-ben0402-fixture:1`，观察器放在节点内 `<节点内观察器路径>`。观察器需可查询该节点的 CRI、CSI 日志及原 Sandbox，并可向证据命名空间发布 ConfigMap；Provider 需可读取该回执。
3. 将 `BENTO_CLOSE_TEST_KUBECONFIG` 指向本次实验隔离 K3s，`BENTO_WORKSPACE_TEST_DATABASE_URL` 指向独立 PostgreSQL 17（时区为 UTC）。使用全新命名空间执行下列检查。回收本次实验节点、卷、镜像、数据库及临时文件。

```sh
go -C apps/bento-server test -v -count=1 -run '^TestCloseUnknownKubernetesHTTP$' ./internal/workspace
node --test scripts/acceptance/ben-02-02-portal.test.mjs
```

| 注入点                | 验收断言                                                                                                                                                                                                |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 可信回执暂不可用      | 通过正常 stop API 接受关停，真实 CRI 停止、CSI 卸载。暂扣节点观察器回执，独立确认原 PVC 无 Pod 写入端。原操作为 `pending_confirmation`，同键重投指向同一操作，拒绝重开。恢复回执后原操作成功。          |
| Kubernetes API 不可达 | 通过正常 release API 受理后让 Provider 请求得到 HTTP 503。独立查询发现原 Pod 仍是唯一写入端，并可直接在原卷写文件。原操作保持待确认并拒绝重开。恢复 API 后继续原操作，真实 CRI/CSI 证据到达后确认关停。 |
| 两个场景的访问与恢复  | 关停时 Gateway 已有连接断开，原会话、未兑换入口及新入口被拒。确认后实际重开，核对唯一的新 Pod UID、原 PVC/PV UID、原文件 SHA-256，并可重新申请 Gateway 入口。                                           |

门户脚本使用 HTTP 替身复测丢失首次响应、刷新、原操作查询失败和恢复。K3s 联验使用真实 PostgreSQL、Workspace HTTP handler、Gateway、Kubernetes Provider、CRI 和 CSI。测试登录身份和 Gateway 应用响应使用替身。核准环境的完整联合验收仍受阻，需在核准部署上复跑两种故障并记录实际身份、入口、运行时和存储回执。

## 2026-12-10 实测记录

候选代码 `d6a0a32` 已同步 #66 和 #67。在本次实验 K3s v1.34.1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1（RWOP）及 PostgreSQL 17.11 上，两个子场景共用时 85.06 秒。CSI 已就绪后的完整运行通过。验证记录只包含操作、Pod、卷标识及文件摘要。

- **停止，可信回执暂扣（40.24 秒）**。原操作 `ad4ee30e-a799-4313-a436-8642602bc944`，原 Pod `3d543f9a-30a7-47d0-ad5c-9a63d90f6697`。可信观察器核实 CRI 停止与 CSI 卸载。回执暂扣期间零 Pod 写入端，重开返回 409。回执恢复后重开操作 `af6d6317-c2ce-4739-a973-48f059fdb6e8` 创建唯一新 Pod `d32866a5-5495-4cae-81e9-2b76501fa3a2`。PVC/PV UID 为 `8c036a16-8c10-4682-8230-e2d2ecad1d20/736e1fad-7b15-4633-aae2-8a4b8f20b7f3`。文件 SHA-256 为 `44ae160d44b5682199aea16dee9fc70df55713a207bd8d773afc96e392c44971`。
- **释放，Provider 遇到 HTTP 503（44.82 秒）**。原操作 `b24707c2-3665-4a45-9362-b81b53aeebef`，原 Pod `a9d412d4-eb4c-48c2-b685-d2be59aa1c01` 仍为唯一写入端，直接写入原卷成功。恢复 API、确认旧端实际停止与 CSI 卸载后，重开操作 `ddbefd30-af10-49f9-9a6d-1d05d1e34294` 创建唯一新 Pod `888671a3-2776-4dd7-ad27-9021fbadaee7`。PVC/PV UID 为 `167a97ff-6702-4798-8b63-8e684cb8d7de/1290c09c-e020-43a5-9b01-f7ce4f4a2cca`。文件 SHA-256 为 `53595ea6a824526112823e1c93eb3759b0dfd89cac674d0481b668e48d714a20`。
- **连接**。两个场景均观察到 Gateway 原有 HTTP 代理连接因关停受理而取消。旧会话返回 401，未兑换入口和新入口返回 404。重开后可再次申请入口。
- **回归**。`npm run check` 和 13 项门户测试通过。UTC DSN 下启用 PostgreSQL 的全量 race 测试遇到已在 `9ce2467` 复现的 `TestAdmissionHTTP/WorkspaceDisposition` Provider 调用计数断言失败。同一 replacement Workspace 和分配键到达 Provider 两次，仍只观察到同一替换分配身份。跳过该子场景后全量 race 通过。

## 历史验收记录

BEN-04-02 的门户可在回执丢失或刷新后回读原关停操作。关停待确认时拒绝访问与重开，可信写入权回收后才允许使用原卷重开。核准目标仍待完整联合验收。

## 2026-12-14 双副本 stop 回执暂扣预执行

本轮仅补测 BEN-04-02 / BEN-A04、K8S-P05 的 stop 分支。未取得目标核准，仍属隔离预执行。未复测 release、Provider 不可达或旧实例仍运行分支。

在受控主机的 l4 从干净基线 `969f0f192fb44e2d93c2a545a7211964a7e8bfe9` 用 Go 1.25.3 构建 Linux amd64 Server 和节点观察器。两套 K3s v1.34.1+k3s1 使用 Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11 和 Keycloak 26.8.2。两个 Server 运行镜像 ID 均为 `sha256:22572ea578721c4482024d7e20909fb94e19e2a123c8fe51d84eb61be8be72b0`，容器内二进制摘要与构建结果一致。Chrome 160.0.8195.19 通过测试证书 SPKI 例外访问 `https://portal.ben0402.test:18084`，以测试成员 alice 登录，门户进入原生 DSH 0.2.2-rc.5。关停和重开通过浏览器同源 API 执行，隔离 Nginx 按请求头选副本并回传上游地址。

1. 副本 A（`addr-06`）受理 stop 返回 202。原生 `/api/remote.mux` 连接从 101、收发帧到断开。观察器将真实回执先发布到独立的 `held` 命名空间，02:40:35 UTC 已观察到 `RuntimeStopped=true` 和 `StorageFenced=true`。此时 `bento-fence` 无匹配回执，沙盒命名空间无 Pod。
2. 副本 B（`addr-05`）以原键 `efbc8138-05a0-480c-9ee0-515952e86740` 重投返回 202。两副本回读同一操作 `1b388b9d-cf2b-4ce5-b692-541d915a64f3` 为 `pending_confirmation`，摘要为 `closing` 且指向原操作。首次提前重开返回空体 409，探针解析 JSON 中断。修正探针后重新登录，沿用原键和原操作复核，再次得到 409。发布前仍为零 Pod，未观察到第二写入端。
3. 02:41:08 UTC 同一观察器重新观测并向 `bento-fence` 发布回执，两份回执的 Target 完全一致。数据库仅一条关停操作，副本 B 回读原操作为 `succeeded`。重开操作 `18752ca3-0a4b-4a2d-ae67-d49584583af8` 受理后，副本 A 回读就绪。唯一 Pod 从 `88ab9382-e8a5-465b-87b8-872995d857e4` 换为 `a544236d-786c-4fe0-9c4b-ef91509fc219`，RWOP PVC/PV UID 保持 `ecabf70e-9f48-4236-8e8d-517f5ed40e87/ae94be66-a648-45a3-b354-2fc98446a698`。两端读取 `/workspace/proof` 的 SHA-256 均为 `ca6f79c117676813fee15011fbd5241dbae11955a46b57c1cb07d177e230cfc4`。

原件位于受控主机的 `$RUN_ROOT/evidence/ben-04-02-969f0f1/`。先运行 `sha256sum -c SHA256SUMS`，清单自身 SHA-256 为 `c5fcc1ea5a808ef4bd25d5c29ae12caf2a5d00b808b1ed461c9349e67a77854a`。按 `replay.md` 在新隔离资源复跑，核对 `run.log`、`continue.log`、`ingress.txt`、`hold.json`、`publish.json` 和 `final.txt`。首次冷启动等待超时后重新进入门户。上文独立 Go 测试本轮因未配置专用集群跳过。清理前核验双集群 UID 和网络成员，清理后回读确认本轮容器、卷、镜像、网络和 18084 监听均已释放，见 `cleanup.log`。
