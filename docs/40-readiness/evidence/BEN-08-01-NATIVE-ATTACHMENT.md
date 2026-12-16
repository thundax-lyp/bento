# BEN-08-01 原生附件复验

2026-12-16，应用基线 `ef664e1`。E2B 和 OpenShell 各一次独立门户功能通过，BEN-P04 正式验收仍受阻。未修改准入。部署及回退条件见[外部 Provider 部署](../../deploy/local-providers/DEPLOYMENT.md#ben-08-01-原生附件复验)。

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
