#!/bin/sh
# Run in an isolated container with only the release assets mounted.
set -eu
cd /dist
sha256sum -c checksums.txt
for windows in hub_windows_amd64.tar.gz hub_windows_arm64.tar.gz; do
    tar -tzf "$windows" | grep -Fx hub.exe
    tar -tzf "$windows" | grep -Fx LICENSE
done
case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64) arch=arm64 ;;
    *) exit 1 ;;
esac

HOME=$(mktemp -d)
export HOME
export PATH="$HOME/.local/bin:$PATH"
cd "$HOME"
tar -xzf "/dist/hub_linux_$arch.tar.gz"
mkdir -p .local/bin orbit
install -m 755 hub .local/bin/hub
hub version | grep -F "hub $1 ($2)"
hub init
cat > .agentic-hub/config.agentic-hub.dev.json <<EOF
{
  "schemaVersion": 1,
  "projects": { "orbit": { "path": "$HOME/orbit", "description": "A browser game." } }
}
EOF

cd orbit
hub check
test "$(hub where orbit)" = "$PWD"
hub skill install --user --agent all
for dir in .agents .claude; do
    grep -F "\"$HOME/.local/bin/hub\" --home \"$HOME/.agentic-hub\"" "$HOME/$dir/skills/agentic-hub/SKILL.md"
    if grep -i powershell "$HOME/$dir/skills/agentic-hub/SKILL.md"; then exit 1; fi
done

# Two independent processes request the same identity. Both must receive news.
hub park --id shared --session Reviewer --every 100ms --wait 20s > "$HOME/first" &
first=$!
for i in $(seq 1 100); do
    if grep -q '^parked: orbit.shared,' "$HOME/first"; then break; fi
    sleep 0.1
done
grep -F 'parked: orbit.shared,' "$HOME/first"
hub park --id shared --session Reviewer --every 100ms --wait 20s > "$HOME/second" &
second=$!
for i in $(seq 1 100); do
    if grep -q '^parked: ' "$HOME/second"; then break; fi
    sleep 0.1
done
test "$(hub parking | grep -c 'Reviewer .*parked')" = 2
grep -F 'already has an active wait' "$HOME/second"
assigned=$(awk '/^parked: / {sub(/,$/, "", $2); print $2}' "$HOME/second")
test -n "$assigned"
test "$assigned" != orbit.shared
hub chat open --id dev --topic release-check -m "Review the release." > "$HOME/opened"
chat=$(awk '/^opened: / {print $2}' "$HOME/opened")
wait "$first"
wait "$second"
for reader in first second; do
    grep -F "news: $chat (message 1)" "$HOME/$reader"
done
hub ack "$chat" 1 --id shared
hub park --id shared --wait 0s | grep -F 'no news'
hub park --id "$assigned" --wait 0s | grep -F "news: $chat (message 1)"
hub ack "$chat" 1 --id "$assigned"
hub park --id "$assigned" --wait 0s | grep -F 'no news'
hub park --id reviewer --wait 0s | grep -F "news: $chat (message 1)"
hub unpark --all | grep -F 'finishing work'
hub parking | grep -F finishing
hub unpark --all --force | grep -F 'hub session closed'
hub parking | grep -F 'nobody is parked'
hub parking --all | grep -F forced
hub park --id orbit.reviewer --wait 0s | grep -F 'Forced stop'
hub park --id reviewer --wait 0s | grep -F "news: $chat (message 1)"
hub ack "$chat" 1 --id reviewer
hub park --id reviewer --wait 0s | grep -F "no news"
