# BEN-06-04 沙盒节点与存储节点故障恢复

## 2026-12-15 单项等效复核

**BEN-06-04 已实现／通过，限核准组合的两类单 VM 故障。** 用户委托处理六项核准后，MASTER 按[验收判定与证据沿用规则](../../00-governance/VERIFICATION-RULES.md#验收判定与证据沿用)，逐项复核[单行需求](../../10-requirements/BENTO-REQUIREMENTS.md#需求与验收)与 [0b37d21 两轮原件](#合入主干后的复验)，明确采信本组合对下列断言等效。结论沿用同一组实测，无新增故障轮次。

| 目标差异                                                      | 本行采信的实测断言                                                                                         | 生产仍需验证                                 |
| ------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- | -------------------------------------------- |
| 本机真实 Handler、签名测试身份和单 K3s 集群                   | Chromium 经门户进入原生 DSH。两轮入口均在 60 秒内恢复，Workspace 均在 600 秒内恢复                         | BEN-P01 目标双集群的真实依赖、负载及服务指标 |
| 同一宿主的独立 Lima VM，三台 worker 各有一份 Longhorn V1 副本 | 原写入节点和仅存储节点分别失效，原卷跨节点复挂。每轮两份已确认文件全部读回，RPO 0                          | 真实宿主及存储故障域、物理网络分区           |
| 独立 Lima 管理面和 CRI 观察器                                 | 暂停代理后旧端仍能写入，存储降级时原实例继续读写。缺回执时重开返回 409，可信释放落盘后新代次可写且读回一致 | 生产带外隔离链路及凭据生命周期               |

K8S-P04 仍受阻。缺回执时阻止取回与实际销毁、缺卷或错卷时保护、停止或释放成功回执早于隔离证据等断言仍须按[生产清单](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p04-沙盒与存储单节点故障旧写入权回收)联验。BEN-A04 与 BEN-P01 整组均未放行。

**版本沿用。** 对比被测提交与主干 `5813bf9`，服务、恢复脚本、观察器及存储配置未变。BEN-01-03 脚本的审计检查不在本次入口。DSH 新增的整文件读取上限补丁仅对超过 32 MiB 的配置生效。本次 `BENTO_PDF_MAX_BYTES=262144`，实测 `workspaceReadPatch("262144")` 返回空字符串，仍加载原补丁。已复核两轮原件摘要并执行读取上限测试，沿用原版本证据。

## 声明的环境

A 线目标为 MASTER 核准的独立 Linux 演练环境，以 `4d2dfab36d69bbf230f21d5a56b21fb398392d87` 为基线，从 `bento-a` 任务分支执行。四台 Lima 2.2.0 VZ 客体均为 Ubuntu 24.04.4 ARM64、Linux 6.8.0-134、4 vCPU、4 GiB，使用任务专用 user-v2 私网。控制 VM 承载 K3s API、Agent Sandbox 控制器与 PostgreSQL 16.16。三个 worker 分别为原写入端、接替端与仅存储端，每台保存一份 Longhorn V1 副本。只停止对应故障角色的 VM，控制面 `kube-system` UID 始终为 `cdbbe7ea-fc71-4395-a715-45a09ef4e798`。

- K3s `v1.34.1+k3s1`、Agent Sandbox `v1.0.10`、Longhorn `v1.13.0`。Longhorn 原始发布清单 SHA-256 为 `d0f99488e7b2789312d45b0127ce7388df71a971e6fca2085e88635303cc0a1f`。启用 `iscsi_tcp` 和 `iscsid`。使用 [验收部署清单](../../../deploy/kubernetes/acceptance/ben-06-04/kustomization.yaml) 中的动态存储类，三副本、ext4、`Retain` 与 `Immediate`，Provider 请求 `ReadWriteOncePod`。
- DSH `0.2.2-rc.5`，两台沙盒候选节点导入同一个 ARM64 镜像，索引摘要 `sha256:031c006a6cdf634e9939ebe5efcf26b3b201f31e07769abcae06bfc74d06274d`。Go 1.25.3 构建实际 Bento Handler，Playwright 1.66.0 驱动 Chromium 158.0.8127.108，通过签名的隔离 OIDC 身份登录实际门户。Gateway 经控制 VM 到 Provider 解析的确切 Pod IP。浏览器在 DSH 源内调用真实 PDF 导入入口并核对 201 回执，再用原生 `workspaceFiles/readBytes` 计算回读 SHA-256。
- 本轮演练覆盖独立 Linux VM 单故障。生产双集群、物理宿主与存储故障域，以及长期运行的带外隔离控制器仍须在正式环境核准和联验。

## 观察器部署

写入节点名与 Lima 实例名一一对应。运维侧负责保持失效写入客体停机，直到写入权回收落盘、原卷重挂和重新调度完成。

### 安装

1. 在任务分支和独占 kubeconfig 下先应用 [Provider 权限](../../../deploy/kubernetes/sandbox/access.yaml) 和 [回执权限](../../../deploy/kubernetes/fence/receipts.yaml)，建立沙盒及回执命名空间，再应用 [Longhorn 和 Sandbox 清单](../../../deploy/kubernetes/acceptance/ben-06-04/kustomization.yaml)。清单包含 [观察器权限](../../../deploy/kubernetes/acceptance/ben-06-04/fence-observer.yaml)。确认三份运行副本分布在三个 worker，沙盒调度只允许原写入端。
2. 用仓库锁定的 Go 版本在 Lima 主机上构建观察器。为 `bento-fence/bento-fence-observer` 签发限时凭据，放入独立 kubeconfig。Bento Provider 使用 `bento-sandbox/bento-provider` 凭据，配置 `BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence`。确认 Provider 对回执只有 `get`，观察器只能读取绑定对象、修改指定写入节点和发布回执。注意 Kubernetes 的节点 `patch` 权限由资源名限定，观察器凭据只能交给受信的 Lima 运维主机。
3. 核对独占 `LIMA_HOME` 中的实例映射和集群 UID。观察器会比较同一 kubeconfig 读取到的 `kube-system` UID 与控制客体内看到的 UID。

```sh
go -C apps/bento-server build -o /absolute/path/lima-longhorn-fence ./cmd/lima-longhorn-fence
```

### 恢复单个 Workspace

1. 从门户发起关停或释放，记录原 Sandbox 名和返回的操作 ID，等待 Provider 写入关停 checkpoint。沙盒节点失效时，从独占 Lima 主机执行或核实原写入 VM 断电，关闭任何自动重启。只对完成这项操作的原写入客体使用 `-power-off-held`。存储节点失效但写入节点仍正常时，等操作触发常规关停，执行同一命令并省略该参数。
2. 使用观察器自己的凭据运行命令。断电分支再次核对实例停机，按 Kubernetes Node UID 和资源版本加 `out-of-service:NoExecute` 污点。在线分支核对原节点启动 ID、旧 Pod UID 的 CRI 状态和原 CSI 挂载路径。两条路径都等到当前 Sandbox 已确认挂起、原 Pod 不存在、Longhorn V1 后端已解绑且原 PV 的 Kubernetes VolumeAttachment 消失。
3. 如果退出时仍待确认，核对原因后用同一 Sandbox 和操作 ID 重跑。只在门户操作变为 `succeeded` 后将沙盒调度迁到健康节点并重开。核对原 PVC/PV 和新 Pod 身份，从原路径读回已确认文件。演练完成后先清理本轮合成 Workspace，再恢复试验 VM、清理污点和还原调度标签。

```sh
LIMA_HOME=<独占 Lima 目录> \
BENTO_KUBECONFIG=<观察器 kubeconfig> \
BENTO_KUBE_CONTEXT=default \
BENTO_KUBE_NAMESPACE=bento-sandbox \
BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence \
/absolute/path/lima-longhorn-fence -sandbox "$sandbox" -operation "$operation" \
  -control ben0604-control -writer ben0604-writer -power-off-held
```

回执匹配原操作、节点名和 UID、Pod UID、PVC/PV UID、CSI driver/handle 和绑定版本。无证据或绑定不匹配时操作保留 `pending_confirmation`。该观察器要求记录完整关停目标的 Longhorn checkpoint。升级前已写入的旧格式 checkpoint 仍可由原观察路径确认。Bento 从回执确认回收后把回收时间写入 PostgreSQL，随后才允许发起原卷重开。

## 复跑

当前入口使用 [观察器部署](#观察器部署) 安装观察器及其独立权限。下文 16 时的两轮是测试内观察器的基线记录。部署版使用同一个浏览器入口，Provider 通过只读凭据收取独立观察器发布的回执。

1. 启动独占 `ben0604-control`、`ben0604-writer`、`ben0604-standby`、`ben0604-storage`。按 Runbook 配置三副本、初始调度与观察器，核对独占 kubeconfig 及控制面 UID。每轮使用空沙盒命名空间及独立数据库 schema，确认三份运行副本。
2. 浏览器导入确认文件后，测试运行器仅停止当轮目标 VM。沙盒节点失效轮验证原写入节点仍断电。存储节点失效轮先核对降级、原运行实例和文件，然后发起门户关停。两轮均在发布回执前验证重开返回 409，并向部署的观察器提交一次错误的操作 ID。存储轮另验证运行中的写入 VM 不符合断电分支。
3. 从 Lima 主机运行真实观察器处理原关停。门户收到回执并显示关停成功后，才为接替节点启用 DSH 调度。验证新实例挂载原 PVC/PV，使用浏览器从相同路径读回原文件并计算 SHA-256。独立查询 PostgreSQL 的回收时间、新绑定版本和引用同一关停的成功重开代次。
4. 每轮复核故障节点仍停机及控制面 UID 不变。先清理本轮合成 Workspace 并等待卷解绑，再恢复故障 VM，撤去本轮污点，恢复写入节点标签，并清理本轮 PVC、PV、Longhorn 卷与对应回执。下一轮重新核对四节点 Ready。

```sh
LIMA_HOME=<独占 Lima 目录> \
BENTO_BEN0604_KUBECONFIG=<独占集群管理 kubeconfig> \
BENTO_BEN0604_FENCE_KUBECONFIG=<独立回执观察器 kubeconfig> \
BENTO_BEN0604_PROVIDER_KUBECONFIG=<只读回执 Provider kubeconfig> \
BENTO_BEN0604_FENCE_BIN=<构建后的观察器绝对路径> \
BENTO_BEN0604_FAULT=<sandbox 或 storage> \
BENTO_AUTH_TEST_DATABASE_URL=<独占 PostgreSQL DSN> \
BENTO_TEST_PLAYWRIGHT_MODULE=<playwright-core/index.mjs 绝对路径> \
BENTO_TEST_CHROMIUM=<Chromium 可执行文件> \
go -C apps/bento-server test -run '^TestNativeDSHSingleNodeRecovery$' -count=1 -v ./internal/server
```

## 2026-12-12 独立观察器复验

两类单节点故障均通过独立 Lima 部署复验。门槛为故障到门户入口 ≤60 秒、故障到 Workspace 原生文件读回 ≤10 分钟、已确认文件 RPO 0。每轮真实停止一台 Lima guest，保持控制面和另外两台 worker 可达。使用本文所列 K3s、Agent Sandbox、Longhorn、DSH、Chromium 及 Go 版本。OIDC 使用签名测试身份，PostgreSQL 使用本线独立 schema。

验证基线为 `25f2c433ba348229b2ae833e84d6b699bd031309`，使用本任务分支的观察器、checkpoint、RBAC 和浏览器改动，验证完成后对应实现提交为 `de25bf8c65830864861fcafbb281a639d428c1aa`。实际 Darwin ARM64 观察器用 Go 1.25.3 从 [命令源码](../../../apps/bento-server/cmd/lima-longhorn-fence/main.go) 构建，二进制 SHA-256 为 `77e79f7e5cac2cc952d352ebed7ecaad64b7bc02a030f5fbd50231ad7002b7bd`。构建和复跑入口见 [观察器部署](#观察器部署) 与 [浏览器入口](../../../scripts/acceptance/ben-06-04-single-node-recovery.mjs)。首轮部署预跑通过了沙盒故障路径。锁定完整原关停目标后，停止了已启动但尚未注入故障的旧构建试跑，清理合成对象，用最终构建从健康基线重新执行两轮。

| 观测                                | 沙盒节点失效                                                                    | 存储节点失效                                                                    |
| ----------------------------------- | ------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| 门户入口 / Workspace 原路径读回     | 5.268 秒 / 99.666 秒                                                            | 0.381 秒 / 102.609 秒                                                           |
| 原关停操作                          | `02a9aefa-eed0-4cbc-8275-c3256ce7e813`                                          | `e2db9b8d-be70-4a6f-9a05-1b0e2b1367db`                                          |
| 观察器来源                          | `lima-poweroff/longhorn-v1`                                                     | `lima-cri/longhorn-v1`                                                          |
| PostgreSQL 回收落盘时间（北京时间） | 18:48:11.633057                                                                 | 18:51:06.506759                                                                 |
| 新重开代次                          | `4c9a8f01-fc34-41d4-bb10-81968e1aba66`                                          | `00e0f0f3-72cd-44b6-8d18-4040516e37b5`                                          |
| 原 Pod UID → 接替 Pod UID           | `f72c0d96-9902-4cdb-9d4b-d4b269327aa6` → `6cb096cc-a8c6-4253-a61e-22d038fe509a` | `dfe1ff01-72e3-4c92-b04f-80e7179630db` → `58013ce8-a677-44a7-be36-07567cedd10e` |
| 重挂保持的 PVC UID / PV UID         | `0a69153c-e158-418e-94d1-df8375e4ce72` / `a816d290-7bf9-4264-86b3-3805a0c1b2dd` | `2aaa1123-afed-4a99-8935-b48d9b6683ab` / `ed96e0b3-2bb0-40af-9148-fb3b46e16250` |
| 原文件 SHA-256，均为 62 字节        | `f1f9ef6c36004d45c8c4e9970e720ce7e5e62bf5d232f3568481383dc4987bc7`              | `ec44160b1beee4c0166111192714f24c995b2eb2ecd8f2d165e3a4b6a3a9251f`              |

两轮均验证缺回执时保持 `pending_confirmation`、重开返回 409、错误关停 ID 被观察器拒绝。存储轮在副本降级时从旧实例读回原字节，并验证仍在线的写入 VM 无法通过断电分支。部署后的回执由独立凭据发布，并逐项与关停 checkpoint、原节点、实例和卷匹配。两轮数据库均记录已回收的关停操作及引用它的成功重开，新 Pod 调度到 `ben0604-standby`。两轮读回均来自原路径，故障 VM 在读回时仍停机，已确认文件丢失 0/1。

`npm run check` 与 `kubectl kustomize deploy/kubernetes/acceptance/ben-06-04` 通过。集群权限探测确认 Provider 可读回执、无回执写权限。观察器仅能修改指定的试验写入节点。复验产物名为 `browser-deployed-sandbox-final.log` 和 `browser-deployed-storage-final.log`，原始产物存于 A 线独占环境。

复验支持运维触发的 Lima VZ、K3s、独立 Agent Sandbox 与 Longhorn V1 路径。目标生产双集群、真实宿主与存储故障域、带外持续断电隔离和正式凭据生命周期仍待核准和联验。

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

## 2026-12-15 A 线基线校准与复验方案

**常驻底座仅做校准，未在该底座注入故障。** 本次授权覆盖 A 线构建部署。常驻底座 RUNBOOK 要求另建故障环境。平台与沙盒各为单节点 K3s v1.34.1+k3s1，沙盒仅有 HostPath 和 local-path。未找到上轮独占 Lima 实例，当前无可核验的正式目标、复制存储故障域及带外隔离授权。不得将上轮成绩转记到本轮。

- 从干净的 `1f13de72cac9b7022b803347e9dc98b42667a64d` 导出源码，使用底座 Go 1.25.3 离线构建和 Dockerfile.server 打包，导入平台后滚动更新。两个 Ready 副本的 imageID 均为 `sha256:f9084fedb1d043580de68b0c4ff2deb6cb38b6e952e52498f313aab3638759c6`，容器内服务 SHA-256 均为 `7c6a3a9681cb8bb0236bf9963095a63ca7d44d2a8249734d03ae8f56d4db032c`。两副本和 TLS 入口均返回 303，数据库接受连接，两个节点 Ready。更新前后 PVC UID、PV、状态和沙盒 Pod UID、就绪状态一致。
- A 线受控目录 `acceptance-base-20261214/ben0604-1f13de7` 保留 build.log、hash、image、before、after、final.pods。临时复核目录 `/tmp/bento-a-ben0604-1f13de7` 保存 image.log、roll.log、preflight.log、tests.log、render.yaml 与 samples.json。环境包测试、清单渲染仅作预检。预制样本未导入常驻底座。后续独占演练使用运行器动态生成的独立样本。

### 两轮执行与判定

1. MASTER 与目标集群、存储负责人确认集群 UID、专用节点清单、复制 CSI 版本及故障域、单节点操作窗口、独立观察权限、带外隔离与恢复责任人。核对目标运行摘要、依赖、时钟、三副本健康和独立控制面。身份不符、影响越界、失去观测或出现第二故障立即停止，保持写保护并交由负责人恢复。
2. 每轮用不同 OIDC 成员登录门户，打开新 Workspace。记录实例、节点、绑定、写入代次、PVC/PV UID、卷句柄和真实挂载。经 DSH 导入序号 1，保存 201、确认时间和原生回读摘要。序号 2 跨故障边界记录请求及实际确认结果。以独立观察器记录的故障操作发起时间计时，保留节点、控制器、CSI、数据库与浏览器时间线。
3. 沙盒轮仅令原写入节点失联，在旧实例可能存活时独立探测写入，再由带外途径隔离。存储轮只停承载副本的独立存储节点，确认降级、旧端读写结果，再正常关停写入端。两轮均核对停止或释放回执先到而隔离证据缺失时仍待确认，重开 409，无新写挂载、取回或实际销毁。另核对错误代次、错卷、缺卷继续受保护。
4. 对齐原关停操作、实例、绑定与卷，记录旧端实际写入失败或可核验的停机状态，缺失写入观测单列。数据库须先持久化回收再授予新代次，全程无双写。故障节点仍隔离时从门户重开，核实接替节点挂载同一原卷，逐个回读全部已确认序号并匹配 SHA-256，再写入并回读序号 3。入口 ≤60 秒、Workspace ≤600 秒、RPO 0 且所有保护断言成立才通过。
5. 每轮保存原件后关闭测试环境，确认写入权回收，恢复故障节点，等待副本重建及服务健康，核实旧端无残留挂载。按授权清理本轮成员、工作区与保留卷，核对基线后才能执行下一轮。仅在独占 Lima 环境使用现有脚本的 sandbox、storage 参数。脚本强停 VM，不能单独覆盖失联仍可写、跨故障确认与新端写入，正式目标须另行取证。

基线校准时 BEN-06-04 为已实现／受阻。BEN-A04 还涉及 BEN-06-03 和 BEN-06-06。K8S-P04 保持部分实现／受阻，须在核准后端逐项联验。

## 2026-12-15 新建独占集群复验

**两轮独占预验证通过，当时尚待等效复核。** 用户授权重新搭建，MASTER 在本轮窗口确认独占演练范围并负责复核，A 线执行和恢复。下列六项仅适用于本次合成数据。观测缺失、资源压力影响其他任务、归属不明或恢复条件丧失时停止。

1. 平台与身份。以 `1f13de72cac9b7022b803347e9dc98b42667a64d` 加本次验收脚本运行原生 Go Handler、签名 OIDC 测试身份、独立 PostgreSQL 17.12 Unix socket 和每轮新 schema。Chromium 160.0.8195.19、Playwright 1.66.0。运行器复用合成主体名，每轮独立签发者与 Workspace。未使用常驻底座的成员和卷。
2. 节点与容量。Lima 2.2.0 VZ，Ubuntu 24.04.5 ARM64，每台 2 vCPU、2 GiB、18 GiB，独占 user-v2。K3s v1.34.1+k3s1 的 kube-system UID 为 `8a0e6b0d-653b-4eaa-b576-c89b996c6895`。节点名前缀 `ben0604-`。control 为 `bc8ed75f-4f18-42de-a3cd-426092591d4e`，writer 为 `c5a4f80b-bbf6-4f1f-b06c-b9b05108b66c`，standby 为 `896f3d42-c305-40e8-85ce-9bf3686c63c8`，storage 为 `86fea864-e999-4c0c-8f02-6c474f1b6a4c`。四台共用物理宿主。
3. 存储与镜像。按上文部署 Longhorn 1.13.0 V1、Agent Sandbox 1.0.10。control 无存储盘，其余节点各一个独立 Longhorn 磁盘 UUID，故障前均有三份运行副本。两端 DSH 均实测 0.2.2-rc.5。使用 Node 24.19.0 ARM64 基础层及仓库入口、PDF 插件和 npm Linux ARM64 依赖离线组装，非原历史镜像。运行镜像 ID 为 `sha256:9b35e5a775c33aefc817be8e02b9e28e2241b9298a9425bd4da9a9c10d5c547d`。已校验 Ubuntu、DSH 和组件镜像备份，文件样本可由日志中名称按脚本重建。
4. 故障边界。复跑上文命令时增加 `BENTO_BEN0604_PAUSE_AGENT=1`，仅用于由 systemd 管理 k3s-agent.service 的独占客体。沙盒轮从暂停原节点代理计时，按原 Pod UID 唯一匹配运行中的 DSH 容器，借助独立 CRI 通道写入、刷盘并校验第二份文件，再由 Lima 强停该 VM。存储轮仅停止 storage，确认降级后从原实例经浏览器再次写入。两轮均以 DSH Web 导入第一份 PDF，恢复计时包含原生回读两份及第三份新写入和回读。
5. 隔离与交接。宿主观察器与 Provider 使用不同限时凭据。核实 Provider 可读不可创建回执，观察器能修改 writer、不能修改 standby。两轮在证据缺失时均保持待确认、重开 409，无新写挂载，错误操作 ID 被拒绝。独立观察器分别使用 `lima-poweroff/longhorn-v1` 和 `lima-cri/longhorn-v1`，验证运行时关停与存储解绑。数据库记录回收确认和引用该操作的新代次。故障 VM 保持停机至新端读写完成。
6. 判据与归档。入口 ≤60 秒、Workspace ≤600 秒。两轮均从同一 PVC、PV 及 CSI handle 在 standby 复挂到 `/workspace`，确认 ext4 rw。故障前与故障期间已确认样本各一份，丢失均为 0/2。外部复算两轮共六份样本，与运行器及挂载点摘要逐一一致。

| 场景     | 故障起点（北京时间） | 入口     | Workspace  | 回收落盘（北京时间） | 新代次                                 |
| -------- | -------------------- | -------- | ---------- | -------------------- | -------------------------------------- |
| 沙盒节点 | 12:30:06.497         | 5.695 秒 | 100.852 秒 | 12:31:12.159         | `8cf024dc-7852-492f-8921-1bd4ca50c769` |
| 存储节点 | 12:34:04.516         | 0.785 秒 | 92.237 秒  | 12:34:59.748         | `d2efa6ba-692a-4148-9f7e-f32aa1d113ec` |

沙盒轮 `sandbox2`。原 Pod `00b55c8f-92d8-4608-bdff-68aabfdb5466` → `6af61072-6c32-4c38-8c95-15851aeb800f`，卷 `pvc-602cd31c-7392-4ed1-9b32-2d80420743f7`，PV UID `68784afc-9982-4998-abec-345737e1825f`。

- `/workspace/ben0604-39b5af54-86c9-45c5-85be-8905644fa970-1.pdf`，确认时间 1797309003402 ms（Unix），SHA-256 `01441d3a01b5f3735d73b54176047033bf369c7747281445283ebd2f2e924e30`。
- `/workspace/ben0604-39b5af54-86c9-45c5-85be-8905644fa970-2.pdf`，确认时间 1797309006742 ms（Unix），SHA-256 `ce78ca23e8a9d840894bce73d8a2add1f272abdd33767cafbe5ded1cb0c53a3f`。
- `/workspace/ben0604-39b5af54-86c9-45c5-85be-8905644fa970-3.pdf`，确认时间 1797309106597 ms（Unix），SHA-256 `21e60fc20003bf687ec99459c76720539826593bf283f60e098d1ce644747ea4`。

存储轮 `storage1`。原 Pod `82b60a90-b132-4d13-99dd-23fac974d5b8` → `784db55d-f485-499b-a5dc-4ab9ed8e02f4`，卷 `pvc-ea939dc7-70c0-4b77-bfe0-c832d5cbdbb5`，PV UID `d64f538e-5c85-4c18-b6d5-ade57eac3d28`。

- `/workspace/ben0604-9300960a-d914-43c6-808c-9907a3faf62c-1.pdf`，确认时间 1797309241600 ms（Unix），SHA-256 `f3287507cb41657cc272f1a16df7b41391b9900b26c786b9afd888d03aa8f2dc`。
- `/workspace/ben0604-9300960a-d914-43c6-808c-9907a3faf62c-2.pdf`，确认时间 1797309280143 ms（Unix），SHA-256 `612877cf54a0acf4499118f99d234a2cb7616c80bf962f7e01dd3636949e73d6`。
- `/workspace/ben0604-9300960a-d914-43c6-808c-9907a3faf62c-3.pdf`，确认时间 1797309336037 ms（Unix），SHA-256 `1800201cf21598c3091cfd5b7855eb9080afd1cb19d20c2792b3c89e81d6c14c`。

首次沙盒试跑在暂停节点代理后，Gateway 返回 `grant_inactive`，网页无法观测旧容器继续写入。试跑失败，恢复原 VM 后核对第一份文件摘要相同，清理后改用独立运行时观测。沙盒复跑后先删除合成 Sandbox，确认解绑并清理卷，再恢复 writer、撤销污点和恢复标签。实例管理器一度停在 starting，日志显示连接失败且退出重试队列。对该对象增加并撤销临时注解触发重新核对。确认四个实例管理器 running、无旧挂载、卷或回执后才启动存储轮。存储轮解绑后恢复 storage，清理原卷及回执，最终四节点 Ready、所有 Pod 就绪、无本轮卷或副本。

A 线受控原件位于 `/tmp/bento-a-ben0604-1f13de7`。查阅 `scope.md`、`uids`、`backup.sha`、`backup.log`、`pre-sandbox.log`、`pre-storage-final.log`，按表中轮次前缀取 `.log`、`.timeline`、`.events`、`.csi`、`.receipt`、`.mount`。失败试跑见 `sandbox1.log` 和 `recovery1.sha`。恢复见 `writer-recovery.log`、`cleanup2.log`、`restore2.log`、`cleanup3.log`、`restore3.log`、`checked.log`、`final-health.log`。

正式目标仍须核准平台等价性、物理故障域、复制存储策略、故障窗口与恢复责任、生产带外隔离及证据范围。暂停代理仅模拟节点管理失联，未实测物理网络分区。旧端停机后以运行时和卷隔离证明不可继续写入，未取得停机后的应用写请求回执。取回与销毁保护、错卷或缺卷、提前成功回执等扩展断言须另行联验。

### 合入主干后的复验

合入 `fc9cd25a9b48` 后，使用 `0b37d216705ac838ba1a4a41c25c21fb4611cecc` 重新构建 Handler 和观察器。工作区仅有未跟踪的客体磁盘及镜像备份，Go 构建信息记录 modified=true，观察器 SHA-256 为 `4d1f57969212e4c830babb0d361d012d4e63fd32caf0e8bce39f78dd206cb198`。同一集群从空沙盒命名空间和新 schema 按上述顺序重新执行，两轮均通过。每轮均核对三个序号的字节校验，恢复后已确认文件丢失 0/2。执行 `npm run check` 通过。

| 原件前缀       | PVC UID（CSI handle 加前缀 pvc-）      | PV UID                                 | 入口     | Workspace |
| -------------- | -------------------------------------- | -------------------------------------- | -------- | --------- |
| merged-sandbox | `80f28f36-c1e5-4f77-a457-c1866c2d15e8` | `887050a4-8454-4757-8007-cc295a036b6c` | 5.846 秒 | 97.479 秒 |
| merged-storage | `fb5d4f18-3270-44ec-b90e-bc66ec78260b` | `46073cf2-734f-4324-bc4a-3db1bea2f19c` | 0.557 秒 | 88.261 秒 |

同一受控目录下按表中前缀查阅上述六类原件，以及 `.checked`、`.cleanup`、`.restore` 和 `.after`。两次均清理合成卷、回执并确认四节点、实例管理器和 Pod 恢复后结束。
