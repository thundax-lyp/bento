# BEN-12-01 PDF 找回与浏览器下载

## 范围

BEN-12-01 属于 P05。本轮覆盖当前 PDF 导入配置下的后续会话找回、原生 DSH 读回和浏览器下载。已部署的 DSH `0.2.2-rc.5` 工作区文件菜单通过会话范围内的 `workspaceFiles.readBytes` 取得原件，并用原文件名发起浏览器下载。复用现有 PDF 查找和原生下载，无新增传输接口。 [需求与验收条件](../../10-requirements/BENTO-REQUIREMENTS.md#ben-12-生产文件管理与传输) · [原生文件菜单实现](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/ui-file-actions/src/client/context-menus.tsx)

## 环境与复跑

2026-12-11 在 A 线、基线 `91d4145890e5ad0c185cb16d1e72cc4db7e5d602` 上，使用隔离 PostgreSQL 17、签名测试 OIDC、Bento Server 的实际 HTTPS 门户与 Gateway、Chromium 160.0.8195.19 和两个独立的容器 Workspace 卷。测试 Provider 把每位成员绑定到各自的原生 DSH 容器。

```sh
node scripts/acceptance/ben-01-03.mjs /path/to/playwright-core/index.mjs /path/to/chromium
npm run check
```

双账号从门户打开环境并用导入控件各保存一份 PDF。关闭初始浏览器上下文，从新的上下文重新完成登录和环境票据兑换，在 DSH 选择卷根 `/workspace`。核对路径和导入限制的显示，分别按名称和原路径查找，在原生文件菜单下载。比较浏览器保存文件、DSH 二进制读回和源件的 SHA-256，并比较前后原卷盘点。双账号各自的原生文件栏只显示自己的样本，跨账号请求沿用现有 HTTPS 隔离断言。测试退出后清理独占容器、卷和镜像标签。 [浏览器验收](../../../scripts/acceptance/ben-01-03-browser.mjs)

## 实测结果

`TestSavedPDFIsolationBrowser` 在 Go 竞态检测下通过，测试用时 24.63 秒。构建运行 `linux/arm64` DSH 镜像，镜像摘要 `sha256:cef368bebe3c76fd8503a7711f2a7bc08fa03ac6d2d27673d04351ec395e5eda`。浏览器脚本 SHA-256 为 `e0fe3bbd93948552f69b5150c9f6c98842efb437ccd5aa78c7f5e2275c0cf93c`。

| 测试成员 | 原路径                           | 字节数 | 源件、卷文件、下载与 DSH 读回的 SHA-256                            |
| -------- | -------------------------------- | ------ | ------------------------------------------------------------------ |
| Alice    | `/workspace/alice-isolation.pdf` | 373    | `c6595b2509efabb064726de6e7542c12a998f1760b47754e5d61b52f0268b202` |
| Bob      | `/workspace/bob-isolation.pdf`   | 371    | `92e3db4f1577d0d3aea66377d80b141d80c40bd6b801cb9cf060664d1df96de5` |

两次原生下载均保留文件名。界面显示单文件 256 KiB、Workspace 导入额度 1 MiB 与单在途导入。找回和下载后，两卷盘点及额度响应一致。跨账户请求与无凭据请求合计收到 10 次空正文 401，Alice 在自身环境查询 Bob 文件返回 404。每个账号的上游共收到四次二进制读请求，含一次原生下载，两人均可继续查找、读回和导入。

前一轮已分别取得两个真实下载，旧断言仍按三次二进制读请求计数，因此整套用例失败。将每账号下载产生的一次原生读取计入预期后，整套重跑通过。

## 既有证据与待验范围

BEN-A02 已在隔离双集群证明停止和释放后原 PVC/PV、原路径与新 DSH 会话读回，属于生命周期证据。在核准目标上需从停止或释放后重开，联合执行查找、原生下载和 DSH 读回，并核对相同的原卷绑定与源件摘要。生产支持的文件类型、大小和目标 CSI 待核准。 [BEN-A02 隔离双集群验收](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md)

## 历史验收记录

BEN-12-01 的当前 PDF 路径复用原生 DSH 下载。隔离用例覆盖后续会话的按名与原路径找回、浏览器保存、原始字节读回和双账号隔离。生产类型与大小、目标 CSI 及关停后重开的联合结果待核准验证。
