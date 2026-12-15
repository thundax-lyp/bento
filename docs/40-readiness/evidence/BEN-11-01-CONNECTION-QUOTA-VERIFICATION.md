# BEN-11-01 单用户资源耗尽

## 2026-12-15 双成员功能验收

用户经 MASTER 答复“核准上述功能验收范围”。A 线独立 K3s 双副本、真实 OIDC 和原生 DSH，两名合成成员并发。每人一个可写环境、六条应用长连接，PDF 单件 256 KiB、Workspace 导入总量 1 MiB。只判定这三种限制、对照可用性、数据一致性和实际清理后的复用。生产峰值和容量另验。

### 构建及复跑条件

本仓库 `596e8e3e01ea32a5a9432d25abf9f505cd2d0f26`，Go 1.25.3，`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C apps/bento-server build -o "$RUN_ROOT/server" .`。将二进制装入 K3s 基础镜像并写入 revision 标签。按同一提交的 `deploy/images/dsh` 构建原生 DSH 0.2.2-rc.5。两个 Ready 端点均比对标签、运行镜像和进程，两个沙盒均核对 imageID。

- Server imageID 为 `sha256:fa0cd023ab7ce1db7531d9bf0a962deaf2bf0284b6f340c46593823ba785381e`，进程 SHA-256 为 `8a2f988e27f9488637e4863347039a5ef7e6dfe24a497b67ed88e8736cc45164`。
- DSH imageID 为 `sha256:9281d4b32b29f2aa5b2d3ddd73080cbe2c11e0b8f6f46d95dc69a7febb75eda9`。

独立单节点 K3s v1.34.1+k3s1，Agent Sandbox v1.0.10，两个 64 MiB RWO HostPath CSI v1.17.1 卷，PostgreSQL 17.11 空库，Keycloak 26.8.2 独立 realm。先等容器运行时再导入镜像，预建 realm 导入目录，使用固定版本控制器清单。首次启动 OIDC 尚未就绪，副本重启后均 Ready。通过端口转发和回环 TLS 访问，登录走真实授权码回调，两个成员各收到 303，经不同副本打开返回 202。通过 access 兑换入口，在 Chromium 中等待原生 WebSocket 101 和双向帧，文件操作用页面同源请求。每次等待就绪或释放最多 120 秒，最终轮原生帧 60 秒，附加握手 30 秒。只作功能观察。

### 断言与结果

1. 从 `/api/bento/workspace-pdf/limits` 读取 262144 和 1048576。A 按不同文件名和摘要上传四份各 262144 字节的 PDF，均为 201。第五份返回 507 `workspace_quota_exceeded`。同批 B 按摘要查原件返回 200，新上传返回 201。A 原件核验 200。按版本删除第四份并查得 404 后，第五份重传 201、核验 200。未填满底层卷。
2. 按 [Bento Server 接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md) 的单默认 Workspace 约定，在 A 已有可写环境时，对两个副本并发提交不同幂等键的 `POST /api/v1/workspaces/default/open`。两次 202 均返回原操作 `c47d8906`（前缀）和 `succeeded`。按成员核对 `default_workspace` 的 Workspace、操作、卷与实例均未变，Sandbox、Pod、PVC 每人各一，前后 UID 集合相等。B 同批获取访问入口为 200。以相同操作 ID 和原绑定识别复用，接口不提供第二可写环境申请。关停冲突另计。

3. 原生页面各占两条。按成员查询 `gateway_connection_slot`，A 从浏览器补四条 WebSocket，逐次 101，计数 3、4、5、6。用 A 当前应用会话经另一副本请求第七条，返回 429 `member_connection_limit`，仍为 A 六条、B 两条。同批双方原件按摘要查得 200。关掉一条，等计数为五再补连，101 后回到六。关闭附加连接后回到两条。
4. A 停止返回 202，另键打开返回 409 空正文，回读摘要为 closing，B 原件核验 200。409 仅表示关停冲突。旧 Pod 已消失时原绑定仍为 closing，未标记 released。未启用物理计量，观察器 watch 模式没有目标，改用 `observe` 从原关停操作与当前绑定只读取得 StopTarget，交给节点 `hostpath-fence` 单次核验 CRI 和 CSI 卸载，05:40:10 UTC 发布回执。数据库从 05:39:31.401 受理至 05:40:16.558 确认写入权回收，约 45.16 秒。此时只剩 B 的 Pod 和两条长连接，A 原 PVC 仍在。见 `closing.log`、`receipt.log`、`confirmation.log`、`reopen.log`、`close.log`。
5. A 重开 202，新操作 `f70cd84e`，Workspace 不变，Pod UID 前缀由 `18c7a1cc` 变为 `21f1f718`，原 PVC/PV UID 前缀仍是 `e66c5fa9/1d63c623`，B 仍为原实例 `af940cde`。原生页面重连 101。首次并发读回时 B 成功，A 页面出现 `Failed to fetch`，原因未定位。两浏览器退出后持久槽位为零。直接核验新 Pod 挂载卷，四份文件与上传回执的 SHA-256 全部一致。见 `post.log`、`files.log`。
6. 保持重开后的绑定与原卷，`RESUME=1` 运行 `read.mjs`，两成员重新登录、打开并建立原生连接。交替查询 A 四份和 B 两份文件，六次均以原 SHA-256 查询并返回 200，浏览器关闭后数据库槽位归零。再以 `retry.mjs` 重新登录，逐份核验后并发查 A 第一、第五份和 B 第一份，三次均为 200，退出后槽位归零。该次复测没有重现首次重连后立即读取的时序。见 `read.log` 和 `retry.log`。

### 复跑与偏差

受控原件由 A 线按 `ben1101-596e8e3` 归档。前三轮为静态 HostPath。首轮 `first.mjs` 的存储和文件对照通过，但低估原生页面连接数，到六条后再等待成功握手超时。第二轮 `second.mjs` 追加握手等待 5 秒超时。第三轮 `third.mjs` 在按实际计数补足、延长脚本观察窗后取得另一副本的 429。静态卷无 CSI 回执，Pod 消失后仍为 closing，120 秒未释放，未据此判定复用。见 `one.log`、`two.log`、`three.log` 和 `state.log`。

最终轮换用新库和命名空间，安装独立 CSI 及 [回执配置](../../../deploy/kubernetes/fence/receipts.yaml)，配置 `BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence`，节点运行本提交 `cmd/hostpath-fence --watch`。按 `SHA256SUMS` 核对脚本，以独占集群配置运行 `BENTO_ROLLOUT_TEST_KUBECONFIG=k node fourth.mjs`，打开受理后同配置加 `RESUME=1` 运行 `parallel.mjs` 和 `poll.mjs` 查询原操作。CSI 注册前首次供卷失败，重试绑定成功。DSH 启动中查询曾返回 `preparation_failed`，随后两 Pod Ready，同一操作成功。见 `four.log`、`parallel.log`、`poll.log` 和 `ready.log`。

BEN-11-01 在上述核准范围通过。单节点和本地转发不覆盖双集群入口、生产容量、传输并发上限及持续负载服务目标，另按 [K8S-P02](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p02-峰值定容服务目标与过载隔离) 验证。

## 开发验收与复跑

本轮在 `/Volumes/storage/workspace/bento-b` 的 `codex/ben-11-01-connection-quota` 上执行，起点为 `74f52f179f30c2ab47ea121c409f61c073bf2c4b`。核对两个独立进程的 Gateway、共享 PostgreSQL 17 和可持续推送的上游 HTTP 夹具。使用两名成员的存量环境绑定形态和数据库中写入的 Gateway 环境会话。覆盖正常 Gateway 代理路径和持久计数，身份签发和原生 DSH Web 由既有验收覆盖。

在独占 PostgreSQL 库上执行以下命令。用本次测试数据库的连接地址设置 `BENTO_GATEWAY_TEST_DATABASE_URL`。测试会创建 Gateway 表、写入测试授权、故意终止一个测试 Gateway 进程并按进程归属清理记录。

```sh
go -C apps/bento-server test -race ./internal/gateway \
  -run 'Test(ConnectionQuotaPostgres|GatewayPostgres)$' -count=3 -v
npm run check
```

| 观察点     | 开发验收结果                                                                                                                  |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------- |
| 授权与握手 | 撤权、跨域使用其他成员的授权、上游拒绝握手均未留下槽位。存量授权、原绑定校验及跨副本入口兑换复用既有 Gateway 测试。           |
| 并发与计量 | Alice 先持有一条 SSE，再用两个会话经两个 Gateway 同时发出 12 个 SSE 或 WebSocket 请求。合计五个额外请求获准，七个返回 `429`。 |
| 控制成员   | Alice 已占满六个槽位时，Bob 仍可读取对照文件内容并打开 WebSocket。伪造的成员请求头不改变计量归属。                            |
| 断开与重试 | 客户端主动关闭后释放额度。模拟一次带取消上下文的额度删除，再重试确认成功。                                                    |
| 进程中断   | 强制终止一个 Gateway 后，另一副本继续计入其持久记录。等测试进程退出、上游观察到连接关闭，再定向回收一个槽位并重试成功。       |

已验证的文件大小、在途额度和原路径保护可复用 [A02 文件证据](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md)。环境重复分配与原卷写入权分别由 [BEN-02-02](BEN-02-02-OPEN-VERIFICATION.md) 和 [BEN-05-04](BEN-05-04-NODE-PARTITION-VERIFICATION.md) 覆盖。本轮文件读取对照来自 HTTP 夹具。核准入口、原生 DSH 与实际文件负载同场施压、故障条件下的生产服务目标和配额值留在 P02。

## 配置与中断收口

`BENTO_MEMBER_CONNECTION_LIMIT` 是同一成员在所有 Gateway 上的 SSE 与 WebSocket 合计上限。开发缺省和隔离测试值为 6。上线使用核准配置，各副本取相同值。首次启用时应先排空旧版 Gateway 上的长连接，确认旧版不再接入应用流量，再使用限额作为容量边界。

Gateway 在启动日志登记本进程的 quota owner ID。确认代理端关闭后，正常路径删除槽位。已确认关闭但删除失败时，由原 Gateway 重试。旧进程失联期间，数据库中的记录继续参与限额。节点失联、授权过期、数据库断连和时间推移都不足以确认连接已经关闭。

进程中断时，先用启动日志把 owner ID 对应到具体实例。核对对应实例已退出或隔离，且上游连接已全部关闭，再由具备数据库权限的运营人员核对 `gateway_connection_slot` 中该 owner 的记录。按已确认的 `owner_id` 删除对应记录，核对删除数量，再用原成员会话验证释放后的复用。证据不足时保留记录。复跑使用本轮独占的数据库及测试进程，验收结束只清理这些资源。

## 历史验收记录

2026-12-11，BEN-11-01 在隔离双进程 Gateway 与 PostgreSQL 17 上核对同一成员的 SSE 和 WebSocket 合计额度、独立成员文件读取、握手和主动退出后的释放，以及进程中断后的定向回收与重试。文件额度和唯一环境复用既有证据。开发验证值为 6，核准配置和生产负载验收仍待验证。
