# Cleaner

飞牛 fnOS 清理工具，处理应用卸载残留、跨系统垃圾文件、Docker 无用资源与回收站。

## 截图

![卸载残留](docs/1.png)

## 功能

- **卸载残留**：扫描各存储空间的 `@appdata`、`@appmeta`、`@appconf`、`@apphome`、`@appshare`，以及 `/usr/local/apps` 与 `/var/apps`
- **风险判定**：结合应用中心已安装清单、`app.pid`、端口占用、systemd 单元、同名 Docker 容器，给出 `safe` / `review` / `forbidden` 三级结论
- **隔离区**：残留清理即原子 `rename` 到隔离区，可整批还原；默认保留 7 天，到期自动释放
- **Docker**：清理已停止容器与无人引用的镜像，数据卷只展示不处理
- **垃圾文件**：Thumbs.db、desktop.ini、.DS_Store、._*、.Spotlight-V100、.fseventsd 等
- **回收站**：按保留天数手动或定时清理
- Web 界面与 CLI 共用同一套扫描、隔离逻辑，支持深浅色主题

## 安装

从 [Releases](https://github.com/Mrkinte/Cleaner/releases) 下载对应架构的 `cleaner-<版本>-fnos-x64.fpk` 或 `cleaner-<版本>-fnos-arm64.fpk`，在飞牛应用中心手动安装。

安装后服务只监听包目录下的 Unix Socket，经飞牛统一网关转发，仅管理员可访问。

## 命令行

```bash
sudo ./cleaner serve            # 默认监听 0.0.0.0:9090
sudo ./cleaner scan --json      # 扫描并输出完整报告
sudo ./cleaner clean --yes      # 扫描后把候选残留移入隔离区
```

| 命令 | 说明 |
| --- | --- |
| `scan [--json] [--quiet]` | 扫描并保存报告，可选 JSON 输出 |
| `clean [--dry-run] [--yes] [--include-review] [--app NAME]` | 清理残留，默认只预览 |
| `quarantine list` | 列出隔离批次 |
| `quarantine restore <批次ID>` | 还原整批 |
| `quarantine purge <批次ID>` | 释放整批，不可恢复 |
| `trash purge [--days N] [--yes]` | 清理回收站，默认只预览 |
| `docker prune [--yes]` | 清理已停止容器与无引用镜像，默认只预览 |
| `serve [--listen ADDR]` | 启动 Web 服务 |
| `serve --socket PATH --base-path PREFIX --gateway` | 以 Unix Socket 接入网关 |
| `version` | 输出版本号 |

扫描与清理需要 root。非 root 运行时权威清单与部分目录可能读不到。

## 配置

配置文件默认位于 `/var/lib/cleaner/config.json`，fpk 安装时放在包数据目录。设置页可修改大部分字段。

```json
{
  "listen": "0.0.0.0:9090",
  "dataDir": "/var/lib/cleaner",
  "trashRetentionDays": 30,
  "trashAutoPurge": false,
  "quarantineDays": 7,
  "whitelist": ["docker", "thumb", "@appcenter", "@apptemp", "appcenter-downloads"],
  "primaryColor": ""
}
```

`dataDir` 存放扫描结果、隔离批次索引与隔离负载；`trashAutoPurge` 开启后每天按 `trashRetentionDays` 清理一次回收站。

## 开发

需要 Go 1.27+、Node 22+、fnpack（仅打包 fpk 时）。

```bash
make build   # 构建前端并嵌入二进制，产物在 build/cleaner
make dev     # 前端热更新
make run     # 启动后端 API
make test    # 运行 Go 测试
```

前端在 `web/`（Vue 3 + Naive UI），通过 `go:embed` 打入二进制。打包安装包：

```bash
GOOS=linux GOARCH=amd64 make build-go VERSION=1.0.0
bash script/package-fpk.sh --arch x64 --version 1.0.0
```

## 许可

[MIT](LICENSE.txt)
