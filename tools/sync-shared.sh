#!/bin/bash
# 对比两个仓库的共享模块差异（只读，不改动任何文件）
#
# 用法：
#   ./sync-shared.sh          # 显示差异摘要
#   ./sync-shared.sh -v       # 显示完整 diff
#
# 共享模块（两边都该有）：
#   internal/adapters/     AI 适配器
#   internal/config/       配置与密钥
#   internal/session/      会话系统
#   internal/pipeline/     回合编排

set -u
cd "$(dirname "$0")/.." || exit 1

A=Standalone
B=Extended
VERBOSE=0
[ "${1:-}" = "-v" ] && VERBOSE=1

SHARED="internal/adapters internal/config internal/session internal/pipeline"

red()  { printf '\033[31m%s\033[0m\n' "$*"; }
grn()  { printf '\033[32m%s\033[0m\n' "$*"; }
ylw()  { printf '\033[33m%s\033[0m\n' "$*"; }

TOTAL_DIFF=0

for mod in $SHARED; do
  echo "══════════════════════════════════════════════════"
  echo "  $mod"
  echo "══════════════════════════════════════════════════"

  if [ ! -d "$A/$mod" ] || [ ! -d "$B/$mod" ]; then
    ylw "  两边并非都有这个模块，跳过"
    echo
    continue
  fi

  # 只比 .go 文件
  diff -rq --include='*.go' "$A/$mod" "$B/$mod" 2>/dev/null > /tmp/sync-diff.txt
  n=$(wc -l < /tmp/sync-diff.txt | tr -d ' ')

  if [ "$n" = "0" ]; then
    grn "  ✅ 一致"
  else
    TOTAL_DIFF=$((TOTAL_DIFF + n))
    red "  ⚠️  $n 处差异"
    while IFS= read -r line; do
      case "$line" in
        "Files "*)
          f1=$(echo "$line" | sed 's/^Files \(.*\) and \(.*\) differ$/\1/')
          echo "     差异: ${f1#$A/}"
          ;;
        "Only in "*)
          echo "     仅一边: $(echo "$line" | sed "s|Only in $A/$mod|  仅在 Standalone|; s|Only in $B/$mod|  仅在 Extended|")"
          ;;
      esac
    done < /tmp/sync-diff.txt

    if [ "$VERBOSE" = "1" ]; then
      echo
      while IFS= read -r line; do
        case "$line" in
          "Files "*)
            f1=$(echo "$line" | sed 's/^Files \(.*\) and \(.*\) differ$/\1/')
            f2=$(echo "$line" | sed 's/^Files \(.*\) and \(.*\) differ$/\2/')
            echo "  --- diff ${f1#$A/} ---"
            diff -u "$f1" "$f2" | sed 's/^/  /' | head -60
            echo
            ;;
        esac
      done < /tmp/sync-diff.txt
    fi
  fi
  echo
done

echo "══════════════════════════════════════════════════"
if [ "$TOTAL_DIFF" = "0" ]; then
  grn "  共享模块完全一致"
else
  red "  共 $TOTAL_DIFF 处差异，需要人工核对"
  echo
  echo "  注意：差异不一定是问题。两条路线本来就允许各自演进，"
  echo "        但 AI 适配器这类逻辑应该保持一致。"
  echo "  加 -v 查看具体改动。"
fi
