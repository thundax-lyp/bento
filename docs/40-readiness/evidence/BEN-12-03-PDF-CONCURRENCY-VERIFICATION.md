# BEN-12-03 双用户 PDF 导入与中断恢复

## 2026-12-15 双 K3s 功能验收

### 版本和条件

用户核准 C 线独立双 K3s、HostPath CSI、双账号浏览器原生 DSH，以 1、10、100 MiB PDF 验证单件 100 MiB、每人 110 MiB、单人在途上传 1 个。两套 K3s v1.34.1 分别运行平台和沙盒。Chromium 160.0.8195.19 经专线转发访问 HTTPS 门户、Keycloak 和各自环境域名。nginx 1.27 启用 HTTP/2，正文上限 105m，关闭请求缓冲。平台两副本，PostgreSQL 17.11，两个独立的 1 GiB RWOP PVC，驱动 `hostpath.csi.k8s.io`。使用合成数据，不依赖模型服务。

- 起点 `ae6d68e828744367319c8f5c5b3b09a876a22ba6`。本地 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C apps/bento-server build -trimpath -o <产物> .`，远端以 K3s 和 kubectl 1.34.1 构建 Server。镜像 ID `sha256:0bd67b2dfa5b9fb6b119722694242a2d0adb2ed1028854431d4908a7b7c2ee70`，两副本运行进程 SHA-256 均为 `ace3a29c2fc2bf4e5f0e8bcc3a0fcfb357eaadf5cb7327a558b1744195a767b7`。
- 由对应提交的 `git archive` 构建 `docker build deploy/images/dsh`，DSH 0.2.2-rc.5。起点镜像 ID `sha256:4d720b99d7042dde881c6a60f262255084ebb672af107931a50db9a84397f1c8`。修复提交 `c1902d6c86348dcdade298a390e251ad6c12cc10`，仅变更扩展和测试。停止双账号环境后切换镜像，保留原卷。

### 首轮与修复

初次打开两账号均出现 `preparation_failed`，从门户重开后连接成功。曾见模型列表和设置请求 502。首次故障注入的竞争请求覆盖了取消句柄，结束浏览器后盘点 Alice 为空、Bob 留有 1 MiB 对照文件。修正句柄再测，浏览器以无摘要、无声明长度的流发送 PDF 前 65,536 字节，保持流打开，收到并发冲突且 Bob 完成保存后调用 abort。05:41:45.787 UTC 返回 AbortError，约 2 秒后原卷已有 65,536 字节目标，SHA-256 为 `09300f4e04ba3eef5b4d84fc26de1cccee949c2b70ea0146beb4cc23490eb13e`。未发送余下字节。浏览器取消未阻止扩展按正常结束发布前缀，无法据此确定哪一跳结束了正文。

原生客户端传完整摘要。为同时保护直接调用，[扩展](../../../deploy/images/dsh/pdf-import/host.mjs)在暂存前要求长度或摘要，逐项比对。无摘要的定长请求仍可使用，无长度的流式客户端须提供摘要。[接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md) · [单测](../../../deploy/images/dsh/pdf-import/host.test.mjs)。首次清理被引导窗口遮挡，关闭后核对残件摘要并经管理 PDF 删除。双账号停止均返回 202。

### 修复复验与复跑步骤

旧 Sandbox 已挂起，切换时停止操作仍待确认，未手改状态。改用独立空库和新卷重新验证。滚动中一次登录回调 400，稳定后核实两进程摘要未变，库内 Workspace 为 0。重新登录两成员，Alice 初开失败后重开成功，模型和设置请求有 502。两个新 Pod 的镜像 ID 均为 `sha256:35edf41f055110520dcba00f36e13386b0f4a0173166a3f765315187db5382b0`。两端 limits 均为 104857600、115343360、1。原卷重开及停止确认不计入本次文件结论。

按以下顺序在两个独立浏览器上下文复跑。常规保存用原生文件选择器，删除用「管理 PDF」。故障和超限使用同页 fetch，流式请求参考[浏览器夹具](../../../scripts/acceptance/ben-01-03-browser.mjs)，发送前 64 KiB 后保持打开，按需每 15 秒续 1 字节，最后取消或补完。除特意测试无摘要外附完整 SHA-256。页面操作超时 210 秒，在途状态最多查询 60 次、间隔 250 毫秒，单次盘点限 45 秒。以下为 2026-12-15 UTC。

1. 两卷初始无用户文件。100 MiB 加 1 字节于 05:53:41 返回 413 `file_too_large`。重放无长度无摘要中断，05:53:45.748 收到 AbortError，05:53:47.726 卷仍空。完整 1 MiB 流无长度无摘要时为 400 `incomplete_upload`，相同正文定长无摘要为 201。核对后删除，恢复空卷。
2. 05:53:55 至 05:54:14 Alice 的 100 MiB 上传持续在途，第二件 1 MiB 返回 409 `import_in_progress`。Bob 同时保存 1 MiB 并带摘要回读，分别为 201、200。05:54:14.340 取消 Alice 后 662 毫秒观测到空闲，约 2.25 秒后卷为空。以同名同字节重投，05:55:08 返回 201，仅一份 `boundary.pdf`，摘要 `4f4a1009cd763cacbd9c6df4d67d03961d9709251c2cd333803fb1e0fbb0001c`。
3. Alice 加 10 MiB 后恰满，05:55:19 至 05:56:08 再传 1 MiB 保持在途。Bob 同名不同内容的 100 MiB 返回 201，摘要 `7431ce198631c82fd7d14d9c2d01f362a23715966edb244a1b99bd128be6a42c`，新旧两件回读均 200。Alice 补完后 05:56:09 返回 507 `workspace_quota_exceeded`，原件回读一致。Bob 两段上传 2/2、摘要查询 3/3 成功。
4. 逐轮在两个 Pod 递归盘点挂载目录，按常规文件大小求和，排除根目录 .dsh 与暂存，任一暂存目录或非预期文件即失败。另累计所有子项的 stat.blocks × 512，含 .dsh，非底层存储池消耗。Alice 恰满和拒绝后均为逻辑 115343360、分配 115433472 字节。删除 10 MiB 后为 104857600、104947712。原被拒的 1 MiB 于 05:56:20 重试 201，05:56:24 两卷各为 105906176、105996288。两端 .dsh 文件分别为 7685、7687 字节，无暂存，全部用户文件与本地输入摘要一致。

本轮 `node --test deploy/images/dsh/pdf-import/host.test.mjs` 20/20。C 线本地取证目录 `/tmp/bento-c-ben1203-ae6d68e`，临时浏览器驱动 `node fresh.mjs` SHA-256 为 `69a976bff2724486bbd265b9ed76dd1ed8453a7a85fb0880faa21a6e1037e13f`，`retry.log` 为 `322b644a5826ea333185b621155605a53c70e6e9f72059a44f86fb5abc4bb36c`。临时脚本依赖现场环境，以上步骤为复跑清单。核准 PDF 功能范围通过，未外推生产峰值、10 GiB 额度、生产 CSI 或其他文件类型。

## 历史隔离验证

P05 的本地证据使用 A 线独立 Docker 卷、签名测试 OIDC、隔离 PostgreSQL 和真实 Bento HTTPS 门户及 Gateway。测试 Provider 为两个账号各启动一个原生 DSH `0.2.2-rc.5` 实例。入口启用 HTTP/2，浏览器通过门户取得各自的 DSH 会话。隔离配置为单文件 8 MiB、每 Workspace 32 MiB、同时 1 个导入，分别核对了 DSH 限额接口和界面。此档位比 A02 的 256 KiB 和 1 MiB 分别高 32 倍，用于本地并发和中断取证。 [需求](../../10-requirements/BENTO-REQUIREMENTS.md#ben-12-生产文件管理与传输) · [隔离小档位证据](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md) · [配置接入 PR #97](https://github.com/thundax-lyp/bento/pull/97)

## 被测构建

- 日期 · 2026-12-11
- Bento 起始提交 · `0d91eebff92b08e408b4fb09d040cdc132321a5c`
- Chromium · `159.0.8154.58`
- PostgreSQL · `17.11`
- 原生 DSH 镜像 · `linux/arm64`，OCI 索引 `sha256:d9af4fda4851a798846f4f7a2ac268a2be4f03deaa85e5a37e66363145e29d3f`
- 浏览器脚本 SHA-256 · `4d4b517b1019c23a0b5b2c36507e88af85b0b0d28aedf5c1fc03ecdb1538f7c7`

本轮沿用主干的沙盒限额、原子发布、断流时清理和重试行为，代码变更集中在隔离验收。 [扩展实现](../../../deploy/images/dsh/pdf-import/host.mjs) · [断流与回执既有证据](BEN-05-07-PDF-IMPORT-INTERRUPTION-VERIFICATION.md)

## 复跑

```sh
node scripts/acceptance/ben-01-03.mjs /path/to/playwright-core/index.mjs /path/to/chromium
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
```

复用 BEN-01-03 入口构建镜像、创建临时数据库和两个 Workspace，以 Go 竞态检测运行真实浏览器。故障夹具位于 Gateway 后。配额用例在转发 Alice 的 64 KiB 请求体后暂停，轮询 DSH 确认在途，再通过 Bob 的原生文件选择控件上传。Bob 的上游响应完成时放行 Alice。中断用例由 Chromium 发送 64 KiB 前缀并保持请求打开，直到 Bob 获得完整回执且 Alice 仍在途，再取消 Alice 的请求。完整文件回执与容器内独立文件盘点分别和本地源摘要比对。 [隔离入口](../../../scripts/acceptance/ben-01-03.mjs) · [浏览器断言](../../../scripts/acceptance/ben-01-03-browser.mjs)

## 实测结果

| 场景                 | 结果                                                                                                                                                                                                                                                                                                                   |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 单文件边界与空间超额 | Alice 的 8,388,609 字节请求返回 413 `file_too_large`。配额用例开始时 Alice 已使用 33,554,053 字节。Alice 的 8 MiB 请求在途时目标路径在卷中不存在，Bob 完成 8 MiB 导入，随后 Alice 收到 507 `workspace_quota_exceeded`。Alice 文件清单、逻辑用量和原有摘要保持一致，未留下暂存。                                        |
| 中断和原名重投       | Alice 删除一个 8 MiB 预置文件后启动上传。Bob 完成第二个 8 MiB 导入，Alice 仍显示在途，目标路径尚未出现。取消请求得到 `AbortError`，Gateway 记录 `context canceled`，DSH 恢复可接收新上传。目标查询返回 404，卷清单与本次上传前一致。经原生文件选择控件用同名同字节重投得到 201。Alice 最终用量恢复为 33,554,053 字节。 |
| 健康账号和既有行为   | Bob 两次均获 201，文件各 8,388,608 字节，最终用量 16,778,338 字节。既有跨账号拒绝、原生浏览器下载、改名重名保护、导入和改名竞争、改名和删除回执丢失回读、删除与旧版本竞争均通过。                                                                                                                                      |

| 保存文件                                 | SHA-256                                                            |
| ---------------------------------------- | ------------------------------------------------------------------ |
| Bob `/workspace/during-quota.pdf`        | `9783f876831cdec87a47dc6e392ab5a12abded066558a33e9403d77ae959aba4` |
| Bob `/workspace/during-interruption.pdf` | `fa28167e9955c9b46c9c19952c2d45ab480a11bd1a7b72987f1918c960434387` |
| Alice `/workspace/interrupted.pdf`       | `db15cfe52f238cda4f8b51663cb8c21571472f45e4e2c2e9c81a248c5b51bf63` |

浏览器用例在 Go 竞态检测下通过，用时 52.24 秒。扩展回归 14 项通过，覆盖写入者在暂存后退出时的重开清理和回执丢失后的原件确认。`npm run check` 通过。最初在测试代理暂停读取后由浏览器取消的夹具未传递断流，修订后改用 Chromium 仅发送前缀并取消的方式复验通过。

## 历史隔离轮次的待验范围

当前原生 PDF 导入在沙盒按 Workspace 计量配额和在途操作。Gateway 转发经会话授权的普通 HTTP 请求，长连接额度覆盖 WebSocket 与 SSE。生产 100 MiB 单文件、10 GiB 用户文件额度、目标 Ingress 流式转发、CSI 以及核准入口的混合负载和控制面服务目标仍待验。隔离盘点按规则计算文件逻辑字节。底层块占用和 CSI 容量属于核准环境验收。 [整体设计](../../30-designs/BENTO-DESIGN.md) · [K8S-P06](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p06-文件能力配额与并发竞争)
