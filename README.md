# Bento

Bento 是一个面向团队的多用户 Agent 托管平台。成员使用组织账号登录后，就能在浏览器里打开自己的 Workspace，通过原生 DSH Web 使用 Agent、管理文件和继续之前的工作。

## 主要功能

- **统一登录**。通过 OIDC 接入组织的身份服务，管理员可以邀请成员和撤销访问权限。
- **独立工作空间**。每位成员拥有自己的 Workspace，文件与其他成员隔离保存。
- **按需运行**。成员打开 Workspace 时，平台按需分配计算资源。释放计算资源后，重新打开仍可使用原有文件。
- **运行管理**。运营人员可以查看环境状态、跟踪异常操作，并处理成员退出后的文件取回和数据清理。

## 系统架构

![Bento 通过 Provider 和 Gateway 接入 Kubernetes、E2B Embed 或 OpenShell 沙盒](docs/30-designs/bento-architecture.svg)

Bento Server 使用 Go 开发，PostgreSQL 保存成员、工作空间和操作记录。平台通过网关接入 DSH Web，首批部署采用 Kubernetes 管理沙盒和持久存储。开发环境也支持接入 E2B Embed 和 OpenShell。

## 快速开始

安装 Go 1.25.3 或兼容的更新版本，以及 [.node-version](.node-version) 指定的 Node.js。在仓库根目录安装依赖并运行检查。

```sh
npm ci --ignore-scripts
npm run check
```

启动服务前，按[环境配置指引](ENVIRONMENTS-GUIDE.md)准备 PostgreSQL、OIDC、HTTPS 入口和沙盒后端。参考 [.env.example](.env.example) 配置并导出环境变量后，运行以下命令。

```sh
npm run dev
```

通过配置的门户地址登录，打开默认 Workspace 即可进入 DSH Web。

## 了解更多

- [产品需求](docs/10-requirements/BENTO-REQUIREMENTS.md)
- [系统架构](docs/30-designs/BENTO-DESIGN.md)
- [功能与部署进展](docs/40-readiness/CURRENT-READINESS.md)
