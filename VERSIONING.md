# 版本迭代规则

Agent-SIP 的两条路线（Standalone / Extended）在**同一个仓库**里演进，
版本号采用四段式：`x.y.z.*`

## 四段含义

| 段 | 含义 | 谁来定 |
|---|---|---|
| `x` | 大版本。重大功能更新或架构重做 | **两条路线共享进度**，升级时一起升 |
| `y` | 中间的功能更新 | 谁先做谁先升，另一边跟进时对齐 |
| `z` | bug 修复的小型更新 | 各自修各自升，不强制对齐 |
| `*` | **能力边界标识** | 标明这一条路线的能力范围 |

### `x` —— 共享进度

大版本号必须对齐。`Standalone 2.x` 与 `Extended 2.x` 属于同一代技术，
差别只在功能覆盖范围。下面这些事件会触发 `x` 升级：

- 架构层面的重做（例如 Standalone 引入 SRTP 与 TLS 传输）
- 数据格式不兼容变更（配置包格式、密钥格式）
- 放弃对旧版本配置的支持

**升级节奏**：两条路线在同一次 Release 里一起升 `x`，
即使某条路线本身没有实质变化也照样进位，因为四段式的 `x`
表达的是"这一代技术"而不是"这条路线改了多少"。

### `y` —— 功能更新

新增一项用户可见的能力。例：

```
Standalone 2.0.x → 2.1.x   加了外呼
Extended   2.2.x → 2.3.x   加了语音信箱
```

两条路线不必同步。但**当功能对两边都有意义时**（例如新增一个 AI 后端），
应尽量在同一次迭代里把两边都做完，让 `y` 数字接近，便于用户理解。

### `z` —— bug 修复

只修问题、不加功能时进位。

```
Standalone 2.1.0.sa1 → 2.1.1.sa1
Extended   2.1.0.ext1 → 2.1.1.ext1
```

`z` 不要求两边对齐。Extended 修了一个传真 bug，Standalone 没这个功能，
就各自独立进位。

### `*` —— 能力边界标识

这一段**不是数字**，用来直观标明这条路线具备哪些能力。
格式：`.sa<n>` / `.ext<n>` / 两者组合。

| 标识 | 含义 |
|---|---|
| `.sa1` | Standalone 基础能力（自研 SIP 栈、来电、对话、DTMF） |
| `.sa2` | 加上加密传输（TLS/SRTP） |
| `.sa3` | 加上内置注册服务器 |
| `.ext1` | Extended 基础能力（Asterisk、传真、话机管理） |
| `.ext2` | 加上…… |

能力标识只在**新增一项跨线能力**时进位，修 bug 不动它。

## 完整示例

```
v2.0.0.sa1    Standalone 首次发布（自研 SIP 栈跑通）
v2.0.0.ext1   Extended 首次发布（Asterisk 架构 + 传真）
v2.1.0.sa1    Standalone 加外呼
v2.1.0.ext1   Extended 加 DeepSeek 后端（功能对齐）
v2.1.1.sa1    Standalone 修一个挂断 bug
v2.2.0.sa2    Standalone 加 TLS/SRTP  ← 能力边界变了
v2.2.0.ext1   Extended 跟着进 2.x（`x` 共享，`y` 不变）
```

## 发布产物命名

```
agentsip-standalone-<版本>-<平台>
agentsip-extended-<版本>-<平台>
```

例：

```
agentsip-standalone-2.0.0.sa1-linux-amd64
agentsip-standalone-2.0.0.sa1-windows-amd64.exe
agentsip-extended-2.2.0.ext1-linux-amd64.tar.gz
```

## Git Tag

两边一起发布时打同一个 tag：

```bash
git tag v2.0.0
```

如果只发布一条路线：

```bash
git tag v2.0.0-sa
git tag v2.0.0-ext
```

## 归档

```
D:\JOB1\版本管理\
├── Agent-SIP-Standalone\   Agent-SIP-Standalone-<版本>-<注释>.zip
└── Agent-SIP-Extended\     Agent-SIP-Extended-<版本>-<注释>.zip
```
