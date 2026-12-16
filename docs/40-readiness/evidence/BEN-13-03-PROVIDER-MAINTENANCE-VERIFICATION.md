# BEN-13-03 Kubernetes 后端维护

复跑时按[测试入口](../../../apps/bento-server/internal/workspace/allocation_admission_test.go)的场景名和运行编号设置 `FIXTURE_NAME`，用于匹配专属节点和资源名称。

P05 开发联验。以 `2847f2f7bb24` 为基线，在任务仓库的 `codex/ben-13-03-provider-maintenance` 分支执行。被测实现提交为 `0bf9123e7830`。

## 环境与复跑

1. 准备独占 PostgreSQL 17，将隔离连接 URL 通过 `BENTO_WORKSPACE_TEST_DATABASE_URL` 提供给测试。使用 UTC 会话。测试为每次运行创建并清理随机 schema。
2. 准备单节点 K3s v1.34.1+k3s1，节点名为 `${FIXTURE_NAME}`，使用 [仓库 Agent Sandbox v1.0.10 装配](../../../deploy/kubernetes/controller/kustomization.yaml)和 HostPath CSI v1.17.1。注册驱动后创建 `bento-maintenance-csi` StorageClass，采用 `Immediate`、`Delete` 和 `hostpath.csi.k8s.io`。本轮在独占节点容器的挂载命名空间运行 CSI 插件，CSI 注册器、provisioner 和 attacher 在集群内运行。参见 [BEN-02-02 的隔离 CSI 布置](BEN-02-02-OPEN-VERIFICATION.md#实验步骤与复跑入口)。
3. 在独占集群载入以 `${FIXTURE_NAME}-` 开头的测试镜像，包含 `sh`、`awk` 和 `cat`，启动时写入非空测试令牌到 `/run/bento/launch-token` 并监听 TCP 3080。设置 `BENTO_MAINTENANCE_TEST_IMAGE` 和指向该集群的 `BENTO_MAINTENANCE_TEST_KUBECONFIG`。两个 HTTPS 副本使用正常 Workspace API、Gateway 发票接口及该环境的真实 Kubernetes Provider。测试会话及沙盒内应用为夹具。
4. 执行下列命令。Kubernetes 用例创建并清理独占集群内的随机命名空间。阶段性的门禁恢复操作在同一个测试 schema 内执行。

```sh
go -C apps/bento-server test -race -count=1 -v -run '^TestAllocationMaintenanceKubernetesHTTP$' ./internal/workspace
go -C apps/bento-server test -race -count=1 -v -run '^(TestAllocationMaintenanceHTTP|TestRetrievalAcceptanceHTTP)$' ./internal/workspace
node --test scripts/acceptance/ben-02-02-portal.test.mjs
npm run check
```

## 实测结果

| 断言             | 开发联验结果                                                                                                                                                                                                                                 |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 启用后正常开工   | 配置的 Kubernetes Provider 在真实 K3s 上创建 PVC、Sandbox 和 Pod，打开操作确认就绪。                                                                                                                                                         |
| 两副本维护门禁   | 未初始化账号在两个 HTTPS 副本都读到维护状态。打开请求均返回无回执的 `503`。数据库仍为两条已登记 Workspace 和两条打开键，Provider 调用计数未变。上一版本的登记 SQL 也被拒绝，重投已有 Workspace 的 SQL 仍成功。重复执行启动迁移保留维护状态。 |
| 已开放环境和操作 | 打开回执可跨副本查询。同键重投复用原未决操作，完成后才授予环境入口。原开放环境继续签发访问票据并读回原 PVC 中文件，其他成员拿不到票据或操作结果。                                                                                            |
| 取回和领取       | 维护期间，既有授权取回 HTTPS 回归通过，覆盖受理、原回执查询、确认清理、授权领取及拒绝路径。该回归使用取回 Provider 夹具。                                                                                                                    |
| 恢复             | 另一个副本读取恢复后的状态，之前被暂停的成员用同一键正常分配。Kubernetes 核对从一个已开放环境、两个原登记环境到恢复后的三个 PVC、Sandbox 和 Pod。                                                                                            |
| 成员门户         | 16 项门户脚本回归通过，覆盖暂停时关闭打开按钮、从早先页面提交后正确显示维护、恢复后沿用原键。                                                                                                                                                |

仓库 `npm run check` 通过。额外带库全包竞态测试中，已有 `TestAdmissionHTTP/WorkspaceDisposition` 对恢复后 Provider 调用次数的断言失败。使用 Go overlay 回放基线 `2847f2f7bb24` 的原 Workspace 实现复现相同失败，两次 Ensure 对应同一个替换分配键。其余包通过。

Readiness 维持核准目标环境验收受阻。目标双集群、组织维护权限和流程、原生 DSH 运行、现场取回以及 E2B 和 OpenShell 各自的准入留待核准验收。

## 历史验收记录

BEN-13-03 在隔离双 HTTPS 副本、PostgreSQL 和真实 Kubernetes Provider 验证暂停及恢复新分配。暂停期间未登记新 Workspace 或调用 Provider，原启用环境仍可授权访问并读取同卷数据，未决操作及取回回执可查询。核准目标环境的维护流程、组织权限与后端准入仍待 P05 联验。

## 2026-12-15 Kubernetes 功能验收

### 范围与版本

用户于 2026-12-15 经 MASTER 核准独立双副本 K3s、真实 Kubernetes Provider、Keycloak 和原生 DSH 合成账号演练。依据 [K8S-P09](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p09-滚动升级运营告警与维护) 和[分配维护设计](../../30-designs/BENTO-DESIGN.md#kubernetes-新分配维护控制)，退出服务指取消新分配资格，保留原操作对账、授权访问及取回能力。维护和退出共用同一许可位，以两张工单区分。未停掉存量服务。

- 起点 `46e1cb468ad74848729bbb96ecd355fb1468d97a` 预演。首次镜像导入早于 containerd 就绪，等待后重试。为获得真实卸载证据，在节点容器内共享 kubelet 挂载，改用 HostPath CSI v1.17.1。补齐 Keycloak 导入目录，待 OIDC 发现可用、两个副本就绪后才执行。主干更新后重新构建 Server，另用空库和独立命名空间执行以下判定。
- Server `4a6b331a1c6220abff0b949453af77656c006864`，执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C apps/bento-server build -o "$OUT/server" .`，以 K3s v1.34.1+k3s1 为基础镜像，标注源码 revision。两端点逐 Pod 核对 CRI imageID `sha256:1191a4c8fdbb0557f2dd7fdaa760ead00ad3bbb939063ef32310ec78e0057763`，进程 SHA-256 均为 `4fb16d9bbdcf6e063b30c8e228633e977abf7848fc78f51ef2499103f65e456a`。起点构建的 [DSH](../../../deploy/images/dsh/Dockerfile) 与被测提交目录一致，镜像 ID `sha256:9281d4b32b29f2aa5b2d3ddd73080cbe2c11e0b8f6f46d95dc69a7febb75eda9`。后续 `1ad8510` 修改 PDF 上传长度检查，本轮未调用 PDF 导入。
- 单节点 K3s、Agent Sandbox v1.0.10、64 MiB RWO 动态卷、PostgreSQL 17.11、Keycloak 26.8.2。两副本按 [Server 清单](../../../deploy/kubernetes/platform/server.yaml) 部署，通过端口转发逐副本请求，门户 Chromium 路由转发到真实 HTTP，原生 DSH 入口使用本轮 TLS 中继。节点运行 `hostpath-fence --watch`，独立回执命名空间，取回 Runner 使用[独立授权](../../../deploy/kubernetes/retrieval/kustomization.yaml)和 Node 22 slim。四个合成身份登录回调均为 303，仅 ops 有运营权限。

### 复跑与观测

1. 在对成员开放前，按设计由维护角色更新 Kubernetes 唯一许可行。实验工单表与变更同事务记录工单、角色、数据库时间、后端和返回值。普通数据库角色实际 UPDATE 报 `permission denied`，事务回滚。UTC 05:59:58 关闭许可，Chromium 显示维护且打开按钮禁用，两副本首次打开均为 `503 workspace_allocation_paused`，无 Location，零登记、零资源。05:59:59 启用，原成员原键返回 202 并就绪。门户仅展示默认 Workspace。
2. 向 DSH 卷写入随机文件，记录 PV UID `f1d5745a-7c8c-4a63-abc8-ce2091aa45ec`，SHA-256 `608ecd67fce6119e59163a01350511c703117fc2c02dbd45a82d9e5e07dded82`。将沙盒命名空间 Pod 配额设为 1，第二成员打开得到 `pending_confirmation`，操作 `a88926fc-788c-412e-ac7e-8d778a782eba`。原生 WebSocket 101 后进入维护。
3. 06:01:16 进入维护，06:01:43 退出新分配。两次各经两副本验证第三成员首次打开 503、无回执，登记保持 2，2 PVC、2 Sandbox、1 Pod 的 UID 集合不变。原操作跨副本查询和同键重投返回同一 ID，原 Workspace 摘要、运营处置查询、卷 UID 和文件摘要一致。原连接发收帧从 5/5 增至 6/14，退出后另一副本新开 DSH 仍为 101 且双向收发。解除配额并触发原 Sandbox 对账，原操作成功，两套资源各一份。
4. 按合成工单 `A1303-offline`，运营通过成员退出 API 撤销原账号并保留 Workspace。默认部署未写入观察器自动发现所需的 HostPathTarget，退出保持待确认。改按[单次观察入口](../../../scripts/recovery/verify-recovery-browser.mjs)将原关闭操作的绑定交给节点 `hostpath-fence`，复核 CRI 和 CSI 卸载并发布回执，未手改生命周期状态。
5. 退出操作 `3b804105-f785-452a-8319-ea7502de9d2a`、关闭操作 `7a0af3fe-9e67-46e9-9f98-1a81956a9ef6` 对应上述 PV。ops 按[取回与交付接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)提交单文件申请 `3264783b-a102-4a8a-8b90-a5613fd793b6`，06:03:07 受理。只读 Job 清理确认后，普通成员领取为 403 且无文件，运营领取 200，附件 SHA-256 与原文件相同。领取记录 `86971635-9651-4536-b268-36b28a0fa5e7` 显示 `server_write_completed`，交接 PUT 204，另一副本回读 ops 于 06:03:24 登记 `delivered`，普通成员查审计 403。组织工单与交接为合成演练。
6. 06:03:24 恢复许可，第三成员用被拒原键获得操作 `3b0cf5b8-6291-479d-a470-78bc1cb0650f` 并跨副本确认就绪。06:04:13 回查时观察到三成员各一条登记，3 PVC、3 Sandbox（原成员已挂起）、2 就绪 Pod。取回 Job UID `58b06ad2-c3d2-43c4-a6c9-e548302c7ee3`，库内 06:03:23 完成，状态 `extracted/confirmed`，暂存摘要、领取结果与交接审计一致。

### 判定与追溯

BEN-13-03 在核准范围通过。受控运行 A1303-formal，授权人员可复核 `PLAN.md`、`build.log`、`role.log`、`observations.log`、`fence.log`、`state.log`。临时驱动 `BENTO_ROLLOUT_TEST_KUBECONFIG=<独立集群配置路径> node run.mjs`，脚本 SHA-256 `7c11208999e02e2773511d5db33c2cbd3d165f6dae116f003e08ac517ff312fc`。从各请求受理后轮询，打开及原操作恢复上限各 120 秒，退出和取回各 180 秒，均未超限。另执行 `node --test scripts/acceptance/ben-02-02-portal.test.mjs`，16 项通过。

生产双集群、负载和连续性指标、真实组织审批与外部交接、告警及审计保留期限仍待生产验收。维护工单表属于演练环境，领取和交接记录来自产品运营 API。其他 Provider 分别准入。
