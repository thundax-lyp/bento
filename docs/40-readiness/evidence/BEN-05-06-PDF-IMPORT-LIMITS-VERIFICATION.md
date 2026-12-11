# BEN-05-06 小规模 PDF 导入边界

2026-12-11，Bento A 在独立 Docker Desktop 容器和回环 HTTPS 入口用 Chromium 158.0.8127.18 登录原生 DSH Web。DSH 版本为 `0.2.2-rc.5`，镜像运行环境为 Linux arm64、Node.js 24.19.0。浏览器与认证接口使用同一个 DSH 会话和同一 Workspace。测试使用空白绑定目录，DSH Home 独立于 Workspace。

## 被测构建

| 项目                | 值                                                                        |
| ------------------- | ------------------------------------------------------------------------- |
| Bento 源码提交      | `f8dd73a8c68ef11c30c34f02fd6c97904146726c`                                |
| OCI 镜像索引        | `sha256:f7bf1c21c3cc424190344a20ae52179069f1149138f772416ae614e49b95d7ed` |
| Linux arm64 清单    | `sha256:4d53840eb498e77742cd8e3088c2a7b09825a810070a83cabedc8212656fcf12` |
| Linux arm64 配置    | `sha256:bf90ec07186a74e7a003d678e7f1ed5a1f2bf8823b12e1c1df7051e46b115a24` |
| 运行镜像 host.mjs   | `97db94901ad5d2b057f6588eb5604df7ade5247d97cd0de5107d43854708f247`        |
| 运行镜像 client.mjs | `08dbb1b893badee4b58d380aed60ddd36001df0f7f534fae09ef080f913f0af3`        |

镜像用仓库 [DSH Dockerfile](../../../deploy/images/dsh/Dockerfile) 构建，启动后从容器内核对 `dsh --version`、`host.mjs` 和 `client.mjs` 的 SHA-256。两个扩展文件与起始提交一致。

## 浏览器与认证接口结果

| 场景                   | 操作与观察                                                                                                                                                                                                                                                           |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 上传前                 | 原生界面显示「单文件 256 KiB · Workspace 1 MiB · 同时 1 个」。                                                                                                                                                                                                       |
| 恰好 256 KiB           | 从导入控件选择 262144 字节的有效 PDF，HTTP 201，显示「已保存到 /workspace/boundary.pdf」。回执的路径、大小和摘要均与磁盘文件一致。                                                                                                                                   |
| 超 1 字节              | 选择 262145 字节 PDF，界面提示「该 PDF 超出单文件导入上限」，没有发出上传 POST。经同一会话直接提交同一文件，HTTP 413 `file_too_large`。                                                                                                                              |
| 第二个在途请求         | 首次上传的请求体暂停后读取到 `inFlight: true`。另一个认证请求返回 HTTP 409 `import_in_progress`。放行首次请求后该文件返回 HTTP 201，检查结束读取到 `inFlight: false`。                                                                                               |
| 重名后改名重试         | 从同一原生控件选择内容不同的同名 PDF，HTTP 409 `file_exists`，页面提示「同名文件已存在。原文件已保留，请改名后重试。」。此时文件清单、大小和摘要不变。保持待上传内容一致，以 `renamed.pdf` 重新选择，HTTP 201，页面显示新路径，磁盘上的两个文件均与各自源 PDF 一致。 |
| Workspace 导入额度不足 | 将用量填至 1048575 字节后从原生控件提交 594 字节 PDF，HTTP 507 `workspace_quota_exceeded`，界面提示「Workspace 导入额度不足，上限为 1 MiB。」。拒绝前后均为 6 个文件、1048575 字节、剩余 1 字节，目录和全部文件摘要不变，无导入暂存。                                |

| 文件                      | 字节   | SHA-256                                                            |
| ------------------------- | ------ | ------------------------------------------------------------------ |
| `/workspace/boundary.pdf` | 262144 | `0c152bea38198abbe100052fdf462d30b7c1458dc3dc005aa1e3c44afef34d98` |
| `/workspace/renamed.pdf`  | 594    | `456cc98ccf90d21c3337b5c793985260f9bfea65d9b8f4d1c8318ec709abc0c3` |

## 复跑

1. 使用本线空白 Workspace 和独立 DSH Home。由 Dockerfile 构建 DSH 镜像，设置容器自身的具体 IP 为 `BENTO_DSH_HOST`，将原生端口经独立 HTTPS 入口暴露给浏览器。记录镜像索引、清单、运行配置以及实际容器内扩展文件的 SHA-256。
2. 从容器内的 `/run/bento/launch-token` 读取本轮启动令牌，经 `BENTO_A02_DSH_URL` 注入原生 HTTPS 启动地址。自建测试证书经 `NODE_EXTRA_CA_CERTS` 和 `BENTO_A02_CHROMIUM_SPKI` 分别提供给 Node 和 Chromium，避免在证据中记录令牌。
3. 执行 `node scripts/acceptance/ben-a02-limits.mjs <workspace-mount> <new-evidence.json> <playwright-module>`。浏览器在实际 DSH 页面向文件控件注入选中的 PDF，检查界面文本和网络响应。第二次选择使用相同字节和新的文件名，模拟本地改名后重新选择。脚本从独立挂载读回数据并比较请求前后的文件清单。可用 `BENTO_A02_CHROMIUM_PATH` 指定浏览器。省略 Playwright 模块时运行认证接口模式。两次运行各使用干净 Workspace。 [取证脚本](../../../scripts/acceptance/ben-a02-limits.mjs)
4. 验证 HTTPS 单在途时，使用与目标调用一致的入口，并确认测试路由逐段转发请求体。脚本会停住首笔请求体并通过同一入口查询 `inFlight`，再提交第二笔。使用卷挂载复核拒绝前后目录、文件大小和摘要，并确认在途归零。 [server-007 现场证据](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-server-007-隔离预跑与复跑)
5. 执行 `node --test deploy/images/dsh/pdf-import/host.test.mjs` 和 `npm run check`。前者覆盖发布、重名保护、大小限额、在途状态与失败清理。 [扩展回归](../../../deploy/images/dsh/pdf-import/host.test.mjs)

2026-12-09 的首次验证覆盖相同大小、容量、在途和重名限制。该次缺少可核对的扩展构建提交和镜像摘要。上面的新验证保留完整的构建和浏览器证据。目标 CSI、核准部署及生产配额配置仍待联合验收。

## 历史验收记录

- **BEN-A02 小规模导入边界**。核准配置下验证文件大小边界及超出 1 字节、空间不足、第二个在途导入和重名保护。 隔离 HTTPS 验证大小、重名改名和额度拒绝，server-007 经原 HTTPS 入口复核暂停首笔时第二笔被拒，终态以文件盘点为准。核准目标的入口流式转发、CSI 与配额配置仍待验。
