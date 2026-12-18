# K8S-P05 生命周期异常

## 2026-12-18 BF6 功能判定

重复操作与保护状态已验证，跨副本接手和完整异常矩阵待验。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

run2/life.mjs 模拟停止回执丢失，同键重投得到原操作 `8d43cf56-8270-4fbf-803b-15f1f88f1fce`，未决重开 409。并发重开返回同一操作。见 life.log、cross.log。再按 run3/hold.mjs、finish、release.mjs、backend 顺序核对操作 ID、实例、卷及告警。

## 观测与限制

1. stop 操作 3dba759a-7b5b-4343-9f74-be67185cbda5 在真实 15 分 0.296 秒生成确认工单和告警 13。运营账号读取 200，普通成员 403。观察器出具证据后系统以 write_release_confirmed 结案，告警解除，原卷读回成功。见 hold.log、finish.log、case.log、observer.log、resume.log。
2. release 操作 15736120-b39d-4d5b-bd80-2ff08862087c 丢失浏览器回执后重投同一 ID，未决重开 409。数据库从创建到写入权确认 18.032 秒。计时脚本在释放完成后因变量作用域错误退出，核实数据库后从原状态并发重开，同一操作 a030e41f-3f07-4a6f-bc3e-19599834c43d，未将分段结果当作一次完整时延。见 release.log、check5.log、rejoin.log。
3. 独立命名空间 bf6-r3-receipts 的真实 K3s / Longhorn 测试中，第一次提交前断开，确认没有卷。随后丢弃已提交的创建与停止回执，重试仍只有一个 PVC、一个 Sandbox、一次 suspend，缺隔离证据时仍待确认。测试通过后核对 UID 清除本次临时命名空间及临时卷。见 backend.log、events、cleanup.log。
4. 迟到关闭、缺卷、错误挂载、归属错误、容量不足、启动失败、修复后重试另用隔离 PostgreSQL 与受控 Provider 输入覆盖。见 negative.log、extra.log、portal.log、candtest.log。没有破坏在线卷。
