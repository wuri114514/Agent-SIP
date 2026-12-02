# 发布流程

两条路线（Standalone / Extended）在同一个仓库里，**共用一次发布**。

## 版本号

四段式 `x.y.z.*`，规则见仓库根目录的 [VERSIONING.md](../VERSIONING.md)。

- `x` 大版本，两条路线共享进度
- `y` 功能更新
- `z` bug 修复
- `*` 能力边界标识（`.sa<n>` / `.ext<n>`）

当前：

```
Standalone  cmd/voicebridge/main.go  →  var version = "2.0.0"
Extended    cmd/voicebridge/main.go  →  var version = "2.2.0"
```

## 发一个新版本

### 1. 改版本号

两个文件都要改（如果这次两边都有改动）：

```
Standalone/cmd/voicebridge/main.go
Extended/cmd/voicebridge/main.go
```

### 2. 更新变更记录

```
Standalone/CHANGELOG.md    或    Extended/CHANGELOG.md
```

### 3. 本地验证

```bash
cd Standalone && gofmt -l cmd internal && go vet ./... && go test ./...
cd ../Extended && gofmt -l cmd internal && go vet ./... && go test ./...
cd .. && ./tools/sync-shared.sh
```

`sync-shared.sh` 会列出两边 AI 层（adapters / config / session / pipeline）
的差异。有差异不一定是错，但要人工确认是不是漏同步。

### 4. 提交并打 tag

```bash
git add -A
git commit -m "feat(2.1.0): ..."

# 两边一起发
git tag -a v2.1.0 -m "Agent-SIP 2.1.0"

# 或者只发一条路线
git tag -a v2.1.0-sa   -m "Standalone 2.1.0"
git tag -a v2.3.0-ext  -m "Extended 2.3.0"

git push origin main --tags
git push gitee main --tags
```

### 5. 等 CI

GitHub Actions 会自动：

1. `changes` —— 判断这次改了什么（tag 推送时两条路线都构建）
2. `lint-standalone` / `lint-extended` —— gofmt / vet / test
3. `build-standalone` —— linux-amd64、linux-arm64、windows
4. `build-extended` —— linux-amd64、linux-arm64（打成 tar.gz）
5. `shared-consistency` —— 提示共享模块差异
6. `release` —— 把产物挂到 Release

看进度：https://github.com/wuri114514/agentsip/actions

### 6. 检查 Release

```
https://github.com/wuri114514/agentsip/releases/tag/v<版本>
```

应该有这些文件：

```
agentsip-standalone-<版本>-linux-amd64
agentsip-standalone-<版本>-linux-arm64
agentsip-standalone-<版本>-windows-amd64.exe
agentsip-extended-<版本>-linux-amd64.tar.gz
agentsip-extended-<版本>-linux-arm64.tar.gz
SHA256SUMS.txt
```

## Gitee 镜像

Gitee 用来给国内用户提供更快的下载。代码自动同步，**CI 需要手动配置**。

### 首次启用 Gitee Go

1. 登录 Gitee，打开 `https://gitee.com/wuri114514/agentsip`
2. 左侧菜单 **「流水线」**
3. 点 **「新建流水线」**
4. 选 **「YAML 编排」**
5. 把仓库里 `.workflow/agentsip-build.yml` 的内容整个粘进去
6. 保存并启用

配置好后，每次推送到 Gitee 的 `main` 分支都会触发构建，
产物在流水线的「制品」里下载。

### Gitee 与 GitHub 的差别

| | GitHub Actions | Gitee Go |
|---|---|---|
| 触发方式 | 按路径（paths-filter） | 全量（两边都构建） |
| 产物发布 | 自动挂到 Release | 手动从制品库下载 |
| Go 版本 | `actions/setup-go` | 步骤输入 `golangVersion` |
| 插件/动作 | `uses: xxx/yyy@v4` | `step: golangbuild@1` |
| 配置文件 | `.github/workflows/build.yml` | `.workflow/agentsip-build.yml` |

**Gitee Go 的插件名容易写错**：Golang 编译环境是 `golangbuild@1`
（不是 `build@go`、也不是 `build@golang`）。写错会报「插件类型不存在」。
完整的插件清单见 [Gitee Go 帮助](https://help.gitee.com/enterprise/code-manage/gitee-go)。

**Gitee 不做自动 Release**，因为它的 Release API 与 GitHub 不同，
需要另外写脚本。需要发布时手动上传：

```bash
# 从 Gitee 流水线制品里下载后
curl -X POST "https://gitee.com/api/v5/repos/wuri114514/agentsip/releases" \
  -d "access_token=<你的token>" \
  -d "tag_name=v2.1.0" \
  -d "name=Agent-SIP 2.1.0" \
  -d "body=..."

# 再逐个上传附件
curl -X POST "https://gitee.com/api/v5/repos/wuri114514/agentsip/releases/<id>/attach_files" \
  -d "access_token=<你的token>" \
  -F "file=@agentsip-standalone-2.1.0-linux-amd64"
```

## 归档到本地

除了 GitHub/Gitee，每次发版也在本地存一份：

```
D:\JOB1\版本管理\
├── Agent-SIP-Standalone\   Agent-SIP-Standalone-v<版本>-<注释>.zip
└── Agent-SIP-Extended\     Agent-SIP-Extended-<版本>-<注释>.zip
```

## 常见问题

**CI 全绿但没有 Release**

检查 tag 是不是 `v` 开头。工作流的 release job 只在
`startsWith(github.ref, 'refs/tags/v')` 时触发。

**tag 推送后所有构建都被跳过**

这是 2.0.0 第一次发布时踩过的坑：`paths-filter` 在 tag 推送时
没有 base commit，会把所有 filter 判成 false。
已在 2026-11-30 修复——tag 推送时跳过 paths-filter，两条路线都构建。

**Gitee 构建失败但 GitHub 通过**

多半是 Go 版本或网络问题。Gitee Go 的默认镜像源在国内，
拉取依赖不一定和 GitHub 一致。检查流水线日志里的 `go version`。

**两边产物版本号不一致**

正常。`x` 段对齐（都是 2.x），`y` 段各自推进。
用户看到 `agentsip-standalone-2.0.0` 和 `agentsip-extended-2.2.0`
不需要惊讶——后者功能更多。
