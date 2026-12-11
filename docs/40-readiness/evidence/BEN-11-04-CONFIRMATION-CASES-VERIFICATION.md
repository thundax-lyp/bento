# BEN-11-04 长期待确认开发验证

- 范围为 BEN-11-04 开发验证。checkout 为 `/Volumes/storage/workspace/bento-b`，起点 `229647aebca74f2f9f8c4e3eca0f351e8d887916`。仅本任务分支、独占 PostgreSQL 17.12 实例和测试 schema。
- 使用 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向隔离 PostgreSQL，运行 `go -C apps/bento-server test ./internal/workspace -run TestPendingConfirmationCases -count=1 -v`。测试对首次分配、停止、释放、重开、退出和销毁设置同一个受理时刻，验证 59.999s 无提醒，60s 两副本竞争后各有一条。首次分配、重开和销毁重投仍返回原操作，推进重试时间也不会移动提醒起点。
- 从注册后的 HTTP 路由验证运营权限、成员隔离及成员结案响应。持续未知期间，Workspace 访问检查均拒绝进入，销毁锁拒绝重开。首次分配、关停和重开通过现有服务推进；退出复用其关联关停结果；以合入 PR #99 的主干复验，销毁由现有受理入口在旧写入权待回收时持久锁定，关停完成前工作器不执行删除。用现有工作器和测试 Provider 验证删除结果未知、在线删除完成和存储回收回执分别推进。收到回收证据后结案。已有首次分配提醒在绑定失配期间保持待处理，可信绑定恢复后结案。各结案具有可追溯操作 ID、结案时间、证据类型、残留项与后续动作。后续重复核对保留原审计。
- 运行 `npm run check`，并在同一隔离库执行 Workspace 与 Server 包测试。工作器以 PostgreSQL 时钟判断阈值，回归使用注入的观测时刻验证边界。
- 结案只依据现有持久生命周期状态。销毁受理、执行以及删除判断沿用原实现。容量恢复与备份保留仍属独立验收。
- 目标环境还需核准并验证生产通知渠道、投递／升级时限、运行故障接手和人员处置演练。入口链接见[生产 P05](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p05-生命周期重投冲突与不明确结果)。
