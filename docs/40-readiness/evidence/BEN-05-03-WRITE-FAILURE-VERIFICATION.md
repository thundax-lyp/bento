# BEN-05-03 卷写入失败验证

场景归属 BEN-A04，变更基线为 `ee5a47a`，实现提交为 `54bb125`。导入先暂存并同步，再发布完整文件。同路径已存在不同内容时返回 409 并保留原文件。故障实验使用尚未发布的文件路径及已确认的对照文件。

## 版本与验证条件

[实现提交 `54bb1259b360`](https://github.com/thundax-lyp/bento/commit/54bb1259b3602a87c15c4da3283b4081db7afdec)和 [PR #59](https://github.com/thundax-lyp/bento/pull/59)可追溯。现存记录未将隔离运行绑定到精确提交或镜像摘要，实际运行 SHA 待核实。

## 实验步骤与复跑入口

在仓库根目录以可使用 Docker 的开发机运行。准备 Playwright Core 和 Chromium，将入口路径分别传入 `TEST_PLAYWRIGHT_MODULE` 和 `TEST_CHROMIUM`。运行器构建独立 DSH 镜像，启动只监听回环的临时 PostgreSQL、两个独立 DSH 写入者和测试用的 HTTPS Bento Server。签名测试发行方和 Provider 测试绑定在 Go 测试内建立。容器、镜像和临时目录都使用本次运行生成的专用前缀，运行器退出时按该前缀的已知名称回收。

```sh
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
node scripts/acceptance/ben-05-03.mjs "$TEST_PLAYWRIGHT_MODULE" "$TEST_CHROMIUM"
```

设置 `BENTO_PDF_FAILURE_SMOKE=1` 可仅运行单账号的门户进入、正常导入、界面版本核对和卷上校验。

## 2026-12-10 隔离实测

Google Chrome for Testing 159.0.8154.6、Docker Engine 29.9.3、PostgreSQL 17.11、DSH 0.2.2-rc.5 / Node 24.19.0。实测 DSH 镜像配置摘要为 `sha256:65b4e249f85a7996d25c0451e3137bd0c081a52923b10472567c800e160c218b`。入口依次核对 OIDC 回调 303、访问授予 200、Gateway 兑换 303 和原生 DSH WebSocket 101。

| 故障     | 实际触发                                                                        | HTTP 与界面                                               |
| -------- | ------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 卷满     | 独立 8 MiB tmpfs 实占块数耗尽，逻辑 PDF 用量仍低于导入额度                      | 507 `workspace_storage_full`，提示 Workspace 存储空间不足 |
| 只读     | 原测试目录以 Docker 只读绑定挂载重新启动 DSH                                    | 503 `workspace_read_only`，提示 Workspace 为只读          |
| 保存中断 | 确认暂存内恰有已同步的 7 字节、最终路径缺失后执行 SIGKILL，再在原目录启动写入者 | Gateway 502，界面提示未收到导入回执                       |

每组都先用同路径不同内容复查 409，随后从正常门户重进，使用界面核对已确认文件（200）、同路径异内容（409）、失败目标（404）和第二成员的版本（200）。另通过 Docker 进程直接读取文件系统，比较两个成员的已保存 PDF SHA-256、检查目标文件和暂存不存在；解除故障后，重新导入返回 201，卷上校验值匹配。第二成员保留单独挂载和独立浏览器会话。

## 现场验收范围

当前开发状态为已实现。核准目标的身份服务、Ingress、Kubernetes Provider 和 CSI 组合仍待现场取证。获准后，在本次实验独立 PVC 上执行等价的空间耗尽、只读挂载和旧写入者中断，在真实入口重复版本及文件断言，并附实际卷标识、写入者标识和阶段结果。
