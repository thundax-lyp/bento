# BEN-02-04 准备失败

验收阶段为 BEN-A04，变更基线为 `eaf4749`（#60）。隔离实验使用真实 Chromium、Bento HTTPS 门户与 Gateway、签名测试 OIDC、PostgreSQL 17、可控 Provider 及私有文件后端。Kubernetes 命令替身用于核对拒绝与事件分类。

## 版本与验证条件

保存记录的 [PR #63](https://github.com/thundax-lyp/bento/pull/63) 最终候选为 [`c4a19488c6d1`](https://github.com/thundax-lyp/bento/commit/c4a19488c6d198aacba4066fa37a40cee87efb78)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 实验步骤与复跑入口

使用本次实验专用 PostgreSQL 和本地 Chromium。测试创建并清理自己的 schema、浏览器上下文、回环监听器和文件目录。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race ./internal/server -run '^TestPortalOpenPreparationBrowser$' -count=1 -v

go -C apps/bento-server test ./internal/environment \
  -run '^TestKubernetes(CreatePreparationClassification|PreparationEvents)$' -count=1 -v

BENTO_WORKSPACE_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
  go -C apps/bento-server test ./internal/workspace -run '^TestConcurrentDefaultOpenHTTP$' -count=1 -v
```

## 验收记录

| 注入               | 门户显示与恢复条件                       |
| ------------------ | ---------------------------------------- |
| 创建明确拒绝       | 后端拒绝请求。解除拒绝后重试。           |
| 调度或存储容量不足 | 环境容量不足。补足计算或存储容量后重试。 |
| 原卷挂载失败       | 工作区卷挂载失败。恢复原卷挂载后重试。   |
| DSH 启动失败       | DSH 启动失败。恢复 DSH 服务后重试。      |

2026-12-10，浏览器、适配器与并发打开检查均通过，包含 Go 竞态检测。四类故障分别从登录后的门户首次点击进入。检查同一操作 ID、公开分类、刷新后的提示、受拒绝的 Gateway 访问和独立 Workspace 的原文件。修复后从门户重试，核对原操作成功、数据库与测试后端仅有一个对应卷和写入端，并通过 Gateway 读回每个成员的原文件。写入探针只落入该成员原分配对应的文件目录，控制 Workspace 未收到写入。适配器命令替身覆盖明确拒绝、未知结果、原 PVC 容量事件、Pod 调度容量、挂载、DSH 就绪探针失败、旧 UID 事件以及读取事件失败。

核准目标待复核平台 Provider 身份的命名空间 Event 读取权限，并逐项注入 API 拒绝、实际调度或 CSI 容量不足、原卷挂载失败及原生 DSH 启动失败。使用核准环境的门户、Ingress、PVC/PV 和 Pod UID 复核同一操作、独占写入权与原文件。控制 Workspace 同时维持访问。完全通过 A04 前，验收保持「部分验收」。

本次实验未建立目标集群连接。

## 历史验收记录

BEN-02-04 在本地隔离 Chromium、HTTPS、签名 OIDC、PostgreSQL 与测试 Provider 验证四类准备失败。刷新保留操作，失败期间入口关闭，恢复后复用原分配并读回旧文件，控制 Workspace 持续可读。核准目标上的 Kubernetes、CSI 和原生 DSH 故障注入待完成。
