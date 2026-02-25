# server-monitor

一个基于 Go 的轻量级 `server + client` 监控系统。

## 功能
- client 定时上报主机指标：CPU、内存、磁盘、负载
- 进程存活监控（按名称）
- 可选 Redis 健康指标（ping 延迟、内存、连接数、命中率）
- 可选 MySQL 健康指标（ping 延迟、连接线程、最大连接、uptime）
- 可选 Docker 容器状态与资源指标
- server 端内存保存最近 N 秒历史数据（默认 300 秒）
- server 端登录鉴权（支持 URL 传参自动登录 `?u=xxx&p=yyy`）
- 单页 Dashboard：按 client 查看实时数据 + 历史折线图
- 通知配置：支持按节点+指标配置阈值通知（Email / Telegram，可多选），配置持久化到嵌入式 SQLite

## 启动
1. 安装依赖
   ```bash
   go mod tidy
   ```
2. 启动 server
   ```bash
   go run ./cmd/server -config configs/server.json
   ```
3. 启动 client
   ```bash
   go run ./cmd/client -config configs/client.json
   ```
4. 打开 `http://127.0.0.1:8080`
   - 默认账号密码：`admin / admin123`
   - URL 自动登录示例：`http://127.0.0.1:8080/?u=admin&p=admin123`

## 编译命令
以下命令在项目根目录执行，输出到 `build/` 目录。

Linux:
```bash
mkdir -p build
GOOS=linux GOARCH=amd64 go build -o build/server-linux-amd64 ./cmd/server
GOOS=linux GOARCH=amd64 go build -o build/client-linux-amd64 ./cmd/client
```

macOS:
```bash
mkdir -p build
GOOS=darwin GOARCH=amd64 go build -o build/server-darwin-amd64 ./cmd/server
GOOS=darwin GOARCH=amd64 go build -o build/client-darwin-amd64 ./cmd/client
```

Windows (PowerShell):
```powershell
New-Item -ItemType Directory -Force build | Out-Null
$env:GOOS="windows"; $env:GOARCH="amd64"; go build -o build/server-windows-amd64.exe ./cmd/server
$env:GOOS="windows"; $env:GOARCH="amd64"; go build -o build/client-windows-amd64.exe ./cmd/client
Remove-Item Env:GOOS, Env:GOARCH
```

## Server 配置文件
server 端统一从配置文件读取，默认路径：`configs/server.json`。

关键字段：
- `addr`：监听地址，默认 `:8080`
- `username`：登录用户名
- `password`：登录密码
- `static_dir`：静态页面目录，默认 `web`
- `retention_seconds`：历史保留秒数，默认 `300`
- `db_path`：嵌入式数据库文件路径，默认 `data/server.db`
- `proxy`：代理配置（用于 Telegram 发送）
- `notify`：通知渠道配置（email/tg）

`proxy` 说明：
- `host` + `port` 同时配置时启用代理
- `scheme` 默认 `http`
- `username` / `password` 可选

说明：
- 页面铃铛弹窗只配置“节点规则”（阈值、间隔、连续次数、是否启用 Email/TG）。
- SMTP 与 Telegram 的连接参数不在页面编辑。
- 通知发送最短间隔：Telegram `2 分钟`，Email `10 分钟`。若规则中设置的 `interval_seconds` 更大，则按更大值执行。

## 效果
<img src="doc/1.png"/>
<img src="doc/2.png"/>
<img src="doc/3.png"/>