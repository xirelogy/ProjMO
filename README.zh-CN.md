# ProjMO

[![最新稳定版](https://img.shields.io/github/v/release/xirelogy/ProjMO)](https://github.com/xirelogy/ProjMO/releases/latest)

[English](README.md) · **简体中文**

ProjMO 让你和编程智能体在同一个文件夹里管理项目。项目记录用 Markdown 编写，相关附件也保存在这里。智能体通过本地 MCP 服务查找文档、预留记录编号并报告修改。你可以在浏览器中阅读记录、查看关联文档，了解每次修改的原因。

## 快速上手

如果发行版提供二进制文件，可以[下载 Linux 或 macOS 压缩包](docs/install.md#download-a-release)。你也可以从源码[在 Linux 上安装 ProjMO](docs/install.md)或[在 macOS 上构建 ProjMO](docs/install.md#build-on-macos)。配套文档目前为英文。入门指南提供了可以直接发给智能体的提示词。

- **[新建 PMO](docs/getting-started.md#start-a-new-pmo)** — 创建项目记录文件夹，决定要跟踪哪些事项，然后写下第一条记录。
- **[导入已有项目文件](docs/getting-started.md#import-existing-project-files)** — 在副本上预览导入结果，审核智能体建议的目录结构，导入后核对原有编号和链接。

如果你的 PMO 已由 ProjMO 管理，可以直接连接 [Claude Code](docs/connect.md#claude-code-in-one-project)、[Codex](docs/connect.md#codex-in-one-project) 或[其他 MCP 客户端](docs/connect.md#other-stdio-clients)，然后[验证连接](docs/connect.md#verify-the-connection)。

## 浏览项目

在项目根目录下依次运行以下命令，查看项目状态、检查文件并启动本地阅读器。示例中的 `./pmo` 是项目记录所在的文件夹，请按实际情况替换。如果你从源码构建了 ProjMO，请将 `"$HOME/.local/bin/projmo"` 替换为 `bin/projmo` 的绝对路径。

```sh
"$HOME/.local/bin/projmo" status --root ./pmo
"$HOME/.local/bin/projmo" check --root ./pmo
"$HOME/.local/bin/projmo" serve --root ./pmo
```

打开[本地阅读器](http://127.0.0.1:8787/)，浏览目录、按编号搜索记录，或查看[今日计划](docs/running.md#planning-views)。阅读器中的项目文档为只读。你可以在[选项 → 语言](docs/running.md#choose-a-reader-language)中选择 English、简体中文或繁體中文。

智能体还可以通过[临时预览](docs/previews.md)展示图表、向你提问。你可以先保存部分答案，稍后从“预览”继续作答。请在预览过期或按 Ctrl+C 停止阅读器之前，让智能体把需要保留的决定写入相应的项目文档。

## 备份与迁移

备份时，请将项目文档、附件和 `.projmo/` 中需要长期保留的文件一起保存。与他人共享副本时，请排除 `.projmo/.live/`。ProjMO 可以根据项目数据重建本地 SQLite 缓存。详见[文件核对与恢复](docs/reconciliation.md)。

[用户指南](docs/README.md) · [MCP 工具参考](docs/mcp.md) · [更新日志与数据格式兼容性](CHANGELOG.md)
