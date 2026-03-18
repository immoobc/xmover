# Design Document: X Mover（万能互传）

## Overview

X Mover 是一款跨平台轻量级文件传输工具，全部使用 Go 语言实现。Go 编译为单一二进制文件，天然支持交叉编译到 Windows、macOS、Linux、Android 和 iOS，部署极其简单——拷贝一个文件即可运行。

系统架构分为两部分：
1. **客户端（xmover）**：Go 编写的命令行 + Web UI 工具。启动后在本地开一个 HTTP 服务，通过浏览器提供操作界面（文件选择、QR 扫码、传输进度等）。移动端通过浏览器访问同一 Web UI。
2. **中继服务器（xmover-relay）**：Go 编写的 WebSocket 中继服务，用于不在同一局域网的设备间转发数据。

设备配对通过 QR Code 扫码完成，传输优先走局域网直连，不在同一网络时自动回退到互联网中继。

技术选型理由：
- Go：单一二进制、交叉编译、高并发、体积小（通常 10-15MB）
- 内嵌 Web UI：无需安装额外框架，浏览器即客户端，手机扫码后直接在浏览器操作
- WebSocket：全双工通信，适合实时双向传输
- mDNS：零配置局域网设备发现

参考了 [croc](https://schollz.com/post/croc/) 的中继架构设计思路（relay-assisted peer-to-peer）。

## Architecture

```mermaid
graph TB
    subgraph "Device A (e.g. Desktop)"
        GA[Go Binary: xmover]
        WA[Embedded Web UI]
        BA[Browser]
        BA -->|HTTP| WA
        WA --> GA
    end

    subgraph "Device B (e.g. Mobile)"
        BB[Browser]
    end

    subgraph "Network Layer"
        LN[Local Network<br/>mDNS + Direct WebSocket]
        RS[Relay Server<br/>xmover-relay]
    end

    GA <-->|Direct WS| LN
    BB <-->|WS| LN
    GA <-->|WS over TLS| RS
    BB <-->|WS over TLS| RS
    BB -->|Scan QR| BA
```

移动端使用方式：Device A 启动 xmover 后显示 QR Code，手机扫码后在浏览器中打开 Web UI，即可双向传输文件。无需在手机上安装任何应用。

### 连接建立流程

```mermaid
sequenceDiagram
    participant A as Device A (xmover)
    participant R as Relay Server
    participant B as Device B (Browser)

    A->>A: Generate session token
    A->>R: Register session token
    A->>A: Display QR Code (token + relay URL + LAN IP)
    B->>B: Scan QR Code
    B->>B: Try direct LAN connection
    alt LAN available
        B->>A: Direct WebSocket connect
        A->>B: Session established (LAN mode)
    else LAN unavailable
        B->>R: Connect with session token
        R->>A: Bridge WebSocket connections
        A->>B: Session established (Relay mode)
    end
```

## Components and Interfaces

### 1. Session Manager

负责设备配对和会话生命周期管理。

```go
// SessionManager manages device pairing and session lifecycle.
type SessionManager struct {
    activeSession *Session
    mu            sync.Mutex
}

type SessionInfo struct {
    SessionID  string `json:"sessionId"`
    Token      string `json:"token"`
    RelayURL   string `json:"relayUrl"`
    LANAddress string `json:"lanAddress,omitempty"`
    QRCodeData string `json:"qrCodeData"`
}

type Session struct {
    SessionID string        `json:"sessionId"`
    Mode      string        `json:"mode"`   // "lan" or "relay"
    Status    string        `json:"status"` // "connecting", "connected", "disconnected"
    CreatedAt time.Time     `json:"createdAt"`
    Conn      *websocket.Conn `json:"-"`
}

// CreateSession generates a new session and returns QR code data.
func (sm *SessionManager) CreateSession(relayURL, lanAddr string) (*SessionInfo, error)

// JoinSession connects to an existing session using QR code data.
func (sm *SessionManager) JoinSession(qrData string) (*Session, error)

// GetActiveSession returns the current active session, or nil.
func (sm *SessionManager) GetActiveSession() *Session

// CloseSession terminates the active session.
func (sm *SessionManager) CloseSession() error
```

约束：每个设备同一时间最多维持一个活跃 Session。`CreateSession` 和 `JoinSession` 自动关闭旧 Session。

### 2. Transfer Engine

负责文件传输的核心逻辑，支持双向传输、分块、断点续传。

```go
// TransferEngine handles file transfer logic.
type TransferEngine struct {
    session    *Session
    chunkSize  int // default 1MB
    maxConcur  int // default 10
}

type TransferItem struct {
    ID       string `json:"id"`
    Type     string `json:"type"` // "file", "image", "text"
    Name     string `json:"name"`
    Size     int64  `json:"size"`
    MimeType string `json:"mimeType"`
    Checksum string `json:"checksum"` // "sha256:..."
}

type TransferResult struct {
    TransferID       string `json:"transferId"`
    Status           string `json:"status"` // "completed", "failed", "cancelled"
    BytesTransferred int64  `json:"bytesTransferred"`
    Error            string `json:"error,omitempty"`
}

// Send transmits one or more items to the connected peer.
func (te *TransferEngine) Send(items []TransferItem, readers []io.Reader) ([]TransferResult, error)

// Receive handles incoming transfer items, writing to the output directory.
func (te *TransferEngine) Receive(outputDir string, callback func(item TransferItem, progress float64)) error

// Retry re-sends a previously failed transfer.
func (te *TransferEngine) Retry(transferID string) (*TransferResult, error)
```

大文件（>100MB）自动启用分块传输，每块 1MB，支持断点续传。并发传输上限 10 个 TransferItem。

### 3. Network Layer

负责网络连接管理，包括局域网发现和中继回退。

```go
// NetworkLayer manages network connections.
type NetworkLayer struct{}

type ConnectionTarget struct {
    SessionToken string `json:"sessionToken"`
    LANAddress   string `json:"lanAddress,omitempty"`
    RelayURL     string `json:"relayUrl"`
}

// DiscoverLAN finds devices on the local network via mDNS.
func (nl *NetworkLayer) DiscoverLAN() ([]string, error)

// Connect establishes a WebSocket connection, trying LAN first then relay.
func (nl *NetworkLayer) Connect(target ConnectionTarget) (*websocket.Conn, string, error)

// DetectNetworkType returns "lan", "internet", or "offline".
func (nl *NetworkLayer) DetectNetworkType(lanAddr string) string
```

### 4. Cleanup Engine

负责一次性模式下的数据清理和程序自毁。

```go
// CleanupEngine handles disposable mode cleanup.
type CleanupEngine struct {
    baseDir string // isolated directory for all temp data
}

type CleanupResult struct {
    FilesDeleted     int      `json:"filesDeleted"`
    BytesFreed       int64    `json:"bytesFreed"`
    PendingDeletions []string `json:"pendingDeletions"`
}

// RegisterExitHook sets up OS signal handlers for cleanup on exit.
func (ce *CleanupEngine) RegisterExitHook()

// PerformCleanup deletes all files in the isolated directory.
func (ce *CleanupEngine) PerformCleanup() (*CleanupResult, error)

// ScheduleDeferredDeletion handles locked files (Windows: MoveFileEx, Unix: rm on reboot).
func (ce *CleanupEngine) ScheduleDeferredDeletion(paths []string) error

// EnsurePathInBaseDir validates that a path is within the isolated directory.
func (ce *CleanupEngine) EnsurePathInBaseDir(path string) error
```

### 5. Relay Server

独立的 Go 二进制，负责信令和数据转发。

```go
// RelayServer bridges WebSocket connections between devices.
type RelayServer struct {
    sessions map[string]*RelaySession
    mu       sync.RWMutex
}

type RelaySession struct {
    Token     string
    Conn1     *websocket.Conn
    Conn2     *websocket.Conn
    CreatedAt time.Time
}

// RegisterSession registers a new session token, waiting for two connections.
func (rs *RelayServer) RegisterSession(token string) error

// HandleConnection accepts a WebSocket connection and pairs it with the session.
func (rs *RelayServer) HandleConnection(token string, conn *websocket.Conn) error

// BridgeConnections forwards data between two paired connections.
func (rs *RelayServer) BridgeConnections(session *RelaySession) error

// CleanExpiredSessions removes sessions older than maxAge.
func (rs *RelayServer) CleanExpiredSessions(maxAge time.Duration)
```

### 6. Web UI (Embedded)

使用 Go 的 `embed` 包将静态 HTML/CSS/JS 文件嵌入二进制。Web UI 提供：

- QR Code 显示和扫描（使用 jsQR 库）
- 文件选择和拖拽上传
- 传输进度显示
- 文本直接粘贴发送
- 安装模式选择（一次性 / 永久）

Web UI 通过 WebSocket 与本地 Go 服务通信，实现实时状态更新。

## Data Models

### Transfer Metadata JSON Envelope

```json
{
  "version": "1.0",
  "messageType": "transfer_metadata",
  "transferId": "uuid-v4",
  "items": [
    {
      "id": "item-uuid",
      "type": "file",
      "name": "document.pdf",
      "size": 1048576,
      "mimeType": "application/pdf",
      "checksum": "sha256:abc123...",
      "chunks": 2,
      "chunkSize": 524288
    }
  ],
  "timestamp": "2026-03-13T10:00:00Z"
}
```

### QR Code Data Format

```json
{
  "v": 1,
  "t": "session-token",
  "r": "wss://relay.xmover.io",
  "l": "192.168.1.100:8765"
}
```

字段：`v` = 版本号，`t` = 会话令牌，`r` = 中继服务器地址，`l` = 局域网地址（可选）。

### Chunk Transfer Protocol

```json
{
  "messageType": "chunk",
  "transferId": "uuid",
  "itemId": "item-uuid",
  "chunkIndex": 0,
  "totalChunks": 100,
  "data": "<base64-encoded-chunk>",
  "checksum": "sha256:chunk-hash"
}
```

确认消息：

```json
{
  "messageType": "chunk_ack",
  "transferId": "uuid",
  "itemId": "item-uuid",
  "chunkIndex": 0,
  "status": "ok | error"
}
```

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system—essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

### Property 1: QR Code 数据完整性

*For any* generated session, the QR Code data SHALL contain a valid session token (non-empty string), a relay server URL (valid wss:// URL), and a version number. If a LAN address is available, it SHALL also be included.

**Validates: Requirements 1.1**

### Property 2: 连接路由正确性

*For any* pair of devices attempting to connect, if both devices share the same Local_Network, the routing decision SHALL be 'lan'; otherwise, the routing decision SHALL be 'relay'. The routing function is deterministic given the network state.

**Validates: Requirements 1.5, 1.6, 6.1, 6.2**

### Property 3: 会话唯一性不变量

*For any* sequence of session creation operations on a single device, after all operations complete, the device SHALL have at most one active Session. Specifically, creating a new Session SHALL cause all previously active Sessions on that device to have status 'disconnected'.

**Validates: Requirements 1.7, 1.8**

### Property 4: 传输项完整交付

*For any* set of Transfer_Items (of type file, image, or text) sent from Sender to Receiver over an established Session, the Receiver SHALL receive all items, and each received item's name, type, size, and content checksum SHALL match the original.

**Validates: Requirements 2.1, 2.2, 2.4**

### Property 5: 双向传输对称性

*For any* established Session between device A and device B, if device A can successfully send a Transfer_Item to device B, then device B SHALL also be able to send a Transfer_Item of the same type back to device A using the same Session.

**Validates: Requirements 2.6**

### Property 6: 清理完整性

*For any* set of files and directories created during a Disposable_Mode session, after the Cleanup_Engine performs cleanup, zero files from that session SHALL remain on the filesystem within the isolated directory.

**Validates: Requirements 3.2, 3.3**

### Property 7: 一次性模式路径隔离

*For any* file write operation performed by X_Mover in Disposable_Mode, the file path SHALL be within the single isolated temporary directory. No files SHALL be written outside this directory.

**Validates: Requirements 3.4**

### Property 8: 永久模式会话隔离

*For any* two distinct Sessions in Permanent_Mode on the same device, the file storage directories SHALL be disjoint. After ending a Session, all session-specific temporary data SHALL be deleted while the application installation remains intact.

**Validates: Requirements 4.4, 4.5**

### Property 9: 分块传输正确性

*For any* file larger than 100MB, the Transfer Engine SHALL split it into chunks. Reassembling all chunks in order SHALL produce a byte sequence identical to the original file (verified by checksum).

**Validates: Requirements 7.4**

### Property 10: 传输元数据序列化往返

*For any* valid TransferItem metadata object, serializing it to a JSON envelope and then deserializing the JSON envelope back SHALL produce an object equivalent to the original.

**Validates: Requirements 8.1, 8.2**

### Property 11: JSON Schema 验证

*For any* JSON string that does not conform to the transfer metadata schema (missing required fields, wrong types, or malformed JSON), the schema validator SHALL reject it and return an error.

**Validates: Requirements 8.3**

### Property 12: TLS 加密不变量

*For any* data transfer connection established by X_Mover, the connection protocol SHALL use TLS encryption (wss:// for WebSocket connections).

**Validates: Requirements 6.3**

## Error Handling

### 连接错误

| 错误场景 | 处理策略 |
|---------|---------|
| QR Code 扫描失败 | 提示用户重新扫描，显示手动输入会话码的备选方案 |
| 连接超时（30秒） | 显示超时错误，提供重试按钮 |
| LAN 连接失败 | 自动回退到 Relay 模式，无需用户干预 |
| Relay Server 不可达 | 提示用户检查网络连接，建议使用热点模式 |
| 会话令牌过期 | 提示用户重新生成 QR Code |

### 传输错误

| 错误场景 | 处理策略 |
|---------|---------|
| 传输中断 | 保留已传输的分块，提供重试按钮，从断点续传 |
| 文件写入失败（磁盘满） | 通知用户磁盘空间不足，暂停传输 |
| 校验和不匹配 | 自动重传该分块，最多重试 3 次 |
| JSON 反序列化失败 | 拒绝该传输项，通知发送方重新发送 |

### 清理错误

| 错误场景 | 处理策略 |
|---------|---------|
| 文件被其他进程锁定 | 注册系统启动时删除任务（Windows: MoveFileEx） |
| 清理过程中断电 | 下次启动时检测残留文件并清理 |
| 权限不足 | 提示用户手动删除残留目录 |

## Testing Strategy

### 测试框架

- 单元测试：Go 标准库 `testing` 包
- 属性测试：使用 [`rapid`](https://github.com/flyingmutant/rapid) 库（Go 的 property-based testing 库）
- HTTP/WebSocket 测试：`net/http/httptest` 包

### 单元测试

单元测试覆盖具体示例和边界情况：

- QR Code 生成和解析的具体示例
- 连接超时的边界情况
- 空文件传输
- 文本传输的特殊字符处理（Unicode、emoji）
- 清理引擎的文件锁定处理
- 安装模式选择逻辑
- Relay Server 会话注册和过期清理

### 属性测试

每个 Correctness Property 对应一个属性测试，最少运行 100 次迭代。使用 `rapid` 库：

- **Property 1**: 生成随机 SessionInfo，验证 QR Code 数据包含所有必需字段
- **Property 2**: 生成随机网络状态（同 LAN / 不同 LAN），验证路由决策正确
- **Property 3**: 生成随机会话创建序列，验证每个设备最多一个活跃会话
- **Property 4**: 生成随机 TransferItem 集合，验证传输后内容一致
- **Property 5**: 生成随机会话和传输项，验证双向传输均可成功
- **Property 6**: 生成随机文件集合，执行清理后验证零残留
- **Property 7**: 生成随机文件操作，验证所有路径在隔离目录内
- **Property 8**: 生成随机会话对，验证存储目录不重叠
- **Property 9**: 生成随机大文件数据，分块后重组验证校验和一致
- **Property 10**: 生成随机 TransferItem 元数据，序列化→反序列化验证等价
- **Property 11**: 生成随机无效 JSON，验证 schema 验证器拒绝
- **Property 12**: 生成随机连接配置，验证协议为 TLS

每个属性测试标注格式：`// Feature: x-mover, Property N: <property_text>`
