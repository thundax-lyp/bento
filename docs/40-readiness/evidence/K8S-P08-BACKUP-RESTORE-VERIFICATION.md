# K8S-P08 备份与恢复

## 2026-12-18 BF6 功能判定

同机备份与隔离恢复有样本证据，独立故障域、30 天保留及正式恢复目标仍受阻。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

按 run2/RUNBOOK.md 使用 backup、restore、verify、guard。p2 上 MinIO 保存三份卷备份，均为 Completed。隔离还原三卷和数据库，恢复卷单副本，样本卷四个文件摘要匹配。操作人员在隔离恢复库执行 run2/guard。脚本加载 replay-guard.sql 后显式删除 19 条登录会话和 21 条网关授权。清理后会话数为零，未验证身份的插入被拒绝。见 backup.log、restore.log、verify.log、guard.log。

## 观测与限制

上述结果分别证明脚本清理和已安装保护规则的拒绝行为。尚未证明系统能在无人介入时自动清理、回放增量记录并在开放前完成保护检查。

恢复检查 Pod 已撤，三块恢复卷保留并卸载。run4/final.check 复核备份状态，final.health 区分在线卷与恢复卷。没有证明独立介质、销毁后增量重放、缺证锁定及正式规模下 4 小时 RTO 和 24 小时 RPO。
