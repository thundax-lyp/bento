# BEN-06-05 后端管理入口和管理网络故障

预设 30 秒中断时，新请求在 32.516 秒成功。额外长中断轮耗时 87.523 秒，超过 60 秒门槛，该轮只支持保护行为。相关 PR [#172](https://github.com/thundax-lyp/bento/pull/172)。

适用 BEN-A04、BEN-P01，变更基线为 `de2f279`（#71）。复用 [创建对账](BEN-02-03-CREATE-VERIFICATION.md)和[双集群部署装配](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md)。

## 2026-12-14 A 线单项验证

**BEN-06-05 在 A04 / P01 本行核准范围通过。** 管理实例和单路径故障由备用路径自动接手，短时不可达按预设 30 秒注入。持续中断全管理路径 85.862 秒的额外轮次未满足入口时限，单独保留。按[单故障承诺](../../10-requirements/BENTO-REQUIREMENTS.md)和本行核准范围，从发起注入前开始计时。按 [K8S-P03](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p03-独立依赖故障与平台单节点切换) 要求，60 秒内须由受影响的 DSH 应用新请求经健康路径成功完成，600 秒内经浏览器重连并核对已确认文件，要求已确认持久写入 RPO 0。另记门户摘要、原操作完成时间和实际中断窗口。

### 版本和拓扑

- 任务基线 `c6b479149a689b1d7abc01ee1c92a8ea9e8f28d0`，经 #170 和 #171 快进至 `0405bbd`。沿用 [BEN-06-01 的镜像构建](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md)和 [BEN-06-02 的平台装配](BEN-06-02-PLATFORM-FAILOVER-VERIFICATION.md)。`git diff --name-only 9a2275c 0405bbd` 仅有文档。平台两节点各一份 Nginx 1.27 和 Server `9a2275c-r1`，Server 二进制 SHA-256 均为 `152a5da75aee4fa9772344c593a00e5f50d3ec7d682ccc4662e497188cf4e41b`。原生 DSH `2439893` 含 #159，镜像 ID `7a6c162cf0938ebb04eaeb7c955d23a3ff62a3ea51432c604b58f41eba3a1d3b`，`dsh --version` 为 `0.2.2-rc.5`，PDF 包 client.mjs SHA-256 为 `78e70b894a01c2ded1ec5417aa035fc3c4653e4c0ee4038c9d43e9597cff1e6b`。模型响应固定。
- 受控主机的 l2 独占目录 `ben0605-c6b4791`。K3s v1.34.1+k3s1 双集群各两节点，kube-system UID 前缀分别为 f75b742e 和 59244948。独立 PostgreSQL 17、Keycloak 26.8.2、Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和 RWOP 卷。两个平台节点经独立 TCP 入口访问沙盒 API，保留 TLS 证书校验。应用流量经独立路由直达 Pod 3000。管理与应用共用宿主网络，注入仅影响管理端点。

### 复跑和首次记录

1. 在空目录按 06-02 准备独立 CA、域名与成员，执行 `bash prepare.sh`、`bash start.sh`、`bash mount.sh`、`bash deps.sh`。沙盒 API 证书包含管理入口地址，开启 bento-sandbox 创建与删除的 Metadata 审计。运行 `front.mjs`、`management.mjs`、`bash idp.sh`、`bash fixture.sh`、`bash ready.sh` 和 `bash app.sh`。三个沙盒管理 kubeconfig 均指向独占网络的 198.19.246.12:6443，转发到 198.19.246.3:6443。Keycloak 初始化期间发现请求返回 502，待发现正常和双 Server 就绪才开始。
2. `bash run.sh` 通过 Chromium、HTTPS 和 Keycloak 首开。首次 202 后导航等待 180 秒超时。重试脚本首次因重复导入未运行，修正后 `bash retry.sh` 重新登录复用原绑定。经 fileUploads/upload 核对 attachmentId 并以 session/prompt 提交 36 字节的 `ben0605-1797239614220.txt`。SHA-256 为 `a2c97d9868b7b85bcf9b5080afdd8013f99653174b9191aa75ca1af1f59939b0`。每次读回在浏览器核对 session/events 内的文件名和摘要，在原 Pod 的 /workspace/.dsh/attachments/v1/files 下按摘要和文件名执行 sha256sum。
3. 首轮 `bash exercise.sh entry` 停止管理实例，串行采样三次，原操作 `605d0e22` 查询与重投均待确认。发起停止到启动命令返回共 65.301 秒，超出入口预算，本轮不计时限通过。原操作 73.541 秒成功。首次重连读取历史报 `Failed to fetch`，另以 `bash read.sh entry` 重登，WebSocket 101，152.365 秒完成读回。

### 两实例复验步骤

1. 首轮单监听器无法证明自动接手。保留原库、原卷、文件和成员主体，以 `bash more.sh` 扩充临时 Keycloak 成员、更新准入并滚动双 Server。为容纳新增 Pod，沙盒首节点内存上限从 2 GiB 调至 4 GiB。暂停原定短时复跑，未对该轮注入故障。执行 `bash ha.sh`，同一管理地址改由 Nginx stream 监听，转发到独立 Nginx 主、备实例（末段 10、11），各自转发沙盒 API。上游连接超时 1 秒，允许两次尝试，主实例失败后 10 分钟内使用备用实例。各次注入均在双 Server、双管理实例和原 DSH 就绪后开始。
2. `bash exercise-ha.sh repeat` 与 `bash exercise-ha.sh network` 分别使用新成员。浏览器经门户登录，活跃成员进入原生 DSH，确认 /api/remote.mux 升级 101、原文件读回并连续请求默认 Workspace 摘要。另一成员 POST 打开获 202，按 operationId 查询待确认且已有 Pod 时执行 `bash snapshot.sh`。核对数据库、两集群资源、WebSocket 状态、同键重投和原操作查询。每轮从 `ha.mjs` 调用 `hafault.sh` 前计时，恢复后从门户重新进入 DSH。
3. 实例轮向正在承接管理连接的主容器发送 SIGKILL。直到读回和末次快照后仍保持停止。随后 `bash next.sh` 恢复主实例并重载转发配置，检查两平台节点均重新通过主实例访问管理地址。
4. 网络轮仅在两个临时平台节点对管理地址添加 unreachable /32 路由，保留应用路由与管理实例。持续至少 70 秒，再次查询及重投后移除。门户请求只观察平台可用性，不计入入口恢复。

### 管理实例故障实测

- 起点为 1797240053720 ms。转发日志在 1797240055.839 秒记录同一连接先尝试主实例再由备用实例返回，传输状态 200。故障后新发的应用根路径 GET 在 6.806 秒内返回 200，第二次为 10.128 秒。原 mux 在注入前、中和跳转前均为 OPEN，采样窗口无新增帧，仅证明连接状态。重新进入后兑换 303、文档 200、mux 101，67.270 秒完成历史与文件读回，71 秒后仍确认主实例已退出。
- 原操作 `87df6607-de1d-4466-b211-bfa583deaf0c` 在自动接手后查询 200、重投 202，均为 pending_confirmation。备用路径已可观测后，Pod 就绪探针曾被拒绝，查询返回 preparation_failed / dsh_startup_failed，符合[首次准备故障契约](../../20-interfaces/BENTO-SERVER-INTERFACE.md)。继续查原 ID，34.027 秒成功。三份 Sandbox、Pod、PVC、PV 共 12 个 UID 前中后一致。

### 全管理路径中断保护实测（入口时限未通过）

- 起点为 1797240177307 ms。双平台节点探测均报 Host is unreachable，旁路仍收到管理 API 的 401。故障后串行发起的新门户摘要请求在 6.189 秒内返回 200（舍弃跨注入边界的首个响应）。原操作 `ba84461b-f5f1-4445-9205-1e922d5e0136` 查询 200，同键重投 202，在第 11.215 和 85.543 秒均为 pending_confirmation。摘要保留原操作且无应用入口。沙盒旁路已见新 Pod Ready，平台仍未提前确认。
- 双平台节点直连原 Pod 3000 均收到未认证的 401，原文件在第 31 秒核对一致。原 mux 仍为 OPEN，采样期没有新帧，未证明故障期消息交付。既有 Gateway 会话新 GET 返回 401。第 85.862 秒撤销路由完成，1.661 秒后新应用 GET 返回 200（从注入算 87.523 秒），6.180 秒后原操作成功。重新进入时兑换 303、文档 200、mux 101，自注入至文件读回为 125.955 秒。该轮应用新请求超过 60 秒，仅计入不可观测期间的保护证据。

### 双实例装配后的前两轮资源、审计和边界

- 执行 `bash post.sh`、`node compare.mjs`。两轮分别比较 12 和 16 个 UID，前、中、后逐项相同。原 Workspace、操作、PVC/PV 和实例 UID 前缀依次为 7bf733d2、ca72a98d、d575d4ad/c4955250 和 0c291357。两轮新操作分别绑定 4c5c220d/00c0b5eb 与 63faa361、e0a1ae80/eb80dd26 与 a3e602a5。已确认文件和绑定均无丢失。
- 四名已分配成员各有一组 PVC、Sandbox、Pod 创建 201，Provider 无重复创建，未观察到删除。实例轮注入之前，Agent Sandbox 控制器另有一次同名 Pod 创建 409（审计 ID 前缀 db800b5b），未产生额外实例。两轮门户摘要采样分别为 22 和 32 次，全部 200。
- 原始记录在本线独占目录的 entry.log、read.log、repeat.log、network.log 和 evidence 下的 versions4、lb-entry、audit4、comparison。现场脚本 ha.mjs 的 SHA-256 为 `492b7b379d061bd5aa187a82be88707599fe0cf42e13ead45cfc28c5e9e4e140`。复跑使用独立新环境，按上述顺序生成成员、写入并注入。常驻环境和原卷未改动。生产故障域、峰值、转发器本身故障、完整跨集群分区和 P01 整组另验。

### 单条管理路径中断

- 先核对主实例正在承接来自两平台节点的连接。执行 `bash path-run.sh repeat`，基线读取历史两次报 Failed to fetch，第三次摘要一致才继续。以新成员取得 202 和原操作 `e46c3fc8-cedd-451a-a532-fabdae791e8d`。起点 1797240407911 ms，`path.sh` 仅在独占转发器的网络命名空间对 198.19.246.10/32 添加 unreachable 路由，两个管理实例都保持运行。
- evidence/lb-path 在 1797240408.314 秒记录主路径连接失败转备用路径成功。故障期间查询、同键重投仍为原 ID 待确认，新应用 GET 在 6.455 秒内返回 200。15.912 秒原操作成功。原 mux 在跳转前保持 OPEN，重进时兑换 303、文档 200、mux 101，48.881 秒读回。第 60.318 秒末次检查主路径仍不可达。此后才执行 `bash resume.sh` 撤销路由、重载并回读主路径。

### 短时不可达与最终核对

- 短时不可达轮预先固定 30 秒。执行 `bash timed-run.sh network`，`timed.sh` 在添加两条平台路由之前启动独立定时进程，30 秒后自动撤销。取证脚本等待撤销完成再发应用请求，计时仍从注入前开始，不以撤销为起点。
- 起点 1797240518012 ms。两平台节点均报 Host is unreachable，旁路仍访问到管理 API。原操作 `f4aaf733-9884-467f-96a3-424fb9ca7666` 查询 200、同键重投 202，均为 pending_confirmation，摘要无入口。旁路见 Pod Ready，数据库仍无已确认实例和卷。应用 GET 返回 401，原 mux 为 OPEN。interval.log 记录第 30.314 秒撤销完成。从注入算，新应用 GET 在 32.516 秒返回 200，原 ID 在 35.337 秒成功，重进时兑换 303、文档 200、mux 101，63.381 秒完成文件核验。
- `node all.mjs` 对照 path.log、timed.log 与 evidence/audit，新增两轮分别有 20 和 24 个 UID，前、中、后逐项相同。新增操作的卷与实例 UID 前缀分别为 f83ff3fb/89b19886 与 99e81539、ff4952cc/3e4dab49 与 cf392e97。六名成员各一组 PVC、Sandbox、Pod 创建成功，仅有前述一次控制器 409。四轮均未丢失已确认的原绑定和文件，原生连接观察限于 OPEN 与重新握手，不推断空闲期消息传递。没有撤权、换卷或写入权转移。
- 现场 path.mjs 和 timed.mjs 的 SHA-256 前缀为 42d9da6dba99 和 af5e2343705c，结果见 evidence/all 和 evidence/final。单条路径失效与定时解除分别取证，结论不覆盖长时间全部路径不可达。
- 执行 `bash shutdown.sh`，回读本次前缀下的 14 个临时容器、独占网络和 17 个临时匿名卷均已移除。常驻四个容器仍在运行，平台保留 127.0.0.1:18082。

## 历史版本与验证条件

下文指定运行的被测 Bento 源码提交为 `9ff9244bac5c`。其他轮次按各自记录。

## 隔离复跑

1. 在仓库根目录运行 `node scripts/acceptance/ben-06-05-management-outage.mjs <仓库外的新证据文件.json>`。需要本地 Docker Desktop、Go、Node.js、OpenSSL、kubectl 和访问镜像仓库。脚本从当前代码构建 Bento Server 与验收应用，创建带独立随机前缀的双 K3s、PostgreSQL 和临时网络。管理网和应用网各由 Docker 分配独立子网。
2. 平台用 #64 的 Deployment、Service、配置和 Secret 装配，隔离环境缩至单副本。临时 HTTPS 代理将请求送到 Bento Service。测试向 PostgreSQL 写入三个短期 Bento 登录会话，从正常门户路由访问，使用本地 OIDC 发现端点和 #60 的应用替身。
3. 沙盒使用 Agent Sandbox、真实 Kubernetes API 与短期 Provider 身份。管理入口是独立容器内的 TCP 监听进程，透传到沙盒 API 并保留 API 证书校验。独立的应用网直接路由到沙盒 Pod IP。独立观察走沙盒节点自身的 API，故障期间仍可检查 PV、PVC、Sandbox、Pod 和 API 审计。
4. 先完成一位用户的原操作与 Gateway 授权，建立认证事件流，并在其挂载卷写入标记。停止管理入口进程时，让第二位用户发起分配。恢复原监听进程后查询原 `Location` 完成。第三位用户的资源先落入沙盒集群，平台尚未确认绑定时，将平台节点到管理端点的路由置为不可达，保持监听进程运行。移除故障路由后查询原 `Location`，核对原资源和原挂载数据。
5. 故障期间验证受信 Provider API 调用失败、操作可查且仍待确认、同键重投复用、未确认 Workspace 无入口。核对数据库预留、独立观察到的资源 UID 和 Provider 创建审计。在故障开始至少 11 秒后，核对故障前建立的同一 Gateway 事件流是否仍收到新事件。恢复后核对数据库绑定、资源总数、UID、文件标记、同键回执和 Gateway 应用响应。脚本写出场景证据及清理结果。

## 隔离实测

2026-12-10，`9ff9244` 在两套 K3s v1.34.1、Agent Sandbox v1.0.10 与 PostgreSQL 17 上通过。运行编号 `ben0605-1b75bb77`。两套集群的 `kube-system` Namespace UID 不同。

| 注入               | 原操作                                 | 故障期间                                                                                              | 恢复                                                                                          |
| ------------------ | -------------------------------------- | ----------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| 停止管理监听进程   | `f263cdcd-837d-4196-949f-597bcc777ca9` | 新分配返回 `202` 和原 `Location`。原操作持续为 `pending_confirmation`，沙盒集群无新增资源和创建请求。 | 查原 `Location` 完成。审计只出现一个 PVC 和一个 Sandbox 创建，均为 `201`，存量资源 UID 未变。 |
| 平台管理路由不可达 | `7066ee95-bc9e-4a45-ba6d-9a540d96d13b` | 监听进程仍可连接。原 PVC、PV、Sandbox、Pod 和卷标记保留，门户继续显示待确认。                         | 查原 `Location` 完成。复用全部四个资源 UID 与卷标记，审计没有新增创建请求。                   |

两次故障期间，已有用户原操作仍为 `succeeded`，数据库绑定和卷标记保持对应，应用私网探测返回应用响应。故障前建立的同一条 Gateway 事件流在注入后第 11.123 秒与第 11.933 秒仍收到新事件。两次故障中的新入口签发均返回 `404`，持既有 Gateway 会话发起的新 HTTP 请求均返回 `401`。恢复后两个原操作可正常进入应用，已有用户可复用原 Gateway 会话。脚本输出完整 UID 清单与审计计数，运行专属容器、网络、镜像标签和临时目录均已清理。

## 历史隔离证据边界

隔离环境使用 K3s 预配 hostPath RWO 卷、一个 Bento 副本、预置会话与验收应用。两条故障都针对管理路径。应用直连探测、已建立的 Gateway 事件流与已就绪用户的新 Gateway 请求分别取证。Gateway 在管理失联时重新核验绑定，因此正常私网传输本身不足以签发新入口或放行新请求。

核准目标的实际管理入口和网络策略、生产存储与原生 DSH、真实身份入口以及原生长连接行为仍需目标取证。目标验收保持受阻。

## 历史验收记录

BEN-06-05 已在隔离双 K3s 经 HTTPS 门户分别停止后端管理监听进程、切断平台到管理端点的路由。原操作保持可查并在恢复后续成，数据库、实际资源 UID 和审计确认未重复创建。已就绪用户的应用私网直连和原 Gateway 事件流继续工作，新 Gateway 请求在无法复核绑定时被拒。核准目标的管理入口、私网与原生运行时联验受阻。
