# Implementation Plan: X Mover（万能互传）

## Overview

使用 Go 语言实现跨平台文件传输工具，包含客户端（xmover）和中继服务器（xmover-relay）。客户端内嵌 Web UI，手机通过浏览器访问。采用增量开发方式，从核心数据模型开始，逐步构建传输引擎、会话管理、网络层、清理引擎和 Web UI。

## Tasks

- [x] 1. 项目初始化和核心数据模型
  - [x] 1.1 初始化 Go module，创建项目目录结构（cmd/xmover, cmd/relay, internal/session, internal/transfer, internal/network, internal/cleanup, web/）
    - 创建 go.mod，引入 gorilla/websocket, rapid 等依赖
    - _Requirements: 5.1, 5.2_
  - [x] 1.2 实现核心数据模型和 JSON 序列化
    - 定义 TransferItem, TransferMetadata, ChunkMessage, ChunkAck, QRCodeData, Session 等结构体
    - 实现 JSON 序列化/反序列化方法
    - 实现 JSON schema 验证函数（ValidateTransferMetadata）
    - _Requirements: 8.1, 8.2, 8.3_
  - [ ]* 1.3 写属性测试：传输元数据序列化往返
    - **Property 10: 传输元数据序列化往返**
    - **Validates: Requirements 8.1, 8.2**
  - [ ]* 1.4 写属性测试：JSON Schema 验证
    - **Property 11: JSON Schema 验证**
    - **Validates: Requirements 8.3**

- [x] 2. Session Manager 实现
  - [x] 2.1 实现 SessionManager（CreateSession, JoinSession, GetActiveSession, CloseSession）
    - 实现会话唯一性约束：新建会话自动关闭旧会话
    - 实现 QR Code 数据生成（编码 session token + relay URL + LAN address）
    - _Requirements: 1.1, 1.7, 1.8_
  - [ ]* 2.2 写属性测试：QR Code 数据完整性
    - **Property 1: QR Code 数据完整性**
    - **Validates: Requirements 1.1**
  - [ ]* 2.3 写属性测试：会话唯一性不变量
    - **Property 3: 会话唯一性不变量**
    - **Validates: Requirements 1.7, 1.8**

- [x] 3. Network Layer 实现
  - [x] 3.1 实现 NetworkLayer（DiscoverLAN, Connect, DetectNetworkType）
    - 使用 mDNS 实现局域网设备发现
    - 实现连接路由逻辑：优先 LAN 直连，回退到 Relay
    - _Requirements: 1.2, 1.5, 1.6, 6.1, 6.2, 6.4_
  - [ ]* 3.2 写属性测试：连接路由正确性
    - **Property 2: 连接路由正确性**
    - **Validates: Requirements 1.5, 1.6, 6.1, 6.2**
  - [x] 3.3 实现 TLS 加密连接
    - 确保所有 WebSocket 连接使用 wss://
    - _Requirements: 6.3_
  - [ ]* 3.4 写属性测试：TLS 加密不变量
    - **Property 12: TLS 加密不变量**
    - **Validates: Requirements 6.3**

- [x] 4. Checkpoint - 确保所有测试通过
  - 运行所有测试，确认核心模型、会话管理和网络层正常工作
  - 如有问题请咨询用户

- [x] 5. Transfer Engine 实现
  - [x] 5.1 实现 TransferEngine 核心（Send, Receive）
    - 实现文件、图片、文本三种类型的传输
    - 实现双向传输支持
    - _Requirements: 2.1, 2.2, 2.6_
  - [x] 5.2 实现分块传输和断点续传
    - 大文件（>100MB）自动分块，每块 1MB
    - 实现 chunk/chunk_ack 协议
    - 实现断点续传（记录已完成的 chunk index）
    - _Requirements: 7.4, 2.5_
  - [ ]* 5.3 写属性测试：分块传输正确性
    - **Property 9: 分块传输正确性**
    - **Validates: Requirements 7.4**
  - [ ]* 5.4 写属性测试：传输项完整交付
    - **Property 4: 传输项完整交付**
    - **Validates: Requirements 2.1, 2.2, 2.4**
  - [ ]* 5.5 写属性测试：双向传输对称性
    - **Property 5: 双向传输对称性**
    - **Validates: Requirements 2.6**

- [x] 6. Cleanup Engine 实现
  - [x] 6.1 实现 CleanupEngine（RegisterExitHook, PerformCleanup, ScheduleDeferredDeletion, EnsurePathInBaseDir）
    - 实现一次性模式的隔离目录管理
    - 实现退出钩子（OS signal handler）
    - 实现 Windows MoveFileEx 延迟删除
    - _Requirements: 3.2, 3.3, 3.4, 3.5_
  - [ ]* 6.2 写属性测试：清理完整性
    - **Property 6: 清理完整性**
    - **Validates: Requirements 3.2, 3.3**
  - [ ]* 6.3 写属性测试：一次性模式路径隔离
    - **Property 7: 一次性模式路径隔离**
    - **Validates: Requirements 3.4**

- [x] 7. 安装模式和会话隔离
  - [x] 7.1 实现安装模式选择逻辑（Disposable_Mode / Permanent_Mode）
    - 一次性模式：安装到临时目录，注册退出钩子
    - 永久模式：安装到标准目录，创建快捷方式
    - _Requirements: 4.1, 4.2, 4.3_
  - [x] 7.2 实现永久模式会话隔离
    - 每个会话使用独立的存储目录
    - 会话结束时清理会话临时数据，保留应用安装
    - _Requirements: 4.4, 4.5_
  - [ ]* 7.3 写属性测试：永久模式会话隔离
    - **Property 8: 永久模式会话隔离**
    - **Validates: Requirements 4.4, 4.5**

- [x] 8. Checkpoint - 确保所有测试通过
  - 运行所有测试，确认传输引擎、清理引擎和安装模式正常工作
  - 如有问题请咨询用户

- [x] 9. Relay Server 实现
  - [x] 9.1 实现 xmover-relay 服务（RegisterSession, HandleConnection, BridgeConnections, CleanExpiredSessions）
    - WebSocket 中继转发
    - 会话过期自动清理
    - _Requirements: 1.2, 1.6, 6.2_
  - [ ]* 9.2 写单元测试：Relay Server 会话管理和连接桥接
    - 测试会话注册、连接配对、数据转发、过期清理
    - _Requirements: 1.2, 6.2_

- [x] 10. Web UI 实现
  - [x] 10.1 实现内嵌 Web UI（HTML/CSS/JS）
    - QR Code 显示（使用 qrcode.js）
    - QR Code 扫描（使用 jsQR）
    - 文件选择和拖拽上传
    - 文本粘贴发送
    - 传输进度显示
    - 安装模式选择界面
    - _Requirements: 1.1, 1.3, 2.1, 2.3, 4.1_
  - [x] 10.2 实现 Web UI 与 Go 后端的 WebSocket 通信
    - 实时状态更新（连接状态、传输进度）
    - 文件上传/下载 API
    - _Requirements: 2.3, 2.4_

- [x] 11. CLI 入口和集成
  - [x] 11.1 实现 cmd/xmover 主入口
    - 命令行参数解析（--mode, --port, --relay-url）
    - 启动本地 HTTP 服务，提供 Web UI
    - 自动打开浏览器
    - _Requirements: 4.1, 5.1_
  - [x] 11.2 实现 cmd/relay 主入口
    - 启动 Relay Server
    - 配置 TLS 证书
    - _Requirements: 6.2, 6.3_

- [x] 12. 端到端集成和最终检查
  - [x] 12.1 集成所有组件，确保完整流程可用
    - 扫码配对 → 文件传输 → 清理
    - LAN 模式和 Relay 模式均可工作
    - _Requirements: 1.1-1.8, 2.1-2.6_
  - [ ]* 12.2 写集成测试
    - 测试完整的配对→传输→断开流程
    - 测试 LAN 和 Relay 两种模式
    - _Requirements: 1.2, 2.1, 6.1, 6.2_

- [x] 13. Final Checkpoint - 确保所有测试通过
  - 运行所有单元测试和属性测试
  - 如有问题请咨询用户

## Notes

- 标记 `*` 的任务为可选任务，可跳过以加快 MVP 开发
- 每个任务引用了具体的需求编号，确保可追溯性
- Checkpoint 任务用于增量验证
- 属性测试验证通用正确性属性，单元测试验证具体示例和边界情况
