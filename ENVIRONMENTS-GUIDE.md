# Bento 环境文件填写指引

在当前 checkout 根目录用本地 `ENVIRONMENTS.md` 记录实际环境。该文件由 Git 忽略。Go 版本见 [go.mod](apps/bento-server/go.mod)，Node.js 版本见 [.node-version](.node-version)，运行变量见 [.env.example](.env.example)。在仓库根目录用 `npm ci --ignore-scripts` 安装锁定依赖；启动与检查命令见 [package.json](package.json) 中的 `dev` 和 `check`。

| 要提供的环境 | 在 `ENVIRONMENTS.md` 中填写                                                                                                                                                                                   |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 本地开发     | checkout 路径、Go 与 Node.js/npm 版本，以及构建、运行和检查分别在哪台机器执行。使用 Docker 时填写实际 Docker context；使用远端时填写 SSH 目标、工作目录、访问方式及代理配置。                                 |
| MVP 联调     | 平台与沙盒 Kubernetes 集群的 context 和命名空间，平台入口与 TLS、测试 OIDC、持久状态数据库、Sandbox 控制器、DSH 版本及镜像、私有 Web 路径和 Workspace PVC 的 StorageClass。记录服务端点、访问方式和配置位置。 |
| 测试与验收   | 本次要验证的场景、实际环境、启动及验证入口、测试账号或凭据位置，以及证据存放位置。生产专项环境按 [Readiness 索引](docs/40-readiness/INDEX.md) 的对应清单准备。                                                |

AI 接手时先读取当前 checkout 的 `ENVIRONMENTS.md`，按任务选择其中可用的开发或测试环境。缺少必要配置时标为待填写，已有配置尚未核实时标为待验证。机器地址、账号和凭据只放在本地环境文件或其引用的本地位置。
