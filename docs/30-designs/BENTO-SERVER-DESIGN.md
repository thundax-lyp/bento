# Bento Server 设计

状态为 MVP 设计草案。服务源码位于 `apps/bento-server/`，当前只有 Go 启动骨架。产品行为以 [Bento 整体需求](../10-requirements/BENTO-REQUIREMENTS.md) 为准。跨集群拓扑、后端准入和完整生产恢复见 [Bento 整体设计](BENTO-DESIGN.md)。请求与返回定义见 [Bento Server 接口](../20-interfaces/BENTO-SERVER-INTERFACE.md)。

## 交付边界

Bento Server 是一个 Go 可执行文件，入口为 `apps/bento-server/main.go`，同目录的 `go.mod` 声明该工程的 Go 模块。MVP 在平台集群运行，连接独立的 Kubernetes 沙盒集群。用户从 Bento 门户经 OIDC 登录，进入已授权沙盒内的原生 DSH Web。用户输入凭据的页面由 OIDC 提供方托管。

Bento Server 管理登录会话、成员准入、Workspace 归属、环境访问及生命周期。DSH Web 管理对话、文件导入和自身会话。Bento 按绑定挂载原 Workspace 与 DSH 持久数据。固定 DSH 版本后，用干净的 DSH Home 验证默认 Workspace 可从 Web 选择或打开，并实际导入 PDF 到 `/workspace`。只有官方能力与现成插件经验证无法满足这两项时，才增加对应的小扩展。

## 内部分工

以下是实现时的包边界。各包随职责落地创建。

| 包                     | 职责                                                           |
| ---------------------- | -------------------------------------------------------------- |
| `internal/web`         | 门户、运营页面及平台 HTTP 入口，调用身份和业务服务。           |
| `internal/auth`        | OIDC 登录、会话、成员和角色授权。                              |
| `internal/gateway`     | 解析已授权环境，代理原生 DSH Web 请求和长连接。                |
| `internal/environment` | 持久化环境操作，推进分配、停止、重开与释放，核对后端结果。     |
| `internal/workspace`   | 管理 Workspace 的归属、存储绑定、取回和销毁锁定。              |
| `internal/provider`    | 定义生命周期与连接接口，在首批实现 Kubernetes adapter。        |
| `internal/store`       | 保存平台会话、成员、环境、Workspace 与操作记录，提供事务边界。 |

启动入口装配依赖。生命周期服务和 Gateway 通过 Provider 接口访问后端。环境与 Workspace 服务分别维护计算与数据边界，共用事务约束同一 Workspace 的冲突操作。数据库保存归属、存储引用和操作记录，文件及 DSH 持久数据由 Workspace 对应存储承载。

## MVP 主流程

1. **准入与登录。** 运营人员批准成员。OIDC 回调校验身份后建立 Bento 会话。门户查询该用户的默认 Workspace。
2. **打开 Workspace。** Workspace 服务登记打开操作后，首次使用时以稳定 Workspace ID 创建独立于沙盒生命周期的 PVC，核对归属后保存实际存储绑定。环境服务把该绑定交给 Kubernetes adapter 创建沙盒，确认挂载与 DSH 就绪后完成操作。门户读取 Workspace 摘要并按接口兑换环境入口，Gateway 通过绑定完成 DSH 启动认证。
3. **继续使用原数据。** 在 DSH Web 导入 PDF 并记录落盘路径。停止或释放后再次打开，控制面核对旧写入权，在新环境挂载原数据。DSH 自行加载会话和配置。验收从同一路径读取 PDF，并与源文件校验值对照。
4. **正常退出和处置。** 运营人员撤销成员访问，确认环境停止及卷进入保留状态。经授权，从集群内临时只读任务挂载该成员的 PVC，取回授权范围内的文件后结束任务。销毁由 Workspace 服务单独受理，锁定目标并核对写入权与原绑定，使用现有 Kubernetes 客户端处置独立 PVC 及其底层存储。确认实际删除后记录结果。

MVP 按需求中 BEN-A01 至 BEN-A03 验收。状态和操作记录从首版持久化。副本接手、异常对账、备份还原及 E2B、OpenShell 准入在生产前分别验收。后端超时不得显示完成；访问授权、原卷绑定和写入权校验随正常链路实现。
