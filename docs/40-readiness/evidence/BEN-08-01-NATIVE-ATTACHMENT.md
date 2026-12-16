# BEN-08-01 原生附件复验

2026-12-16，应用基线 `ef664e1`。E2B 和 OpenShell 各一次独立门户功能通过，BEN-P04 正式验收仍受阻。未修改准入。部署及回退条件见[外部 Provider 部署](../../../deploy/local-providers/DEPLOYMENT.md#ben-08-01-原生附件复验)。

## 环境与取证

L2 Linux AMD64，临时 Go 门户、签名测试身份、PostgreSQL 隔离 schema，Chromium 通过本地桥接访问共享 Provider。测试二进制 SHA-256 为 `1c6d743d699cfd049f780a3fe1b7b7b0907cc9978f5f6cfcc9573b0379088c87`，浏览器脚本为 `9f9c2c4f8c0b040e942f26f0445075038115455fab1fc1165e3545d0373de10e`。附件辅助脚本比主干多一行回执诊断，去掉后摘要一致。本轮未从源码重建测试二进制。独立门户与常驻双节点入口分开判定。

环境目录执行 `node e2e/provider-test.mjs embed`、`node e2e/provider-test.mjs os` 复现原问题。复验分别指向独立桥接 socket 和日志目录，使用相同 TestLocalProviderPortalReleaseReopen 与原生上传断言。按本轮绑定清理临时沙盒。受控原件在 L2 的 `e2e/evidence/BEN-08-01/` 下，初测为 `20261216-1322`，复验为 `20261216-1350`，含事件、bindings.json、脚本与校验清单。

## E2B

原 ben0801 模板 2 vCPU、1536 MiB。首次改名 502，两个 12 秒根路径健康探测取消，三次绑定不可用，未捕获改名请求 ID。旧实例查询同一域名，默认两次均达到 14 秒观察上限，短重试 4.015 秒返回解析失败。DNS 等待超过探测预算，未证实 DSH 的具体阻塞调用。

新沙盒使用相同模板及 `BENTO_TEST_EMBED_SHORT_DNS=1`。桥接脚本摘要 `f564ec1880bfdd21a428f860339b8e76c4b375561811a064478069c731e6641d`，运行时归档 `c20f48647600f4a2ccdfdd800e5898826963f1f7e17ff62a92eb318e3f1b6c0a`。13:53:58 起通过，93.53 秒。会话改名、附件上传成功。释放归档摘要 `87331b6fc37f5bd20277ed7d950976a7b8988381b88012b5b26efc9db61a296d`，归档内附件实体与重开读回的 SHA-256 均为 `0a314aa4fbc1f0acb37c13d31a3fc105796aa62d3b3110d21d9956fb7c60f6b0`。日志 `short1/embed-1797400438158.log` 摘要 `b6219a665663d1908d4a0badf41dd3dcacfe37a9ca308c0dd3095bcd434db8b3`。前后实例及宿主负载有变化，仅作为缓解证据。Mac 对照因大页不足未进入业务。

## OpenShell

Gateway 0.1.6。原附件流写入在同步主目录祖先时打开根目录遭 EACCES。派生镜像 `sha256:7414fef27fab5f4d4897e56b7de4e0c5e4903de7bf804c73162ac9daf88ad2e3`，策略文件沿用主干。13:52:40 起通过，37.34 秒。保留沙盒登记并替换进程，原附件 SHA-256 为 `ef582e6fa372466b96aaeccff68a8589d3dbe4748c2597e7afcb65652bc21f78`。日志 `os1/os-1797400360885.log` 摘要 `b003b6a5ee2c8763f4ab18324c8a5cbc17b6f259ea94f338776737855a8f176f`。Mac 原镜像也在上传断言失败，修复后本机另跑无网络镜像回归。

## 共同断言与限制

两端均实测首次分配、入口 303、WebSocket 101、邻员操作 404 与应用 401、不支持的停止 409、释放 202、丢弃确认后重试、旧入口 401、重开 303。数据库和 Provider 登记核对成员、Workspace、分配键、卷不变，实例与绑定版本更换。原会话标题、原生附件长度与摘要读回一致。

未启用故障代理。两端 P01 撤权与故障域、P02 容量和升级、P03 备份恢复及保留销毁、P05 完整文件负载和运营联验仍待核准。OpenShell 私有转发中断及 Gateway 和状态库切换未在本版本复测。历史 PDF 与会话探针不替代本次原生附件证据。

## 2026-12-16 首次文件锁对照

在本机隔离容器中用 Chromium 直接访问 DSH 0.2.2-rc.5，每次从新会话开始，让测试 DNS 丢弃反向查询。Node 24.19.0、flock.js 和 JSONL 持久化模块与 L2 沙盒版本及两文件摘要一致。下表每组一次，时间单位为毫秒，均返回 HTTP 200。

| 配置                             | PTR 请求 |     事件循环停顿 | 改名耗时 |
| -------------------------------- | -------: | ---------------: | -------: |
| 默认                             |       14 |            70166 |    70573 |
| 短 DNS 重试                      |        7 |             7052 |     7295 |
| 默认 DNS，仅排除诊断报告网络信息 |        0 | 未观察到同类停顿 |       23 |

CPU 采样定位到 JSONL 会话锁 acquire → tryLockExclusive → loadBinding → process.report.getReport()。首次加载原生锁模块判断 libc 时同步采集网络信息，解析无响应可阻塞整个 DSH 进程，超过 L2 健康检查预算。实际启动脚本另测 glibc 字段存在、首次加锁成功、竞争返回 EAGAIN、释放后可重获。对照支持该阻塞机制，原 502 缺少同请求关联，仍需以新脚本在 L2 复跑。历史短 DNS 实验不能代表当前脚本。

脱敏对照记录位于 L2 复验目录 `20261216-1350/diagnostics/comparison.log`，SHA-256 为 `127be03dd8174d80c296fe59984d1b9b48f986f2eccb082908e7249c36fdc0b6`。

## 2026-12-16 附件分段读取预验证

本机 Chromium 直连临时 DSH，派生镜像 ID 为 `sha256:d246ffbf09d577e71c7d8360270faf4211c5b3edfcf8009b070402db6ee8b9f6`，设置与 Provider 一致的 `DSH_HOME=/workspace/.dsh`。直接执行浏览器脚本中的传输段。100 MiB 上传成功后整文件读取返回 `workspace-file/too-large`，超过 DSH 32 MiB 整读上限。改用 readBytes 的 range.offset 和默认 2 MiB 窗口，1、10、100 MiB 三档原生上传和分段读回的整文件 SHA-256 均匹配。100 MiB 上传约 1032 毫秒，读回约 6076 毫秒。未经过 Provider 网关，未测大文件释放重开，不计作 P05 通过。

L2 复验目录 `20261216-1350/diagnostics/tx.log`，SHA-256 为 `2387ad0ecc4658522ac31d182ab0332569e55ee076ff03d6e64972e288d9089d`。

## 2026-12-16 L2 当前脚本与双代理复验

使用 `08f9b47` 在 Mac 交叉构建 Linux amd64 的 server.test，SHA-256 为 `a92b31a8415507eaef2e7e28b32bde559c31c4eb5a244c238f19a606a4aec719`。复用上述 L2 临时门户、独立数据库 schema、专用身份及 E2B 模板和运行时归档。Embed 新启动脚本使用默认 DNS 与诊断报告修复，桥接摘要为 `f14f6660b8d88756c8d8b6ee1edbc0d6df3c348fbfdc6662c2e173c75beee87a`。OpenShell 派生镜像 ID 为 `sha256:7414fef27fab5f4d4897e56b7de4e0c5e4903de7bf804c73162ac9daf88ad2e3`。

L2 证据根目录下 `20261216-08f9b47` 的 embed1、os1 分别通过上述共同断言，耗时 84.11、39.68 秒。两端改名、原生上传、重开后原会话及附件校验均成功，未复现 502 或 EACCES。原附件位于 Workspace 内的 DSH 目录，未覆盖独立另存文件。

另以全新隔离数据运行同一命令并设置 `BENTO_TEST_PROVIDER_REVOKE=1 BENTO_TEST_PROVIDER_QUOTA=1`。embrev 两路断连为 17、973 毫秒。osrev 第二个浏览器等待已隐藏的刷新按钮超时，未执行撤权。改为在点击时重新选择当前可用按钮，测试二进制、镜像和断言不变。复跑目录 `20261216-08f9b47-ui` 的浏览器脚本 SHA-256 为 `f8b62dd6d05aedac8dc7fdc036df2c6825e08d31ba1c21e24dac9623e30803da`。

修正后 osrev2 两路断连为 7、297 毫秒，embrev2 为 9、1055 毫秒。均在 30 秒内，退出前两个处理器共用 6 个连接名额，超限返回 429 member_connection_limit，退出后两路旧访问均为 401，重连被拒。复跑目录中 LOGS.sha256 收录上述六轮日志，清单 SHA-256 为 `4c1844804ba5acb78f941f50419a187096580f17bf60a33896950860c861361b`。依据测试成员和绑定核对后清理本轮计算资源。

本轮两代理为同进程独立处理器，未模拟跨节点故障。A 线仍需独立文件和大文件经代理验证，部署负责人和 MASTER 需安排独立故障域、容量及备份恢复窗口并核准等效范围。共享 Gateway 与状态库未切换，生产准入仍受阻。
