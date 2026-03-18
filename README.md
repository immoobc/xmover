# X Mover — 跨端文件传输工具

X Mover 是一个轻量级的跨设备文件传输工具。PC 端双击运行，手机扫码即可互传文件和文本，无需安装 App、无需登录账号。

## 功能特性

- PC 端双击 exe 即用，自动打开浏览器显示二维码
- 手机扫码直接在浏览器中打开，无需安装任何 App
- 支持文件和文本双向传输
- 大文件分块传输（1MB/chunk），带进度显示和流控
- 支持多客户端同时使用，数据互相独立
- 断线自动重连，重连后恢复历史记录
- 支持微信内置浏览器扫码使用
- Windows 系统托盘图标，无控制台窗口
- 支持私有化部署

## 架构概览

```
┌──────────┐         ┌──────────────┐         ┌──────────┐
│  PC 端   │◄──ws──►│  Relay 服务器  │◄──ws──►│  手机端   │
│ xmover   │         │    relay     │         │  浏览器   │
└──────────┘         └──────────────┘         └──────────┘
```

- **xmover**：客户端程序，启动本地 Web UI 服务，通过 relay 与手机通信
- **relay**：中继服务器，桥接两端的 WebSocket 连接，支持跨网络传输

## 快速开始

### 直接使用

1. 下载 `xmover.exe`（Windows）
2. 双击运行，浏览器自动打开并显示二维码
3. 手机扫描二维码，在浏览器中打开
4. 开始互传文件和文本

### 命令行参数

```bash
xmover [--mode disposable|permanent] [--port 8765] [--relay-url ws://...]
```

| 参数 | 说明 | 默认值 |
|------|------|--------|
| `--mode` | 安装模式：`disposable`（退出自动清理）/ `permanent`（持久化） | `disposable` |
| `--port` | 本地 Web UI 端口 | `8765` |
| `--relay-url` | 指定 relay 服务器地址（跳过自动检测） | 自动检测 |

### 配置文件

支持 YAML 配置文件 `xmover.yaml`，放在 exe 同目录或当前工作目录下。命令行参数优先级高于配置文件。

```yaml
relay:
  # 本地 relay 服务地址（优先尝试连接）
  local_url: "ws://127.0.0.1:5005"
  # 远程 relay 服务地址（本地不可用时回退）
  remote_url: "wss://moobc.cn/xmover"

server:
  # 本地 Web UI 服务端口
  port: 8765

# 安装模式: disposable 或 permanent
mode: ""
```

配置优先级：命令行参数 > 配置文件 > 内置默认值

## 从源码构建

### 环境要求

- Go 1.22+
- Windows 构建需要 [go-winres](https://github.com/tc-hib/go-winres)（用于嵌入图标资源）

### 构建命令

Windows 下直接运行：

```bash
build.bat
```

或手动构建：

```bash
# 构建客户端（Windows GUI 模式，无控制台窗口）
go-winres make --in cmd/xmover/winres/winres.json --out cmd/xmover/rsrc
go build -ldflags "-H windowsgui" -o output/xmover.exe ./cmd/xmover

# 构建 relay 服务器（Windows GUI 模式）
go-winres make --in cmd/relay/winres/winres.json --out cmd/relay/rsrc
go build -ldflags "-H windowsgui" -o output/relay.exe ./cmd/relay

# 构建 relay 服务器（Linux）
GOOS=linux GOARCH=amd64 go build -o output/relay-linux ./cmd/relay
```

构建产物在 `output/` 目录下。

## 私有化部署

私有化部署只需要部署 relay 中继服务器，客户端配置指向你的 relay 地址即可。

### 1. 部署 Relay 服务器

#### 直接运行

```bash
# Linux
./relay-linux --addr :5005

# Windows
relay.exe --addr :5005
```

Relay 启动参数：

| 参数 | 说明 | 默认值 |
|------|------|--------|
| `--addr` | 监听地址 | `:5005` |
| `--max-age` | 会话最大空闲时间 | `30m` |
| `--tls-cert` | TLS 证书文件路径 | 无 |
| `--tls-key` | TLS 私钥文件路径 | 无 |

#### 使用 systemd 管理（推荐）

创建 `/etc/systemd/system/xmover-relay.service`：

```ini
[Unit]
Description=X Mover Relay Server
After=network.target

[Service]
Type=simple
ExecStart=/opt/xmover/relay-linux --addr :5005
Restart=always
RestartSec=5
User=www-data

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl enable xmover-relay
sudo systemctl start xmover-relay
```

### 2. 配置 Nginx 反向代理（可选）

如果需要通过域名和 HTTPS 访问，配置 Nginx 反向代理：

```nginx
upstream xmover_servers {
    server 127.0.0.1:5005;
}

# 在 HTTPS server 块中添加
location /xmover/ {
    proxy_pass http://xmover_servers/;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_buffering off;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";

    # WebSocket 长连接超时（匹配 relay session max-age）
    proxy_connect_timeout 60s;
    proxy_send_timeout 1800s;
    proxy_read_timeout 1800s;

    # 文件传输大小限制
    client_max_body_size 200M;
}
```

关键配置说明：
- 必须启用 WebSocket 升级（`Upgrade` + `Connection` 头）
- `proxy_send_timeout` 和 `proxy_read_timeout` 需要足够长，否则大文件传输会超时
- `client_max_body_size` 根据需要调整

### 3. 客户端配置

修改客户端的 `xmover.yaml`，指向你的 relay 服务器：

```yaml
relay:
  # 如果客户端和 relay 在同一局域网
  local_url: "ws://192.168.1.100:5005"
  # 远程 relay 地址（通过域名 + Nginx 反代）
  remote_url: "wss://your-domain.com/xmover"
```

或者直接通过 IP 访问（不走 Nginx）：

```yaml
relay:
  local_url: "ws://your-server-ip:5005"
  remote_url: "ws://your-server-ip:5005"
```

## Relay 连接策略

xmover 启动时按以下顺序确定 relay 地址：

1. 如果指定了 `--relay-url` 参数，直接使用
2. 否则尝试连接配置文件中的 `local_url`（TCP 探测，1 秒超时）
3. 本地不可用则回退到 `remote_url`

QR 码中的地址会自动将 `127.0.0.1` 替换为本机局域网 IP，确保手机可以访问。

## 项目结构

```
├── cmd/
│   ├── xmover/          # 客户端入口
│   └── relay/           # Relay 服务器入口
├── internal/
│   ├── config/          # YAML 配置加载
│   ├── webui/           # Web UI HTTP/WebSocket 处理
│   ├── relay/           # Relay 桥接逻辑
│   ├── session/         # 会话管理
│   ├── transfer/        # 文件传输引擎
│   ├── network/         # 网络工具
│   ├── install/         # 安装模式管理
│   ├── cleanup/         # 临时文件清理
│   └── tray/            # 系统托盘
├── web/
│   └── static/          # 嵌入的前端资源（HTML/CSS/JS）
├── xmover.yaml          # 配置文件模板
├── nginx.conf           # Nginx 配置参考
└── build.bat            # Windows 构建脚本
```

## 捐赠支持

如果 X Mover 对你有帮助，欢迎请作者喝杯咖啡 ☕

<img src="docs/donate.png" alt="微信赞赏码" width="300">

## 许可证

MIT License
