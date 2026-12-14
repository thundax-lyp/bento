# BEN-03-02 Gateway 连接中断与恢复

两次中断后连接先后从 A 切到 B、再回到 A。用六次资源快照和关闭记录核对原环境是否持续存在。相关 PR [#157](https://github.com/thundax-lyp/bento/pull/157)。

## 2026-12-14 BEN-A04 独占双集群复验

**正式验收通过。** 浏览器断网与代理退出后均经健康副本重新授权进入原环境，未触发停止。

### 版本与范围

用户在 MASTER 调度会话核准本轮 A 线等效环境中的浏览器断网和独占代理退出。仅判定 [BEN-03-02](../../10-requirements/BENTO-REQUIREMENTS.md#需求与验收)。历史双 Gateway 结果只作参照。票据并发兑换、会话复用和撤权另见历史记录，本轮只走门户重新授权。

- 任务基线 `24492ad503bcceb0bfdd0a4cafe033d8e2e3e535` 与运行版本 `805f4ec730875433438e9089eb7a177d0d53c206` 仅有文档差异。构建归档 `route-a-4065c35/review-805f4ec` 的 `build/bento-server` SHA-256 为 `3f6a8ec9c68022144c18ae1295736b7e6065c1814530a6db15dc42f5a0a978dd`，镜像 ID 为 `sha256:bd0934e5128175160cf3bc325134e5af89c1c89939bc58dd50695d72936edc3c`。
- 与常驻环境使用相同的双 K3s v1.34.1+k3s1、双 Server、NGINX 1.27 HTTPS、Keycloak 26.8.2、PostgreSQL 17.11、Agent Sandbox 和 HostPath CSI。独立网络、域名、证书、临时成员、数据库和卷。为确认副本归属，仅在测试 Service 上按标签选择就绪后端，记录唯一 Endpoint 和 Pod UID。未验证自动负载均衡收敛时间、生产存储和生产可用性。

### 步骤和判据

1. 在受控归档 `ben0302-24492ad` 的 `RUNBOOK.md` 指引下，用独占资源准备环境。检查 `evidence/initial` 的两个 Server 就绪且没有 Workspace。执行 `bash run.sh provision`，临时成员通过真实 OIDC 和门户创建环境。首次出现 `preparation_failed`，按原操作续查后就绪。
2. 执行 `bash switch.sh init` 和 `bash run.sh reconnect`。前两次脚本尝试（1797228196、1797228212）因变量遮蔽及修正时的语法错误在登录前结束。修正并检查语法后从头运行。使用 Chromium 经 HTTPS 登录，原生 DSH 导入合成 PDF。每次均在独立浏览器上下文通过门户授权，校验访问、兑换、页面、WebSocket 和 DSH 文件读回。
3. 确认双向帧后切断浏览器专用网络代理的连接，置浏览器离线并检查 HTTP 不可用，等待 3 秒核对原 WebSocket 已关闭。恢复网络，经另一副本登录。再确认双向帧，删除正在代理的独占 Server Pod，最多等待 60 秒观察连接关闭，重新经存活副本登录。以上时间是观测设置，无生产时延承诺。
4. 在三次访问读回后及各次断开或关闭浏览器后共取六份快照。对照 Workspace 绑定、Sandbox、Pod、PVC、PV、重启数、关闭操作和文件摘要。忽略 DSH 自身数据引起的目录总占用变化。

### 实测与追溯

`reconnect-1797228219` 于 06:03:39.395 至 06:06:04.843 UTC 执行。下表时间为各次读回及快照完成时刻。每次签发、兑换、原生页面、WebSocket 状态依次为 200、303、200、101。

| 时刻（UTC）  | 入口副本 UID 前缀 | 原生收/发帧 | 观测                                                                           |
| ------------ | ----------------- | ----------- | ------------------------------------------------------------------------------ |
| 06:04:33.522 | fe6726aa          | 20/6        | 切断 7 条浏览器隧道，HTTP 不可用，离线 3056 ms 时原连接已关闭。                |
| 06:05:23.339 | 7c5c8ceb          | 11/6        | 断网后约 49.8 秒完成重登及读回核对。请求删除该副本后 508 ms 观察到原连接关闭。 |
| 06:06:02.864 | fe6726aa          | 11/6        | 删除请求后约 39.5 秒完成重登及读回核对。入口仍指向原存活副本，未选新补建副本。 |

六次快照中 Workspace `c64aa32e` 绑定同一 Pod `310b25ae`，Sandbox `d9cbd401`、PVC `3a8dd8b3`、PV `0ef2f644` 均未变化（均为 UID 或 ID 前缀）。Sandbox、Pod、PVC 各一个，卷为 1 GiB RWOP。DSH 镜像 ID 为 `sha256:42c184dcfebe2a20f2c46b00f486752d6b91c59b061b8ef18e621923b1886aa0`，与常驻一致。DSH 重启和 `workspace_close_operation` 行数始终为零。三次原生读回和卷内 373 字节 PDF 的 SHA-256 均为 `4d3de32381ae7c78cde888f5f301532238ef4d7fedb0f01869f2a96f0e3cb92d`。

获准访问 A 线归档的复核者可在上述归档目录执行以下命令。查看 `evidence/endpoints`、`evidence/after-exit`、`evidence/reconnect-1797228219.{json,log,mjs}` 和 `evidence/1797228220190-*`。按运行标签和资源 ID 清理独占容器、匿名卷、网络及临时身份文件，见 `evidence/cleanup.log`。常驻前后快照一致。111 份文件校验通过，清单 SHA-256 为 `a4775dbcb23b7097ec65671572302ef1d98f60c2438c9d60dd2897756d90c8c4`。

```sh
sha256sum -c SHA256SUMS --quiet
python3 compare.py 1797228219
cmp before after
```

## 历史隔离验证背景

验收阶段为 BEN-A04，变更基线为 `026f582`。独立 HTTPS 入口、Gateway 副本、PostgreSQL、Kubernetes 及测试成员用于故障注入。入口、Gateway、Provider 和 DSH 均走实际应用路径。

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 `c58277fdda99`。该次浏览器运行的采集窗口为 2026-12-10 04:19:49.774–04:21:23.192 UTC。其他轮次按各自记录。

## 数据库与 HTTP 回归

在隔离的 PostgreSQL 上运行：

```sh
BENTO_GATEWAY_TEST_DATABASE_URL='<独立测试数据库 DSN>' \
  go -C apps/bento-server test -race ./internal/gateway -run '^TestGateway(Postgres)?$' -count=1 -v
```

两个 Gateway 实例使用不同连接池。测试并发兑换同一凭据，核对一次 `303` 和一次 `404`，从任一副本使用签发的会话，验证主机隔离、过期、绑定变更和登录撤销。测试后停止专用 PostgreSQL。实际 DSH Web、Pod 和 PVC 取证见下一节。

## 隔离联验结果

2026-12-10 用候选 `c58277fdda992773335ae7d213f8a41391b1f0d1` 在隔离环境执行。Chrome 120.0.6099.199 和 Playwright 1.65.2 负责浏览器取证。存储侧使用 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。首次进入时副本 0 签发、副本 1 兑换，原生 HTTP 200，原 WebSocket 收到 5 帧。两个独立 Bento Server 进程共用 PostgreSQL 17，单个测试 HTTPS 反向代理给门户域和环境域分流。已登录浏览器使用原生 DSH 0.2.2-rc.5 和 K3s v1.34.1+k3s1 的实际 Pod。专用签名 OIDC 的登录及回调固定到同一副本。测试入口部署在单节点，使用隔离反向代理，核准目标的 Ingress Controller 和跨节点部署仍待验收。

| 操作             | 观察结果                                                                                                                                                              |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 跨副本兑换和复用 | 副本 0 签发，副本 0 和 1 并发兑换得到 `303`、`404`。另一次副本 0 签发、1 兑换返回 `303`，环境 Cookie 在两个副本均可使用。                                             |
| 活跃浏览器断网   | Chromium 进入离线，试验浏览器的代理隧道断开，原 WebSocket 关闭且 HTTP 请求失败。恢复后经同一入口重新授权，WebSocket 从副本 0 切至 1，收到 5 帧，原生页面 HTTP `200`。 |
| 活跃代理退出     | 确认新连接由副本 1 代理后终止该进程，原 WebSocket 关闭。副本 0 签发、兑换并代理新 WebSocket，收到 5 帧，原生页面 HTTP `200`。                                         |

每次故障后回读同一 Workspace、Sandbox、Pod、PVC 和 PV 标识，实际 Sandbox 和 Pod 数始终各为 1，关闭操作数始终为 0。浏览器断网和进程退出分别用 21.648 秒和 20.715 秒完成重授权、连接及身份对比。时间包含测试探针与 Kubernetes 取证。测试启动期间处理了隔离容器首次展开超过 CRI 创建时限的问题，故障注入在原生 DSH 就绪后才开始。

回放包记录了脚本、集群准备和执行步骤。现存材料缺公开产物入口，复验使用下列步骤。开发状态为「已实现」，核准目标验收为「受阻」。

## 绑定关联

- Workspace ID · `5e54d2f2-09ed-42d8-b7cd-6e2b7430a332`
- Sandbox UID · `74720de8-8b7e-4ef5-9190-accb334a6e79`
- Pod UID · `81ffb2ac-4e71-4ad5-9173-4d9c0556f5ec`
- PVC UID · `c8bb6493-1d03-48c1-84a3-491d4dd5f689`
- PV UID · `5cb30d62-8de4-42b0-9e64-b68ba0a6d5c6`

## 浏览器与 Kubernetes 联验

1. 记录目标配置及镜像提交，确认门户域和环境通配域走同一个 [HTTPS 入口](../../../deploy/kubernetes/platform/ingress.yaml) 和 Bento Service，两个 Gateway 都就绪并共享 PostgreSQL。使用 [浏览器和 Kubernetes 取证配置](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口) 中的原生 DSH 与观察权限，使用本次专用成员。
2. 登录门户，从默认 Workspace 打开 DSH。等到浏览器建立原生 WebSocket（HTTP `101`）并可执行实际操作。记录入口所选 Gateway、Workspace ID、Sandbox/Pod UID、PVC/PV UID。按 Workspace ID 与专用命名空间全量列出实际 Sandbox 和 Pod，作为实例数基线。记录当前关闭操作快照。
3. 在活跃连接上使 Chromium 的该会话进入离线状态，确认已有 WebSocket 实际关闭和 HTTP 不可用。恢复在线，从门户为同一 Workspace 重新授权，观察新票据兑换及新 WebSocket。以入口日志核对新连接命中健康副本，核对 DSH 可继续操作。回读 Workspace、Pod、PVC/PV、实例数和关闭操作，确认与基线一致。
4. 再次在活跃连接上确认代理目标和 Pod UID。终止实际代理该连接的 Bento 副本，观察原 WebSocket 关闭。通过同一 HTTPS 入口重新授权，确认由余下健康副本处理并建立新 WebSocket。再次回读原身份、实际实例数、关闭操作，并确认原生 DSH 可继续操作。
5. 为跨副本验证保留入口的副本归属证据。由 A 签发，分别向 A 和 B 并发提交相同票据，核对只有一次 `303`，再用获得的 Cookie 分别访问 A 和 B。归档状态码和副本归属。证据中移除凭据、Cookie 和带票据的 URL。
6. 记录时间、故障注入方法、恢复耗时、每次重连前后身份与后端实例数、两个 Gateway 的身份和测试结果。归档后清理本次实验独占的部署资源和测试数据。全量断言在核准目标通过后才提升 Readiness 验收状态。

本次回放使用同副本主动取消。当前实现及跨副本撤权证据见 [BEN-01-04](BEN-01-04-REVOCATION-VERIFICATION.md)。升级时原进程内票据和 Cookie 需要通过门户重新授权。

## 历史验收记录

BEN-03-02 已在本线隔离 HTTPS 入口、两个 Gateway、共享 PostgreSQL 和原生 DSH Kubernetes 环境中验证。浏览器断网和实际代理进程退出后，健康副本重新授权并建立原生 WebSocket。Workspace、Pod、PVC/PV 标识一致，Sandbox 和 Pod 各一个，关闭操作为零。跨副本一次性兑换和环境会话复用已实测，核准目标部署尚待验收。跨副本主动取消已建立的流继续由 BEN-01-04 跟踪。
