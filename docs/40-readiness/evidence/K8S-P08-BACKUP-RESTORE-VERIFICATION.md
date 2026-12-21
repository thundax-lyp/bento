# K8S-P08 备份与恢复

## 2026-12-18 BF6 功能判定

同机备份与隔离恢复有样本证据，独立故障域、30 天保留及正式恢复目标仍受阻。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

按 run2/RUNBOOK.md 使用 backup、restore、verify、guard。p2 上 MinIO 保存三份卷备份，均为 Completed。隔离还原三卷和数据库，恢复卷单副本，样本卷四个文件摘要匹配。操作人员在隔离恢复库执行 run2/guard。脚本加载 replay-guard.sql 后显式删除 19 条登录会话和 21 条网关授权。清理后会话数为零，未验证身份的插入被拒绝。见 backup.log、restore.log、verify.log、guard.log。

## 观测与限制

上述结果分别证明脚本清理和已安装保护规则的拒绝行为。尚未证明系统能在无人介入时自动清理、回放增量记录并在开放前完成保护检查。

恢复检查 Pod 已撤，三块恢复卷保留并卸载。run4/final.check 复核备份状态，final.health 区分在线卷与恢复卷。没有证明独立介质、销毁后增量重放、缺证锁定及正式规模下 4 小时 RTO 和 24 小时 RPO。

## 2026-12-21 BF6 隔离恢复点复核

与 [P04](K8S-P04-SANDBOX-STORAGE-VERIFICATION.md#2026-12-21-管理链路隔离与复测) 同一批次。复用 12 月 18 日的隔离恢复库及三块恢复卷。只读事务查得三个工作区、零登录会话、零网关授权。先前已由脚本清理，这次未重复清理。三份卷备份为 Completed。以临时只读挂载核对原有四个样本，路径和 SHA-256 与 run2/copy.sha 一致。临时 Pod 按 UID 核对后删除，三卷已卸载。

原件为 run5/recovery、recovery.log、copy.sha 和 run2/read.yaml。本次只证明已有恢复点仍可读。未生成新备份、重做数据库恢复或证明 24 小时 RPO、4 小时 RTO、30 天保留及撤权销毁记录重放。

## 2026-12-21 BF6 回迁后复查

10:51 在隔离恢复环境再次比对既有四个样本，run6/copy.sha 与 run2/copy.sha 一致，run6/recovery.log 记录 RESTORE_MATCH 和临时读取 Pod 删除。未生成新备份，未验证本轮新增登录数据库的恢复。

## 2026-12-21 断电接管后恢复点复查

run7/recovery.log、copy.sha 复查既有隔离恢复点，四个文件摘要和基线一致，临时 Pod 已删除。未验证故障前最新写入的跨介质恢复或登录库备份。

## 2026-12-21 共享库切换后复核

run8/backup.log 为切换前共享集群物理备份校验及 bento、bf6login 两份逻辑备份目录读取结果。run8/recovery.log 和 copy.sha 为切换后独立检查此前隔离恢复点的四个样本，RESTORE_MATCH 后移除临时 Pod。两组证据用途不同，仍缺本次新备份的隔离恢复与业务恢复计时。

## 2026-12-21 BF6 第九轮复核

run9/recovery.log 中既有恢复库为 3 个工作区、0 会话、0 授权。临时只读 Pod 核对四份文件，run9/copy.sha 与 run2/copy.sha 一致，RESTORE_MATCH。按 UID 复核后删除，命名空间无剩余 Pod。未创建新恢复点。
