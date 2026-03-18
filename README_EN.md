# X Mover — Cross-Device File Transfer Tool

X Mover is a lightweight cross-device file transfer tool. Double-click to run on PC, scan a QR code with your phone, and start transferring files and text instantly — no app installation or account login required.

## Features

- Zero setup on PC — just double-click the executable, browser opens automatically with a QR code
- Phone scans the QR code and opens directly in the browser — no app needed
- Bidirectional file and text transfer between PC and phone
- Chunked transfer for large files (1 MB/chunk) with progress indication and flow control
- Multi-client support — each client session is fully isolated
- Automatic reconnection on disconnect with history recovery
- Compatible with WeChat's built-in browser for QR scanning
- Windows system tray icon with no console window
- Self-hosted deployment supported

## Architecture

```
┌──────────┐         ┌──────────────┐         ┌──────────┐
│    PC    │◄──ws──►│ Relay Server  │◄──ws──►│  Phone   │
│  xmover  │         │    relay     │         │ Browser  │
└──────────┘         └──────────────┘         └──────────┘
```

- **xmover**: Client application. Starts a local Web UI server and communicates with the phone through the relay.
- **relay**: Relay server. Bridges WebSocket connections between the two endpoints, enabling cross-network transfers.

## Quick Start

### Direct Usage

1. Download `xmover.exe` (Windows)
2. Double-click to run — the browser opens automatically and displays a QR code
3. Scan the QR code with your phone and open the link in the browser
4. Start transferring files and text

### Command-Line Options

```bash
xmover [--mode disposable|permanent] [--port 8765] [--relay-url ws://...]
```

| Flag | Description | Default |
|------|-------------|---------|
| `--mode` | Installation mode: `disposable` (auto-cleanup on exit) / `permanent` (persistent) | `disposable` |
| `--port` | Local Web UI port | `8765` |
| `--relay-url` | Relay server URL (skips auto-detection) | Auto-detect |

### Configuration File

X Mover supports a YAML configuration file `xmover.yaml`, placed in the same directory as the executable or the current working directory. Command-line flags take precedence over the config file.

```yaml
relay:
  # Local relay server URL (tried first)
  local_url: "ws://127.0.0.1:5005"
  # Remote relay server URL (fallback when local is unavailable)
  remote_url: "wss://moobc.cn/xmover"

server:
  # Local Web UI server port
  port: 8765

# Installation mode: disposable or permanent
mode: ""
```

Priority order: Command-line flags > Config file > Built-in defaults

## Building from Source

### Prerequisites

- Go 1.22+
- [go-winres](https://github.com/tc-hib/go-winres) (required for Windows builds to embed icon resources)

### Build Commands

On Windows, simply run:

```bash
build.bat
```

Or build manually:

```bash
# Build client (Windows GUI mode, no console window)
go-winres make --in cmd/xmover/winres/winres.json --out cmd/xmover/rsrc
go build -ldflags "-H windowsgui" -o output/xmover.exe ./cmd/xmover

# Build relay server (Windows GUI mode)
go-winres make --in cmd/relay/winres/winres.json --out cmd/relay/rsrc
go build -ldflags "-H windowsgui" -o output/relay.exe ./cmd/relay

# Build relay server (Linux)
GOOS=linux GOARCH=amd64 go build -o output/relay-linux ./cmd/relay
```

Build artifacts are output to the `output/` directory.

## Self-Hosted Deployment

To self-host, you only need to deploy the relay server. Then point your clients to your relay address.

### 1. Deploy the Relay Server

#### Run Directly

```bash
# Linux
./relay-linux --addr :5005

# Windows
relay.exe --addr :5005
```

Relay server flags:

| Flag | Description | Default |
|------|-------------|---------|
| `--addr` | Listen address | `:5005` |
| `--max-age` | Maximum session idle time | `30m` |
| `--tls-cert` | Path to TLS certificate file (PEM) | — |
| `--tls-key` | Path to TLS private key file (PEM) | — |

#### Manage with systemd (Recommended)

Create `/etc/systemd/system/xmover-relay.service`:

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

### 2. Nginx Reverse Proxy (Optional)

If you need domain-based access with HTTPS, configure an Nginx reverse proxy:

```nginx
upstream xmover_servers {
    server 127.0.0.1:5005;
}

# Add inside your HTTPS server block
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

    # WebSocket long-connection timeout (match relay session max-age)
    proxy_connect_timeout 60s;
    proxy_send_timeout 1800s;
    proxy_read_timeout 1800s;

    # File transfer size limit
    client_max_body_size 200M;
}
```

Key notes:
- WebSocket upgrade headers (`Upgrade` + `Connection`) are required
- `proxy_send_timeout` and `proxy_read_timeout` must be long enough to avoid timeouts during large file transfers
- Adjust `client_max_body_size` as needed

### 3. Client Configuration

Update the client's `xmover.yaml` to point to your relay server:

```yaml
relay:
  # If client and relay are on the same LAN
  local_url: "ws://192.168.1.100:5005"
  # Remote relay address (via domain + Nginx reverse proxy)
  remote_url: "wss://your-domain.com/xmover"
```

Or connect directly via IP (without Nginx):

```yaml
relay:
  local_url: "ws://your-server-ip:5005"
  remote_url: "ws://your-server-ip:5005"
```

## Relay Connection Strategy

When xmover starts, it determines the relay address in the following order:

1. If `--relay-url` is specified, use it directly
2. Otherwise, attempt to connect to `local_url` from the config file (TCP probe, 1-second timeout)
3. If local is unavailable, fall back to `remote_url`

The QR code URL automatically replaces `127.0.0.1` with the machine's LAN IP so the phone can access it.

## Project Structure

```
├── cmd/
│   ├── xmover/          # Client entry point
│   └── relay/           # Relay server entry point
├── internal/
│   ├── config/          # YAML configuration loading
│   ├── webui/           # Web UI HTTP/WebSocket handlers
│   ├── relay/           # Relay bridging logic
│   ├── session/         # Session management
│   ├── transfer/        # File transfer engine
│   ├── network/         # Network utilities
│   ├── install/         # Installation mode management
│   ├── cleanup/         # Temporary file cleanup
│   ├── models/          # Core data structures
│   └── tray/            # System tray integration
├── web/
│   └── static/          # Embedded frontend assets (HTML/CSS/JS)
├── xmover.yaml          # Configuration file template
├── nginx.conf           # Nginx configuration reference
└── build.bat            # Windows build script
```

## Donate

If X Mover has been helpful to you, feel free to buy the author a coffee ☕

<img src="docs/donate.png" alt="WeChat Appreciation QR Code" width="300">

## License

MIT License
