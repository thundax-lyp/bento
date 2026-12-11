# BEN-11-01 单成员应用长连接配额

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
