# 历史

本仓库由两个独立仓库合并而来，合并前后的对应关系记录在此，
便于从旧提交号回溯代码。

## 合并时间

2026-11-30

## 合并前状态

### Standalone（原 `D:\JOB1\Agent-SIP`）

```
最后提交:  25dcd75  chore: 版本号 1.1.1 → 2.0.0（统一到 2.x 版本线）
提交数:    8
分支:      main
无远程仓库
```

完整历史摘要（旧仓库 `git log --oneline`）：

```
25dcd75  chore: 版本号 1.1.1 → 2.0.0
d0e26ba  chore(1.1.1): 版本号 1.1.0 → 1.1.1
9c911db  feat(1.1.1): 接入 DeepSeek 语音工具 API
62232fd  chore(1.1.0): 版本号 1.0.0 → 1.1.0
8020303  feat(1.1.0): 自研 SIP 协议栈 + 内置 SIP 终端
3a1d72a  chore(1.0.0): .gitattributes 统一 LF
9689283  refactor(1.0.0): 继续清除传真与 Asterisk 残留
85b0b44  feat(1.0.0): 从 SIPVoice 2.1.12 分叉为 Agent-SIP
```

### Extended（原 `D:\JOB1\AI_OF_SIP`，更早叫 SIPVoice）

```
最后提交:  b008dfb  chore: 版本号 2.1.13 → 2.2.0（统一到 2.x 版本线）
提交数:    30
分支:      main
远程:      https://github.com/wuri114514/sipvoice.git
           https://gitee.com/wuri114514/sipvoice.git
```

完整历史（30 个提交）保留在旧远程仓库
`wuri114514/sipvoice` 上，未随本次合并迁移。

## 为什么合并

两个项目长期共享 AI 层代码（adapters / config / session / pipeline），
分仓维护导致：

- 改一个 AI 后端要手动同步两次
- 版本号各自演进，用户难以判断哪一代
- 发布产物分散在两个 Release

合并后：

- 一次 commit 可同时影响两边
- CI 按路径触发，互不干扰
- 同一个 Release 挂两个产品的产物

## 合并后的约定

- 共享代码用**复制 + CI 一致性检查**（`tools/sync-shared.sh`）
- 版本号规则见 `VERSIONING.md`
- 旧远程仓库 `sipvoice` 保留只读，不再更新

## 回溯旧代码

```bash
# 查合并前的 Standalone 历史
git log --all --oneline -- Standalone/ | head

# 查某个旧提交里 Standalone 的内容
git show <旧提交号>:Standalone/cmd/voicebridge/main.go
```

旧提交号的完整对象仍在仓库里（合并时未做 squash），
可以直接 `git show` 出来。
