# Requirements Document

## Introduction

X Mover（万能互传）是一款轻量级跨平台文件传输工具，旨在解决用户在陌生设备（如打印店电脑）上无需登录个人账号即可快速传输文件的问题。工具支持一次性使用模式（用完自毁）和永久安装模式，通过扫码建立设备绑定关系。支持互联网传输和局域网传输两种模式，设备间不要求在同一局域网下，只要能联网即可互传。传输方向为双向，手机可以传给电脑，电脑也可以传给手机。

## Glossary

- **X_Mover**: 跨平台文件传输工具的核心应用程序
- **Sender**: 发起文件传输的设备端，可以是手机或电脑
- **Receiver**: 接收文件的设备端，可以是手机或电脑
- **Relay_Server**: 中继服务器，用于在设备不在同一局域网时转发传输数据
- **Session**: 一次由扫码建立的设备绑定关系，包含传输通道的生命周期
- **Transfer_Item**: 用户传输的内容单元，包括文件、图片或文本
- **QR_Code**: 用于建立设备绑定关系的二维码
- **Disposable_Mode**: 一次性安装模式，程序退出后自动清理所有使用痕迹
- **Permanent_Mode**: 永久安装模式，支持多用户反复使用
- **Local_Network**: 设备间通过同一局域网（Wi-Fi 或热点）建立的通信网络
- **Internet_Relay**: 设备不在同一局域网时，通过互联网中继服务器进行数据传输的模式
- **Cleanup_Engine**: 负责在一次性模式下清理所有传输数据和程序痕迹的子系统

## Requirements

### Requirement 1: 设备配对

**User Story:** 作为用户，我希望通过扫描二维码快速建立两台设备之间的绑定关系，以便开始双向传输文件。

#### Acceptance Criteria

1. WHEN a device starts X_Mover, THE X_Mover SHALL generate a QR_Code containing a session token and connection information
2. WHEN the other device scans the QR_Code, THE X_Mover SHALL establish a Session, prioritizing Local_Network and falling back to Internet_Relay
3. WHEN the Session is established, THE X_Mover SHALL display a connected status on both devices
4. IF the device fails to connect within 30 seconds, THEN THE X_Mover SHALL display a timeout error and prompt the user to retry
5. WHEN both devices are on the same Local_Network, THE X_Mover SHALL use direct Local_Network transfer for optimal speed
6. WHEN devices are not on the same Local_Network, THE X_Mover SHALL route the connection through the Relay_Server via the internet
7. WHEN a new Session is established with a Receiver, THE X_Mover SHALL automatically invalidate any previously active Session on that Receiver
8. THE X_Mover SHALL maintain at most one active Session per Receiver device at any given time

### Requirement 2: 文件传输

**User Story:** 作为用户，我希望能便捷地在已配对的设备之间双向传输文件、图片和文本，以便在任何设备上使用这些内容。

#### Acceptance Criteria

1. WHEN the Sender selects one or more Transfer_Items and confirms send, THE X_Mover SHALL transmit the Transfer_Items to the Receiver over the established Session
2. THE X_Mover SHALL support Transfer_Items of the following types: files (any format), images, and plain text
3. WHILE a transfer is in progress, THE X_Mover SHALL display a progress indicator on both Sender and Receiver
4. WHEN a transfer completes, THE Receiver SHALL save the Transfer_Items to a user-accessible directory and notify the user
5. IF a transfer is interrupted, THEN THE X_Mover SHALL allow the user to retry the transfer for the same Transfer_Items
6. THE X_Mover SHALL support bidirectional transfer, allowing both devices in a Session to act as Sender or Receiver

### Requirement 3: 隐私与自毁

**User Story:** 作为用户，我希望工具不收集任何个人信息，并且在一次性模式下用完后自动清理所有痕迹，以保护我的隐私。

#### Acceptance Criteria

1. THE X_Mover SHALL operate without collecting, storing, or transmitting any user-identifiable information
2. WHEN the user exits X_Mover in Disposable_Mode, THE Cleanup_Engine SHALL delete all transferred files, temporary data, configuration files, and the program itself from the Receiver
3. WHEN the Cleanup_Engine completes cleanup, THE Cleanup_Engine SHALL leave zero residual files or registry entries on the Receiver
4. WHILE operating in Disposable_Mode, THE X_Mover SHALL store all temporary data in a single isolated directory to facilitate complete cleanup
5. IF the Cleanup_Engine encounters a file locked by another process, THEN THE Cleanup_Engine SHALL schedule the file for deletion on next system startup

### Requirement 4: 安装模式

**User Story:** 作为用户，我希望在安装时可以选择一次性安装或永久安装，以适应不同的使用场景。

#### Acceptance Criteria

1. WHEN the user launches the installer, THE X_Mover SHALL prompt the user to choose between Disposable_Mode and Permanent_Mode
2. WHEN the user selects Disposable_Mode, THE X_Mover SHALL install to a temporary directory and register an exit hook for automatic cleanup
3. WHEN the user selects Permanent_Mode, THE X_Mover SHALL install to a standard application directory and create appropriate shortcuts
4. WHILE operating in Permanent_Mode, THE X_Mover SHALL isolate each Session so that one user's transferred files are not accessible to another user
5. WHEN a Permanent_Mode user ends a Session, THE X_Mover SHALL clear all session-specific temporary data while preserving the application installation

### Requirement 5: 跨平台支持

**User Story:** 作为用户，我希望工具能在 Windows、macOS、Linux、iOS 和 Android 上运行，以便在任何设备上使用。

#### Acceptance Criteria

1. THE X_Mover SHALL provide an application for Windows, macOS, and Linux desktop platforms
2. THE X_Mover SHALL provide an application for iOS and Android mobile platforms
3. THE X_Mover SHALL allow any supported platform to act as both Sender and Receiver
4. WHEN installed on any supported platform, THE X_Mover SHALL provide consistent core functionality including pairing, bidirectional transfer, and cleanup
5. THE X_Mover SHALL keep the installation package size under 20MB for desktop platforms and under 10MB for mobile platforms

### Requirement 6: 网络传输

**User Story:** 作为用户，我希望在任何网络条件下都能传输文件，无论设备是否在同一局域网。

#### Acceptance Criteria

1. WHEN both devices are on the same Local_Network, THE X_Mover SHALL perform direct peer-to-peer transfer without routing through the Relay_Server
2. WHEN devices are not on the same Local_Network, THE X_Mover SHALL transfer data through the Relay_Server via the internet
3. WHILE transferring data, THE X_Mover SHALL encrypt all data in transit using TLS
4. THE X_Mover SHALL discover devices on the Local_Network using mDNS or equivalent zero-configuration protocol
5. WHEN no network connection is available, THE X_Mover SHALL guide the user to create a connection via Wi-Fi Direct or mobile hotspot

### Requirement 7: 稳定性与性能

**User Story:** 作为用户，我希望文件传输过程稳定且快速，以便高效完成工作。

#### Acceptance Criteria

1. WHEN transferring over Local_Network, THE X_Mover SHALL achieve a transfer speed of at least 10MB/s for files larger than 1MB
2. WHEN transferring over Internet_Relay, THE X_Mover SHALL achieve a transfer speed limited only by the slower device's internet bandwidth
3. THE X_Mover SHALL maintain a Session connection without unexpected disconnections for at least 30 minutes of idle time
4. WHEN transferring large files (over 100MB), THE X_Mover SHALL use chunked transfer with resume capability
5. IF a network interruption occurs during transfer, THEN THE X_Mover SHALL automatically attempt to reconnect and resume the transfer within 10 seconds
6. THE X_Mover SHALL handle concurrent transfer of up to 10 Transfer_Items without degradation in stability

### Requirement 8: 传输数据序列化

**User Story:** 作为开发者，我希望传输的数据使用统一的序列化格式，以便在不同平台间保持一致性。

#### Acceptance Criteria

1. WHEN transmitting Transfer_Items, THE X_Mover SHALL serialize transfer metadata (file name, type, size) into a JSON envelope
2. WHEN receiving Transfer_Items, THE X_Mover SHALL deserialize the JSON envelope and reconstruct the original metadata
3. THE X_Mover SHALL validate the JSON envelope schema before processing any Transfer_Item
