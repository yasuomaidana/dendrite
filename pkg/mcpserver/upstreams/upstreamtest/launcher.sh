#!/bin/sh
# A small MCP server that is started in place of bunx and npx. It is as hard to stop as a server can be: it ignores the
# signals a program can ignore, stays after its stdin is closed, and has a child of its own. A polite one leaves, with
# its child, when its stdin is closed, as @playwright/mcp does.
# It finds its files next to itself, because the server does not get every variable of the test.
dir=${0%/*}
trap '' HUP INT TERM
# Only the names: a failed test prints them, and a value can be a real key of the person who runs it.
awk 'BEGIN { for (name in ENVIRON) print name }' </dev/null >"$dir/env"
sleep 300 &
child=$!
echo "$$ $child" >"$dir/pids"
while [ -e "$dir/wait" ]; do sleep 0.05; done
while read -r line; do
  id=${line#*\"id\":}
  id=${id%%,*}
  case $line in
  *'"method":"initialize"'*) result='{"protocolVersion":"2024-11-05","serverInfo":{"name":"stand-in","version":"1"},"capabilities":{"tools":{}}}' ;;
  *'"method":"tools/list"'*) result='{"tools":[{"name":"browser_navigate","description":"Open a page","inputSchema":{"type":"object"}}]}' ;;
  *'"method":"tools/call"'*) result='{"content":[{"type":"text","text":"opened with '"${0##*/} $*"'"}]}' ;;
  *'"method":"ping"'*) result='{}' ;;
  *) continue ;;
  esac
  echo '{"jsonrpc":"2.0","id":'"$id"',"result":'"$result"'}'
done
if [ -e "$dir/polite" ]; then
  kill -KILL "$child"
  exit
fi
exec sleep 300
