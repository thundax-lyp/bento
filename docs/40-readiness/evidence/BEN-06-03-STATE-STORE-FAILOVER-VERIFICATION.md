# BEN-06-03 状态存储切换

适用 BEN-A04、BEN-P01，变更基线为 `c992ecc`（含 #67）。本轮验证隔离 PostgreSQL 物理主备、真实 HTTPS 门户和可控 Provider。

## 版本与验证条件

保存记录的 [PR #69](https://github.com/thundax-lyp/bento/pull/69) 最终候选为 `4f6d111cc829`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 实验步骤与复跑入口

准备支持物理流复制的 PostgreSQL 17 二进制，以普通用户从仓库根目录执行。测试自行建立数据库、身份服务和 HTTPS 入口。

```sh
BENTO_TEST_POSTGRES_BIN="<PostgreSQL 17 bin 目录>" \
  go -C apps/bento-server test -race -run '^TestStateStoreFailoverHTTPS$' -count=3 -v ./internal/server
npm run check
```

[验收测试](../../../apps/bento-server/internal/server/state_store_failover_test.go)为每组单独执行 `initdb` 和 `pg_basebackup -X stream -R`。两实例绑定独立的 loopback 端口，数据目录由测试独占。主库使用同步流复制和 `synchronous_commit=remote_apply`。同一个 Bento HTTPS 服务实例用 lib/pq 的双地址连接及 `target_session_attrs=read-write`，切换时不重启应用。会话走真实 OIDC 回调和 PostgreSQL 会话表，Provider 使用可计数的受控分配。

1. 分别登录对照成员和故障成员。对照成员打开 Workspace，读回成功操作和持久绑定。
2. 提交前组用 INSERT 触发器阻塞于 advisory lock，观察应用事务等待。提交后组暂停备库重放，观察主库应用连接的 `COMMIT` 等待 `SyncRep`，并确认备库 `pg_last_wal_receive_lsn()` 到达主库已刷盘位置。两组此时都从备库查询原键并确认尚不可见。
3. 用 `pg_ctl -m immediate stop` 停止本次实验主库。检查在途 POST、不可写期间重投、已登录门户、Workspace 摘要、对照操作查询和停止请求均返回 `503`，检查未登录请求仍返回 `401`，并确认故障请求未调用 Provider。
4. 提交后组恢复 WAL 重放。对备库运行 `pg_ctl promote`，并确认退出恢复状态。查询对照操作并用对照键重投，确认已成功的操作和绑定维持原身份。检查故障键在两种提交边界上的存储差异，再以同一键重投、查询及再次重投，核对操作 ID、Workspace ID、分配键、`Location` 和 Provider 调用数。
5. 测试关闭两个专属实例并移除临时目录。停库范围仅限测试创建的实例。

## 隔离实测与缺口

2026-12-10 在 macOS arm64、PostgreSQL 17.12 执行。使用 `-race -count=3` 连续通过 6 次切换。两组均收到预期的 `503`。提升后对照操作保持 `200/succeeded`，复用原键仍取回原成功操作。提交前组的故障键无持久记录，恢复后首次受理一次。提交后组在重投前已从接管节点读回原键与原操作，重投返回同一原操作。每组的对照成员和故障成员合计仅有两次 Provider 分配调用。

第三轮中，提交前组的对照操作为 `80a39af9-a143-43e2-876b-0bbce60ba0f7`，恢复后新受理的操作为 `3e37cbd7-e788-42ee-9911-3f509719bc72`。提交后组的对照操作为 `9066e1d8-2306-48e2-94af-8abd71cc0aad`，备库在停主前刷盘到 `0/30B51C0`，重投找回原操作 `b916cd82-f7b0-43bb-a16b-260a17f31760`。

测试实际停止 PostgreSQL 主进程并提升物理备库。数据库故障通过进程控制和复制状态取证。HTTPS 使用本机测试证书，另有本机 OIDC 模拟身份服务及受控 Provider。

开发状态为已实现，核准目标的验收状态为受阻。目标需复用两个提交边界，记录 CloudNativePG 实际版本、同步确认及仲裁、旧主隔离、读写 Service 切换、入口与数据库 TLS、真实后端资源计数和恢复耗时。完整故障域和目标负载取证见 [K8S-P01 / P03](../KUBERNETES-PRODUCTION-CHECKLIST.md)。

## 历史验收记录

BEN-06-03 已在本机 PostgreSQL 物理主备上，经 Bento HTTPS 门户验证提交前和 WAL 已持久化但提交回执未返回时的主库失效。中断及不可写期间返回可重试的 `503`，提升备库后已确认操作仍可查，原键重投复用已持久化操作及后端分配。核准部署的状态库仲裁、旧主隔离、读写 Service 和真实 Provider 联验仍受阻。
