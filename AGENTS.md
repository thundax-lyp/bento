# Bento 仓库协作约定

- 各任务使用独立的 Git clone。使用用户指定且已核实的 checkout，避免复用旧 Bento 的执行或部署目录。
- 环境相关工作先查看 `ENVIRONMENTS.md`，缺少该文件时用 `ENVIRONMENTS.example.md`。可移植的工具版本和初始化命令应记录在受 Git 管理的文件中。
- 提交前执行 `./scripts/check.sh`。若增加正常入口或工具依赖，同步更新 README、环境模板及 CI。
- 工程规则见 [仓库治理](docs/00-governance/REPOSITORY.md)，技能位于 `.agents/skills/`。
