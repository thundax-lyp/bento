# BEN-05-08 PDF 路径与归属限制

本轮补测 BEN-A04 的 PDF 上传入口归属和目录边界。基线为 `cc1e56cbbc87d90d5f6fce64658bbd7374caeba7`。沿用原生 DSH PDF 扩展和 Gateway 的环境会话授权。通过签名测试 OIDC 登录两个受邀成员，经隔离 HTTPS 门户兑换各自的环境访问票据。每个 DSH 容器使用独立 `/workspace` 临时挂载和独立 DSH Home，仅使用合成 PDF。

## 实测结果

2026-12-11 在 Bento A 本机 Docker Desktop 上完成双账号浏览器验收。使用 Chromium 158.0.8127.18、Go 1.25.3 竞态检测和 PostgreSQL 17。DSH 为 0.2.2-rc.5，容器使用 Linux arm64 和 Node.js 24.19.0。

| 场景                                                | 结果                                                                                                                                                                       |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 卷外绝对路径、越界相对路径、嵌套目录、反斜线形式    | 五类路径的上传及查找分别返回 400。上传使用规范完整保存路径也返回 400。                                                                                                     |
| 指向卷外测试文件的卷内符号链接                      | 上传返回 409。按链接文件名或完整路径查找均返回 404。                                                                                                                       |
| Alice 请求 Bob 的导入、三种查找和原生二进制读回入口 | 无环境凭据或使用 Alice 的有效环境凭据，合计十次均返回空响应体的 401。Alice 在自己的环境查找 Bob 的文件名返回 404。                                                         |
| 拒绝前后文件和计量                                  | 两个 Workspace 及卷外测试目录的树、inode、修改时间、文件大小和 SHA-256 一致。符号链接目标保持一致。Workspace 常规文件逻辑字节分别保持 755 和 751，额度配置和在途状态一致。 |
| 合法请求复验                                        | 两个成员仍可按文件名及完整保存路径查找原 PDF 并读回原摘要。两人均通过原生界面导入新 PDF，HTTP 201，新回执、文件及原生读回的字节数和 SHA-256 一致。                         |

Alice 上游共收到 9 次上传、12 次查找、3 次二进制读回。Bob 上游只收到本账号的 2 次上传、4 次查找、3 次二进制读回。计数包含同一环境内的有效与无效请求；十次跨域拒绝均未转发。

- Linux arm64 清单 · `sha256:4d53840eb498e77742cd8e3088c2a7b09825a810070a83cabedc8212656fcf12`
- Linux arm64 配置 · `sha256:bf90ec07186a74e7a003d678e7f1ed5a1f2bf8823b12e1c1df7051e46b115a24`
- 镜像索引 · `sha256:e6561896ccd9ebfc1e8619e5f509cd963d629ca81b58703dc47874f5ade40555`

## 执行与清理

```sh
node scripts/acceptance/ben-01-03.mjs /path/to/playwright-core/index.mjs /path/to/chromium
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
```

运行器为每次验收构建当前 checkout 的 DSH 镜像，使用随机的 `bento-l2-ben0103-` 前缀建立两个 DSH 容器和一个 PostgreSQL 17 实例，结束时按本轮名称清理容器和镜像标签。Go 验收以竞态检测启动实际 Server 和 HTTPS Gateway。浏览器在独立上下文通过原生界面导入，使用当前 DSH 会话读回。另用容器文件系统快照和按账号记录的上游请求计数验证副作用与转发结果。 [验收运行器](../../../scripts/acceptance/ben-01-03.mjs) · [浏览器用例](../../../scripts/acceptance/ben-01-03-browser.mjs) · [Gateway 验收](../../../apps/bento-server/internal/server/pdf_isolation_browser_test.go)

## 已有证据与目标缺口

- PR #75 在两个原生 DSH 实例上验证跨账号元数据和原生二进制读回均由 Gateway 拒绝。 [隔离证据](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md) · [PR #75](https://github.com/thundax-lyp/bento/pull/75)
- PR #79 验证扩展的单文件限额、Workspace 容量和在途限制，包括 Workspace 只剩 1 字节时拒绝写入且容量、清单和摘要保持原状。 [配额证据](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md) · [PR #79](https://github.com/thundax-lyp/bento/pull/79)
- 核准目标仍须用组织 OIDC 双账号、HTTPS Ingress 和环境通配域、实际 Workspace PVC 与相应 CSI、以及平台到沙盒的私网连通复验同样的入口和边界，并核对目标卷计量。

## 历史验收记录

- BEN-A04 文件异常 · [卷写入失败](BEN-05-03-WRITE-FAILURE-VERIFICATION.md)、[导入中断与回执丢失](BEN-05-07-PDF-IMPORT-INTERRUPTION-VERIFICATION.md)。路径与归属限制已通过隔离双账号验证。核准部署的真实 HTTPS 入口、组织 OIDC、实际 Workspace PVC 和目标卷计量待联验。
