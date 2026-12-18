# K8S-P04 沙盒与存储故障

## 2026-12-18 BF6 功能判定

旧写入权保护和原卷恢复取得证据，故障中对照用户受影响，整项受阻。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

先核对 run2/observer.log、cross.log 正常迁移，再以 run3/release-observer.log、rejoin.log 验证卸载前拒绝。原卷重开 31.413 秒。run4 依次执行 `bash run4/guest s2 writer`、恢复观察、`bash run4/storage-test`，两轮之间恢复六节点和三卷。入口 ≤60 秒、Workspace ≤10 分钟、已确认写入 RPO 0，任何时刻至多一个有效写入端。

## 观测与限制

- 17:25:44–17:26:49 对写入节点 s2 的 eth0 出向丢包 100%。节点 NotReady，写入卷状态未知，另外两卷降级。停止操作 d96552bd-2e63-42a8-ba02-9e1e47315c81 重投返回同一 ID，未决重开 409，原 Pod 仍在，写入权未释放。对照成员 3 有 18/44 次探测异常。成员 2 主动停止后的非就绪也计入原始日志，不作为纯故障率。
- 未强拆卷。17:27:45 在旧实例退出和卸载后由真实观察器确认，再通过调度标签定向重开到 s1。17:28:34 完成，17:28:40 读回，距故障约 176 秒。Pod UID 从 4d58eaa0-57a3-4ae4-97d1-a9a7f3cbdbc3 变为 55f57b7d-e20f-419a-bfda-25525dc1546a，沿用原卷 pvc-6b2f49f0-842d-4574-aa28-716973472905。见 writer.snapshot6/7、writer.log、observer.log、resume.log、writer.health。仍缺永久失联时自动隔离、未确认写入及无人工干预恢复证据。
- 17:29:46–17:30:34 s2 无工作区和卷引擎，单独隔离 Longhorn 实例管理器的副本出向链路，丢弃 185 包。三卷降级后各恢复 3 RW。两名成员各 60 轮无异常。故障中上传 1 MiB 耗时 8.531 秒，读回 109 ms。原小文件校验器拒绝大文件后用二进制 RPC 再次完整读回，SHA-256 为 a0c68ace4ed3db32303ec1dc3a4ab354bb56508968fb76639492ae92a0e8388d。见 storage.restore、storage.snapshot7、storage.replica-after、storage.log、during.read、binary.log。单样本不计算 P95，未破坏实体磁盘。

- 迁回时观察器 17:36:47 因原卷尚未卸载而拒绝，17:36:52 才发布隔离证据。17:37:42 成员 2 已回到 s2，Pod UID 05f8f72d-68b3-49f1-8f6f-f20f836c3031。六组各两份文件共 12 份校验通过，另核对故障中上传的 1 MiB 内容完整。见 home.task、home-observer.log、home.read、home.binary。

单独隔离副本链路未覆盖整台存储节点失效。不能由抽样摘要推断所有已确认写入 RPO 0。

## 对照成员故障隔离未达预期

按 run4/writer.log 中成员 3 的同轮门户 HTTP 200、状态 ready 和 DSH HTTP 200 联合判断。以 17:25:44 为故障起点，单次请求预算 2.8 秒。

- 17:25:47 首次观察到异常。17:26:10 两项同时成功，距故障约 26 秒，但随后又出现超时、provisioning 和 DSH 401。
- 17:26:49 网络恢复，17:26:50 仍出现 DSH 401。17:26:52 首次进入此后至采样结束均成功的区间，距故障约 68 秒。

44 次中 18 次异常。第 60 秒后仍有失败，不能据此确认入口持续可用，也不能把 68 秒当作连续中断时长。成员 2 的 176 秒是原文件读回时间，单独判定。故障影响了非目标成员，尚未定位共享网络、管理路径或授权检查各自的影响。
