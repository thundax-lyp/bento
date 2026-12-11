# BEN-12-03 双用户 PDF 导入与中断恢复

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

## 核准环境待验

当前原生 PDF 导入在沙盒按 Workspace 计量配额和在途操作。Gateway 转发经会话授权的普通 HTTP 请求，长连接额度覆盖 WebSocket 与 SSE。生产 100 MiB 单文件、10 GiB 用户文件额度、目标 Ingress 流式转发、CSI 以及核准入口的混合负载和控制面服务目标仍待验。隔离盘点按规则计算文件逻辑字节。底层块占用和 CSI 容量属于核准环境验收。 [整体设计](../../30-designs/BENTO-DESIGN.md) · [K8S-P06](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p06-文件能力配额与并发竞争)
