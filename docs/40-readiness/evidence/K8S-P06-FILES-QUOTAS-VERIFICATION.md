# K8S-P06 文件与配额

## 2026-12-18 BF6 功能判定

卷满、边界、部分竞争与中断取得证据，生产容量和代理等价性待验。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

首轮 files.log 中 1、10、32 MiB 各一个样本，上传与读回分别为 826/896、1698/1504、6641/3387 ms，摘要一致。32 MiB 加一字节上传有回执，原生读回 workspace-file/too-large。run2/files.mjs、race2.mjs 复核边界和同名同内容 10 MiB 并发上传。两轮各一条 200、一条 429，第二轮读回匹配。见 files.log、race.log、race2.log。

## 观测与限制

run3/space 最初预留不足，后按实际可用空间预留 32 MiB，再写至 ENOSPC。仅清理专属占位文件。通过 bound.mjs 和 change.mjs 检查边界和竞争。

5 GiB 实卷用尽时 HTTP 200 但无成功回执，业务码 session/attachment-invalid。对照成员读写正常，暂存目录前后 4 KiB，回收后可用空间恢复到 4,883,532 KiB。64 MiB 上传成功，多 1 字节 413，32 MiB 读回成功，多 1 字节原生拒绝。并发替换读到完整新文件，删除时 not-found，限速中断只观察到一次浏览器请求、无同名残留。full.log、control.log、after.log、bound.log、change.log、前轮 files.log 和 race2.log

原生直连和代理逐项等价性、全链路无重放及正式容量仍待验。负载分档见 [P02](K8S-P02-LOAD-VERIFICATION.md)。

## 2026-12-21 BF6 边界与并发复核

沿用 [BF6](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件) 的 r6、固定模型及原生 DSH 环境，在管理 API 路由切换后经 Chromium 运行 run3/bound.mjs 和 change.mjs。run5/bound.log 中 64 MiB 上传有成功回执，原生文件读取拒绝超限内容。多一个字节上传返回 HTTP 413。

run5/change.log 中替换和删除竞争的在途读均返回原文件完整摘要，随后分别读到完整新摘要和 workspace-file/not-found。客户端中断触发 AbortError，浏览器侧只观察到一次请求，暂存目录 4 KiB，同名残留为零。这轮时序与上轮不同，未观察到混合内容。尚未取得所有跳点无重放或原生直连逐档对照证明。

## 2026-12-21 BF6 接管后复测

run6/bound.log 中 64 MiB 上传 200（8663 ms），原生读取返回 workspace-file/too-large，增加一字节上传 413。run6/change.log 中替换、删除过程中均读到完整旧摘要，完成后分别为预期新摘要和 not-found。中断记录 AbortError，可见请求一次，临时文件计数归零。仍不证明代理各跳均未重放。

## 2026-12-21 断电接管后文件回归

run7/bound.log 中 64 MiB 上传 200，耗时 10042 ms，原生读取仍返回 too-large，增加一字节返回 413。run7/change.log 中替换与删除时均读到旧摘要，完成后分别读到新摘要与 not-found，中断后临时文件计数归零。

## 2026-12-21 共享库切换后回归

run8/bound.log 显示 64 MiB 上传 200（7506 ms），原生读取仍为 too-large，再增一字节上传 413。run8/change.log 中替换和删除期间均见完整旧摘要，随后分别见新摘要和 not-found，中断后临时文件计数为零。分流长窗的 32 MiB 双向档位另见 [P02](K8S-P02-LOAD-VERIFICATION.md#bf6-分流后一小时复测)。

## 2026-12-21 BF6 原生与代理边界对照

使用同一 DSH 镜像 `sha256:8385f610d6876b30a8348daa067f810c9a711cfa17eaa15dbeb59507d0a3484d`，原生侧为独立命名空间临时 Pod、1 GiB emptyDir、仅回环监听；代理侧经浏览器访问合成成员的 Longhorn 卷。五档分别核对长度和输入摘要，使用独立文件名。run9/native.yaml、makefiles.mjs、native.mjs、proxy.mjs、files、native.log、proxy.log、compare、limit、clean.log 为原件。临时命名空间已核对 Pod UID 后删除。

|   字节数 | 原生                       | 代理                 |
| -------: | -------------------------- | -------------------- |
|  1048576 | 上传、回读一致             | 同左                 |
| 33554432 | 上传、回读一致             | 同左                 |
| 33554433 | 上传有回执，读取 too-large | 同左                 |
| 67108864 | 上传有回执，读取 too-large | 同左                 |
| 67108865 | 上传有回执，读取 too-large | HTTP 413，无成功回执 |

**最后一档不等价。** 当前入口配置 client_max_body_size 64m。此前的 413 只能证明入口限制，不能视为 DSH 上传上限。未找到更严格组织限额及操作前展示的证据。未放宽在线限额。两侧存储介质不同，未证明卷满等价、逐跳无重放和生产容量。

## 2026-12-21 BF6 第九轮复核

按[生产清单](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p06-文件能力配额与并发竞争)的代理一致性要求，本轮判为失败。复验须先统一原生和代理支持范围，再复跑同一组字节及中断、竞争场景。

## 2026-12-21 BF6 上传修复与七档对照

本轮由 Codex 在用户核准的六台 VM 上执行，基线 561fd62、r6。每工作区 5 GiB，DSH 数据和暂存共用该卷。1、10、32 MiB 要求双向摘要一致，读取另测 32 MiB + 1 B。上传透传 DSH 结果，扩展至 64 MiB、64 MiB + 1 B 和 72 MiB。生产容量、峰值及三机准入另验。

### 根因和变更

第九轮同一 67108865 B 文件原生 200、入口 413。BF6 的 edge-conf 在 server 层设置 64m，普通流式转发仍受该限制。仓库 [Ingress 模板](../../../deploy/kubernetes/platform/ingress.yaml) 也有同样限制。BF6 实际入口是独立 Nginx，模板另经 Kustomize 渲染和 Kubernetes 服务端 dry-run，两份 Ingress 均通过。模板控制器未在 BF6 实跑。

仅环境子域名精确路径 `/api/session/uploadFileBinary` 使用流式上传，关闭入口请求体大小检查和上游重试。门户、登录和其他路径仍限制 64 MiB。DSH 授权、在途控制和存储配额继续生效。run10/apply.log 三副本逐一比对挂载文件、nginx -t、热加载。after.conf SHA-256 为 `94ced78a5ed45ecec4c1a4185ebc02fe4a138c007379b0e4ef222c8b8e9776f9`。首次补丁参数传递失败，未修改配置。首次对照缺日志，重用核对过的隔离环境从 resume 重新执行。

### 结果

同镜像摘要见 clean.log。直连为隔离 Pod 的临时目录，代理为 Chromium 经 BF6 访问真实持久卷。每档各一次，耗时为代理单次样本，不能估算生产 P95。两侧文件路径由名称和 SHA-256 派生，见 native.mjs、proxy.mjs 及同名日志。七档均检查回执、长度和摘要。

| 字节     | 原生与代理上传 | 代理上传 ms | 两侧读取                 | 代理读取 ms |
| -------- | -------------- | ----------- | ------------------------ | ----------- |
| 1048576  | 200            | 246         | 摘要一致                 | 83          |
| 10485760 | 200            | 1580        | 摘要一致                 | 194         |
| 33554432 | 200            | 4103        | 摘要一致                 | 571         |
| 33554433 | 200            | 4050        | workspace-file/too-large | —           |
| 67108864 | 200            | 8679        | workspace-file/too-large | —           |
| 67108865 | 200            | 7147        | workspace-file/too-large | —           |
| 75497472 | 200            | 7481        | workspace-file/too-large | —           |

原失败样本 SHA-256 为 `5cfa175d200ddca8c28d74ea02016a6a93b1e7eb637282f50eeb68bfe3db25ec`。修复前后相同。72 MiB 是最大实测档。edge.log 按大小各一次 200，gateway.log 按响应请求 ID 各一次 forward、一次 upstream 200，check.mjs 逐档验证。逻辑转发计数不代表 TCP 包数。

### 中断、竞争与容量

- change.log 的 10 MiB 替换和删除期间读到完整旧摘要，随后读到完整新摘要和 not-found。中断时 Chromium 一次发送、AbortError，入口一次 400、无上游成功状态，watch.log 对应窗口暂存文件出现后消失，目录最终为空，无同名残留。race.log 中同名并发一条 200、一条 429，成功文件读回一致。429 记作 Bento 在途限流。
- full.log 在目标 5 GiB 卷达到 ENOSPC 时原生业务码 session/attachment-invalid，HTTP 200 但无成功回执。control.log 对照成员 1 MiB 摘要匹配。专用占位文件退出清理后可用 3459072 KiB，暂存前后 4 KiB。after.log 复写与读回一致。
- 首次独立请求上下文未使用浏览器域名映射，解析失败，未计入判定。改用 Chromium 后，isolation.log 和 isolation2.log 记录卷满前后目标成员读取 10 MiB 摘要一致，另一成员请求目标入口 401，在自身卷同路径读到 not-found。

### 重开和持久化

run10/reopen.log 记录停止同键重投、未决重开拒绝、隔离后并发重开和 LIFECYCLE_OK。held-observer.log 在旧卷未脱离时先拒绝证明，待实际隔离后发布。实例 UID 改变，pvc 和 pvc.after 逐字节一致，三张 5 GiB PVC 的 UID 和 PV 未变。replicas.after 每卷三个 RW 副本。post.log 记录新会话 10 MiB 原路径回读和跨成员拒绝。post-seed.log 另核对第九轮两份样本。disk.log 从重开后的真实卷逐一核对七份文件的长度及 SHA-256，全部匹配，含四份超过 Web 读取上限的文件。该检查不改变原生读取能力。

run10/final.audit 在 15:05:43 记录六节点、平台 20 个 Pod、沙盒 36 个 Pod 就绪，停止和重开各 21 项成功，未结工单、活动告警和连接槽归零。清理记录见 clean.log、finish.log 和 disk.log。临时原生命名空间删除，调度标签恢复，占位文件移除。

### 最终配置与判定

撤下临时计数后，三个副本和启动源均匹配 final.conf，SHA-256 为 `faf007becaf88195e97f7689dfe4b4fce4d2b580ceba7caed14453d5b5aee804`。settle.log、live.check、final.log 和 finaldisk.log 记录 1 MiB、64 MiB + 1 B、72 MiB 三档再次上传成功，耗时 255、8776、8960 ms，三份卷上摘要匹配。15:08:16 settled.audit 六节点、56 个 Pod、两路同步复制、三个在线卷均正常，活动告警、连接槽、未结工单及退出均为零。

**已实现、通过**，限用户核准的 BF6 功能范围。第九轮失败记录保留。未核准或未实测的生产容量、峰值及三台物理机不随本项放行。[复跑手册](../BF6-ACCEPTANCE.md#第十轮-p06-复跑)对应受控目录 run10，含 RUNBOOK.md 和 REPORT.md。SHA256SUMS 共 87 条校验通过，清单 SHA-256 为 `eb5e6c87ba6de9143525a703f6cf363e5b6c7f26d45df3f85308fe36d8c3ed73`。私有操作参数 op3 不入清单。此前九份清单复核匹配。

## 第十一轮读取策略

上节摘要对应第十轮 final.conf，即第十一轮 base.conf。2026-12-21 在环境域为原生读取响应新增每请求 2 MiB/s 上游限速，保留上传路径、32 MiB 读取边界和 5 GiB 工作区配置。当前入口摘要及并发结果见 [P02 入口修复](K8S-P02-LOAD-VERIFICATION.md#入口修复与相同条件复测)。[最终长窗](K8S-P02-LOAD-VERIFICATION.md#最终长窗与复判)复核三档双向传输和额度回收。七档原生对照、卷满和重开沿用第十轮实测，第十一轮没有重新执行整套 P06。
