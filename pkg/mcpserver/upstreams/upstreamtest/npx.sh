#!/bin/sh
# A small MCP server that is started in place of npx. It is as hard to stop as a server can be: it ignores the
# signals a program can ignore, stays after its stdin is closed, and has a child of its own. A polite one leaves, with
# its child, when its stdin is closed, as @playwright/mcp does.
trap '' HUP INT TERM
sleep 300 &
child=$!
echo "$$ $child" >"$UPSTREAMTEST_DIR/pids"
while [ -e "$UPSTREAMTEST_DIR/wait" ]; do sleep 0.05; done
while read -r line; do
  id=${line#*\"id\":}
  id=${id%%,*}
  case $line in
  *'"method":"initialize"'*) result='{"protocolVersion":"2024-11-05","serverInfo":{"name":"npx","version":"1"},"capabilities":{"tools":{}}}' ;;
  *'"method":"tools/list"'*) result='{"tools":[{"name":"browser_navigate","description":"Open a page","inputSchema":{"type":"object"}}]}' ;;
  *'"method":"tools/call"'*) result='{"content":[{"type":"text","text":"opened with '"$*"'"}]}' ;;
  *'"method":"ping"'*) result='{}' ;;
  *) continue ;;
  esac
  echo '{"jsonrpc":"2.0","id":'"$id"',"result":'"$result"'}'
done
if [ -e "$UPSTREAMTEST_DIR/polite" ]; then
  kill -KILL "$child"
  exit
fi
exec sleep 300
