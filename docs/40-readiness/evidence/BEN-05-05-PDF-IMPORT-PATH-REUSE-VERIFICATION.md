# BEN-05-05 · PDF 导入与原路径复用实测

导入成功只证明文件已发布。原生 DSH 在新会话按原路径读回同一 PDF，才支持路径复用结论。相关 PR [#149](https://github.com/thundax-lyp/bento/pull/149)。

**BEN-05-05 通过。** [BEN-A02 核准 MVP 验收](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-核准-mvp-验收)使用 Chromium 导入 PDF，核对保存回执与界面路径。停止后重开，在新 DSH 会话按文件名和路径分别找回文件并校验摘要。

## 核准前的验证记录

2026-12-10，基于提交 `8fe26d47f04ab30674b1ccadab4c6707f2b416ff`，隔离双集群的 29 项浏览器检查全部通过。平台及沙盒为 K3s v1.34.1+k3s1，使用 Traefik 3.3.6、Keycloak 26.8.2、PostgreSQL 17.11、Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。原生 DSH 为 0.2.2-rc.5，浏览器为 Chrome for Testing 158.0.8127.18。

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 [`8fe26d47f04a`](https://github.com/thundax-lyp/bento/commit/8fe26d47f04ab30674b1ccadab4c6707f2b416ff)。该次浏览器运行的采集窗口为 2026-12-10 04:18:35.383–04:24:35.258 UTC。其他轮次按各自记录。

Alice 和 Bob 分别从 HTTPS 门户进入原生 DSH，导入不同 PDF。Alice 停止和释放后各重开一次，Bob 停止后重开一次。三次均先核对原 Pod 的 CRI 停止与 CSI 卸载，再用新浏览器入口按文件名和完整路径找到 PDF，经新 DSH 会话读回。原 Workspace 和 PVC/PV 保留，Pod UID 更新，文件 SHA-256 一致。关停及重开期间对照账号继续可用。

| 成员  | 原保存路径                                                    | 字节 | SHA-256                                                            |
| ----- | ------------------------------------------------------------- | ---- | ------------------------------------------------------------------ |
| Alice | /workspace/bento-a02-64fd24ca-7c67-40cb-af07-3800590b8752.pdf | 327  | `601c3f264e8f0aadddc14157a704bbeaaa5fd4db55467ea9cd0a07e14eb622c6` |
| Bob   | /workspace/bento-a02-c06064c2-9e89-43cc-8070-2959057924d6.pdf | 327  | `a9da2bbba7cb30e73861b9e3d08eb9457304ef400185af09bae932f3e75b050d` |

## 实验步骤

在上节的双集群配置中部署含查找入口的 DSH 镜像。使用两个专用成员和两份内容不同、大小不超过 64 KiB 的 PDF。在浏览器配置中将第二份文件填入 `lifecycle.neighborPdf`，并确保节点侧观察器能为两个测试成员的关停发布回执。隔离 HostPath 节点观察器须部署 [原卷和节点观察权限](../../../deploy/kubernetes/fence/hostpath-isolated.yaml)。

运行 `node scripts/acceptance/ben-a01.mjs --browser-reuse <browser.json> <new-evidence.json>`。Alice 和 Bob 都从门户打开原生 DSH Web，用文件控件导入并核对保存路径、字节数与 SHA-256。Alice 沿用原有 stop 和 release 复测，Bob 执行 stop。每次重开后，先通过界面分别按文件名和保存路径查找，核对界面返回的路径与字节数，再由新建 DSH 会话从该路径读回并比对 SHA-256。脚本沿用原 PVC/PV、旧入口失效及可信关停回执检查。运行会留下测试文件和会话，按隔离部署记录清理两位成员的测试资源。 [浏览器入口](../../../scripts/acceptance/ben-a01.mjs)

## 平台回读

数据库中三笔关停均为 `succeeded`，两位成员最终均未处于关停或已释放状态。

| 成员  | 操作 | 操作 ID                                | 原实例 UID                             |
| ----- | ---- | -------------------------------------- | -------------------------------------- |
| alice | 释放 | `12e0428f-ce68-4ea6-9b50-c1d6ee20fd69` | `594b66c6-1ee0-4e09-99c3-9c1b300f809a` |
| alice | 停止 | `613814d7-4362-4fc8-86ed-962a0b9c8ba5` | `975a2e2d-6ad0-4150-95d7-12736498d6d2` |
| bob   | 停止 | `99544c3c-3853-47b9-9a87-7e949f60947e` | `1530f92b-5632-47a6-8223-18a427e35c1f` |

首次停止时节点观察器缺少读取原卷的 RBAC。应用隔离 HostPath 权限后，原操作取得匹配的 CRI/CSI 回执才允许重开。沙盒启动期间观察到代理连接重置，随后 29 项断言全部通过。目标入口、OIDC、网络和 CSI 仍待联合验收。

## 实测镜像

| 组件   | 引用               | 镜像清单摘要                                                              | 运行配置摘要                                                              |
| ------ | ------------------ | ------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| server | `Server @ 8fe26d4` | `sha256:7a4945acd46d96abb302b5aa889797bf42989cbeb2c306e24588fefb2eb0a2f4` | `sha256:9c93a852507e9e60ef329bbaaf15098f4189e27bc885ed295b9a5b1b2ecd70cf` |
| dsh    | `DSH @ 8fe26d4`    | `sha256:13edc5071c74106f1847e65088c8958030dc1755b73af046aa3958b8f56539dd` | `sha256:a4087645c26fb7eb333f665ea62bf8c926609dc17acff73196c378b6f7185ddc` |

- Server 二进制 SHA-256 · `3ff7b811e2935ba861323b6ccf9570f4694e599272bfb392882e314fdc0d1917`
- 节点观察器二进制 SHA-256 · `342f801d83f4af4a40bfe635b8075eeeca069ed6fa2ecdcf05e4498e02e62fe0`
- DSH 依赖锁 SHA-256 · `bb8584ea96eac66c278f4c28552d6e836334ad60a4bee1621ca25c67dae9d1ba`

## 追溯

[复验步骤](BEN-04-01-STOP-REOPEN-VERIFICATION.md)。 来源为 [PR #53](https://github.com/thundax-lyp/bento/pull/53) 的验收记录，正文保留本次复核所需的观测。
