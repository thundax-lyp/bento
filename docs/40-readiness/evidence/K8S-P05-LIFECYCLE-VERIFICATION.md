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

## 2026-12-21 BF6 写入权与重投

基线及故障条件见 [P04](K8S-P04-SANDBOX-STORAGE-VERIFICATION.md#2026-12-21-管理链路隔离与复测)。在写入节点网络中断期间停止，重投返回同一操作 `ef319547-9b01-45df-a62a-f2b1c2fb8f00`，HTTP 均为 202。未决重开 409。旧端隔离观察器确认后，并发重开沿用同一操作。调回原节点时再次投递停止两次，均返回 `15d7e9f3-fe8c-4875-86f4-7606e1438068`。10:20:00 重开被拒，10:20:08 卷未卸载时观察器拒绝，10:20:12 确认回收。两次并发打开均返回 `093ab44c-3d13-43aa-8f85-427d6baa72e4`。10:20:43 迁回原节点，六份文件的原路径校验通过。

run5/stop.log、observer.log、resume.log、home.task、home-observer.log、home.read。重投与写入保护通过。未记录每个请求的实际处理副本，不能据此认定跨副本接手通过。

## 2026-12-21 BF6 接管期间的操作顺序

run6/stop.log 中相同停止请求两次返回 202 和同一操作，未确认时重开 409。binding.pending 无回收时间，binding.after 显示先确认写入权回收，约 507 ms 后接受新一代重开，两个并发请求对应同一操作。新实例保留原卷。见 [接管时间线](K8S-P04-SANDBOX-STORAGE-VERIFICATION.md#2026-12-21-bf6-失联检测与自动接管)。未单独终止在途操作的处理副本。

## 2026-12-21 持续断电中的停止和重开

run7/stop.log 与 binding.after 核对了原操作重投、未决重开 409、隔离证明发布和回收先于新代受理（约 151 ms）。原 UID 已退出，新实例在 s1 使用同一原卷。见 [断电接管](K8S-P04-SANDBOX-STORAGE-VERIFICATION.md#2026-12-21-bf6-原节点持续断电接管)。

## 2026-12-21 共享库回切后生命周期复核

run8/exit.log 和 exit-fence.log 记录退出、等待隔离、保留、取回和资格恢复，14:11:01 原文件读回，rejoined.health 显示两集群就绪。P03 使用独立验收表观察提交前后重投，不能替代 Bento 分配或停止操作在提交过程中切主的断言。

## 2026-12-21 BF6 跨副本与异常矩阵

实现基线 `561fd621bc2cb1fe7c6d2c907a3741e33bc0c51d`。执行人 Codex，使用已授权的 BF6 合成成员。按[验收手册](../BF6-ACCEPTANCE.md)执行。run9/before 的三个 server 镜像 ID 均为 `sha256:9b7f9749ab47fad3c0af206edbec351a1b5ae1c13685bcc3e7f903760ba27a0a`。run9/r6.sha 与 checkout.sha 的 64 个非测试 Go 文件逐项相同，清单 SHA-256 为 `ab17df876e16110b7bc1988c13cffe1175f82a3069c45b17b9c446d361d24be7`。Go 1.25.3、CGO_ENABLED=0、go build -trimpath 重建服务端与该镜像内二进制逐字节相同，二进制 SHA-256 为 `4b8a22873d436faf2281d89d0fa31f211d42ac2128285f7dd23d5e81139ee013`。见 trace、repro.log。该对应关系仅覆盖本轮服务端。

### 副本 A 退出后由 B 续查

14:27:54 两条独立转发分别锁定不同 Pod，均返回同一工作区 ready。A 受理停止，测试程序记录回执但不交给业务调用端。14:28:26 核实 A 已删除且 B 的 UID 未变，14:28:27 B 同键重投 202，续查 200。A、B 和普通入口均返回操作 `b70e0d6c-1a6f-4218-b410-73a25d0592c3`。未确认重开 409。14:28:31 发布隔离证明，数据库 14:28:33.737305 确认旧写入权回收，33.783645 接受新一代。两次并发重开均返回 `1240349d-dbd4-4b72-adf6-e33c65cca73f`。新 Pod 唯一、UID 已变，原卷不变。14:29:09 和 13 两成员原路径摘要一致，三个副本恢复并还原调度标签。

见 run9/map、seed.log、pre、start、task、cross.mjs、cross.log、observer.log、after、read.log。A 的回执由测试端截留，未模拟网络断线。B 接手指重投与续查；没有记录哪个后台副本提交了最终状态。

### 断言与证据边界

| 断言                                     | 证据与结论                                                                                                                                                       |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 并发首次打开、停止与重开冲突、迟到结果   | run9/candidate.log 中 TestConcurrentDefaultOpenHTTP、TestLifecycleCompetitionAndLateCloseHTTP、TestOpenOperationPollDoesNotRetryAfterClose 通过                  |
| 绑定不一致与拒绝路由                     | TestPortalBindingMismatch 的 UID、归属、Provider 错误及错误挂载分支通过，TestAdvanceCloseUsesOriginalBinding 验证操作目标                                        |
| 缺卷、挂错、容量不足、启动失败与修复重试 | run9/overlay.json 只替换测试文件。TestReopenReservesAndPublishesOriginalVolume 在 stop 与 release 路径逐项保持关闭，恢复正确观察后原卷可重开，重复请求找回原操作 |
| 持续未知与告警                           | TestPendingConfirmationCases 检查持久状态，真实时钟实测单列                                                                                                      |

run9/matrix.log 为首轮，candidate.log 是对上述已核对源码的独立 PostgreSQL 17 复跑。受控 Provider 输入只证明应用处理结果，不代表真实调度器资源耗尽或 CSI 挂错。

## 2026-12-21 真实时钟与工单

北京时间 14:34:08.829 创建停止操作 `47fa89a7-ab5c-4726-ae1a-d99d481772a5`。run9/hold.task 记录 14 分 51 秒仍未提醒，按数据库 reminded_at 减 started_at 为 15 分 0.443807 秒。告警 141 于 14:49:09.512 打开，关联同一操作。run9/case.log 中运营查询 200、普通成员 403。补交隔离观察后，14:49:22.549 系统以 write_release_confirmed 自动结案，告警约 5 ms 后解除，原操作成功。未据此推断外部通知送达。

用户于当日明确核准上节同版本独立 PostgreSQL 17 和受控后端对迟到结果、缺卷、错误挂载、容量不足、启动失败与修复后重试的等效验证。沿用范围仅限 P05 应用行为，真实 CSI 故障、物理三机和其他验收项不在范围内。

run9/resume.log 记录并发重开归并、原卷绑定及 LIFECYCLE_OK。read2.log 两份样本摘要均匹配。held.audit 记录停止和重开各 20 项成功、未结工单与活动告警均为零。

### Kubernetes 后端回执复跑

run9/backend.log 中 TestBF6Receipt 通过。专用命名空间使用可回收测试卷，faultbin/kubectl 在 PVC 提交前拦截一次，在真实 Sandbox 创建和暂停提交后分别截留响应。events 记录一次提交前拦截、一次 PVC 创建、一次 Sandbox 创建、一次暂停。重投找回原绑定，无隔离证明时停止仍待确认。isolated.log 记录身份核对、命名空间删除及 PV、Longhorn 卷消失后的 CLEAN。

**本轮判定为已实现、通过。** 按[清单](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p05-生命周期重投冲突与不明确结果)合并上述 BF6 实测与经核准的应用断言。12 月 18 日结论保留为历史记录。
