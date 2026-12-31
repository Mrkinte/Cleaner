# Cleaner - 清理工具

一款专为飞牛 fnOS 开发的清理工具，清理应用卸载残留、跨系统垃圾文件、Docker 无用资源等。

## 截图

![卸载残留](docs/1.png)

## 功能

- **卸载残留**：扫描并清理已卸载 App 的残留文件、所属用户（组）等
- **Docker**：清理已停止容器与无人引用的镜像
- **跨系统遗留**：清理 Thumbs.db、desktop.ini、.DS_Store、._*、.Spotlight-V100、.fseventsd 等
- **空间分析**：按存储空间聚合目录体积与项目数，以环形图展示
- **定向清理**：按父目录、通配符、大小与日期范围等条件筛选文件或目录，批量移至回收站
- **回收站**：按保留天数手动或定时清理

## 安装

- 方案1：在飞牛`应用中心`中搜索`Cleaner - 清理工具`直接进行安装。

- 方案2：从 [Releases](https://github.com/Mrkinte/Cleaner/releases) 下载对应架构的 `cleaner-<版本>-fnos-x64.fpk` 或 `cleaner-<版本>-fnos-arm64.fpk`，在飞牛应用中心手动安装。

## 命令行

```bash
sudo ./cleaner serve            # 默认监听 127.0.0.1:9090，特权操作在进程内执行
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
| `serve [--listen ADDR] [--helper PATH]` | 调试用，正常由飞牛网关经 Unix Socket 转发，`--helper` 指向特权执行器 |
| `serve --socket PATH --base-path PREFIX --gateway` | 以 Unix Socket 接入网关 |
| `helper --socket PATH [--user NAME]` | 启动特权执行器，需 root 运行 |
| `version` | 输出版本号 |

扫描与清理需要 root 权限：安装包内由 `helper` 提供，命令行直接运行时需 `sudo`。`serve` 未配置 `--helper` 时在进程内直接执行特权操作，仅适合调试。

## 配置

配置文件默认位于 `/var/lib/cleaner/config.json`，fpk 安装时放在包数据目录。设置页可修改大部分字段。

```json
{
  "listen": "127.0.0.1:9090",
  "dataDir": "/var/lib/cleaner",
  "trashRetentionDays": 30,
  "trashAutoPurge": false,
  "quarantineDays": 7,
  "whitelist": ["docker", "thumb", "@appcenter", "@apptemp", "appcenter-downloads"],
  "primaryColor": ""
}
```

`dataDir` 存放扫描结果、隔离批次索引与隔离负载；扫描结果与批次索引归包用户所有，隔离负载由 `helper` 写入，`payload` 目录不要整体改属主，否则还原后的应用目录会丢失原有归属。`trashAutoPurge` 开启后每天按 `trashRetentionDays` 清理一次回收站。

## 开发

需要 Go 1.27+、Node 22+、fnpack（仅打包 fpk 时）。

```bash
make build   # 构建前端并嵌入二进制，产物在 build/cleaner
make dev     # 前端热更新
make run     # 启动后端 API，未接 helper 时需 root 才能完整扫描
make test    # 运行 Go 测试
```

本地调试分权模式：

```bash
mkdir -p /tmp/cleaner-data
printf '{"dataDir":"/tmp/cleaner-data"}\n' > /tmp/cleaner.json
sudo ./build/cleaner helper -socket /tmp/cleaner-helper.sock -config /tmp/cleaner.json
./build/cleaner serve -helper /tmp/cleaner-helper.sock -config /tmp/cleaner.json
```

前端在 `web/`（Vue 3 + Naive UI），通过 `go:embed` 打入二进制。打包安装包：

```bash
GOOS=linux GOARCH=amd64 make build-go VERSION=1.0.0
bash script/package-fpk.sh --arch x64 --version 1.0.0
```

## 许可

[MIT](LICENSE.txt)
