# K8S-P09 升级与运营

## 2026-12-18 BF6 功能判定

滚动暂停恢复、维护和本地告警取得证据，真实相邻版本回退及组织值班闭环待验。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

run2/over.mjs、maint.mjs 触发并解除本地告警，收回临时角色，暂停分配返回 503，对照可用，随后恢复。见 over.log、maint.log。run3/case.log、finish.log 记录 15 分钟升级。通过 run3/recheck、upgrade.mjs 观察有活跃连接时的滚动暂停、恢复及成员查询。

## 观测与限制

## 修复清单及版本边界

本地 codex/bf6-functional-acceptance，基线 183c5f71cf48a6475f34f40ae663136949de4f30，9 个代码及部署变更文件含 4 个新增。无提交或推送。验收环境候选镜像 bf6/bento:183c5f7-r6，run3/patch.tgz 的 SHA-256 为 c11662ae2c0b668b21678ecf73d31c9bdaf4cad11cfdba3e8f907f5598abcad6。

1. 就绪打开超时。对支持的单上下文 HTTPS、CA、令牌 kubeconfig 复用 TLS 连接进行对象点查，其他配置仍走 kubectl。继续逐次查权限和 Pod、卷绑定，处理取消、凭据变化与 Status NotFound。同步修正 route_test.go 的旧命令夹具。
2. r4 滚动期曾出现 502 和 18 条遗留配额记录。核对退役实例、CRI 和上游连接为零后，事务清理 18 条 BF6 合成记录，见 run3/closedslots、reclaimed。r5 加入 SIGTERM 等待在途连接释放、5 秒 preStop、最小就绪时间以及滚动策略 0 不可用和 1 个额外副本。不能据此证明硬崩溃时能自动清理。
3. r5 有一次启动 DDL 死锁重启。r6 将启动事务局部锁等待限为 100 ms，仅对 55P03 和 40P01 在启动期限内以 200 ms 间隔重试整个事务。TestSchemaRetryWhileOldReplicaServes 通过。见 run3/locks、candtest.log。
4. 两次滚动各 135 次查询均 200。r5 同版每次均见 3 条连接，r5 到 r6 的 135 个成员采样中 4 次只见 2 条，其后恢复，不能声称连接从未中断。见 active5.log、active6.log。r6 快速混测 20 轮无失败，打开 P95 2.576 秒，见 go6.log。整小时证据仅适用于 r5。
5. 本地 apps/bento-server 的 go test -count=1 ./...、go vet ./... 和 environment、server、workspace、gateway 四包 race 测试通过，git diff --check 通过。验收环境数据库回归 57 个顶层测试通过、36 个跳过。跳过项不计通过。

尚缺未决操作跨副本接手、后端退役、外部告警和角色审计闭环。

## 镜像追溯

下表为 run3 的 Bento 构建记录。构建日志的镜像 ID 和节点导入记录的 OCI manifest 摘要均为 SHA-256，分别核对。各版本的三个节点导入记录摘要一致。

| 版本 | 构建日志     | 镜像 ID                                                            | OCI manifest                                                       |
| ---- | ------------ | ------------------------------------------------------------------ | ------------------------------------------------------------------ |
| r3   | package.log  | `af198d2c385c4d419b6503b5b0a09ee7750fe58ece644dae49c4b5669572a090` | `d165a0d57f7a0df6f5419d2b2977dfd1162acdba14b12b7e5bdb8d16749d7c4b` |
| r4   | package4.log | `045f6af33f583f201c8fc43ef996137ae5e9f9767f36c7a5cb3159fe3e4d360b` | `6eaf564a01225ad2f75e4be8a3fed2d995406363b3c0b98b0339aa8af24833a8` |
| r5   | package5.log | `cb6d7658df887c62102f34d71583ec4fe9fe1d91c9d319010a0caff4d66a0462` | `f300919ca80033b319f1b3e0080a747067ffaf2ef5377610892e8ebf4a4e3e5b` |
| r6   | package6.log | `9b7f9749ab47fad3c0af206edbec351a1b5ae1c13685bcc3e7f903760ba27a0a` | `9796c19c5d5b6b8bf55561263a5170fea114e42c62801994825dc69ca7203bb0` |

导入记录按 run3/p{1,2,3}.r{3,4,5,6} 定位。构建脚本复用 patch.tgz 路径，当前文件摘要不能反推早期各轮输入。构建和导入记录无法单独证明每个采样时刻实际运行的 Pod 镜像，仍缺完整运行时对应关系。

## 2026-12-21 BF6 告警与角色复核

沿用 r6，平台新增三副本沙盒管理 API 代理，见 [P04](K8S-P04-SANDBOX-STORAGE-VERIFICATION.md#2026-12-21-管理链路隔离与复测)。通过 run2/over.mjs 发起超额连接，两次握手被 429 拒绝。对照成员状态 200。告警 52 在连接释放后以 below_capacity_threshold 解除。普通成员读取告警 403，经数据库角色函数临时授予维护权限后 200，恢复普通成员后 403。投递队列随后归零。见 run5/over.log。

以上覆盖本地告警、读取权限和收回。未证明外部值班送达、正式角色审批和相邻版本回退。

## 2026-12-21 BF6 登录切流后复核

run6/over.log 中超限握手两次 429，对照成员 200，告警接口随角色切换为 403、200、403。记录 68 的解除原因为 below_capacity_threshold，67 为 scope_retired，二者分别保留。仅验证本轮内部路径，未重新执行应用版本发布或回退。

## 2026-12-21 断电接管后告警回归

run7/over.log 中两次连接超限 429，对照 200，告警接口权限随角色切换依次 403、200、403。告警 80 已因容量恢复解除。未覆盖版本发布与回退。

## 2026-12-21 共享库回切后告警复核

run8/over.log 中超限两次 429，对照 200，角色切换前后告警入口为 403、200、403。记录 133 因容量恢复解除。数据库主备切换不计为应用版本发布或回退。

## 2026-12-21 BF6 第九轮复核

run9/over.log 记录两次超限握手 429、容量告警 142、对照请求 200。合成成员查询告警 403，临时维护角色 200，恢复成员后 403。未执行版本回退。
