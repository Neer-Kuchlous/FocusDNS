#!/bin/sh
# Run with sudo from a trusted checkout on macOS with automatic Wi-Fi DNS.
set -eu
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ]
dir='/Library/Application Support/FocusDNS'
plist=/Library/LaunchDaemons/local.focusdns.plist
job=system/local.focusdns
[ -f focusdns ] && [ -f local.focusdns.plist ] || exit 1
plutil -lint local.focusdns.plist
dns=$(networksetup -getdnsservers Wi-Fi)
update=no
if [ -f "$dir/focusdns" ] && [ -f "$plist" ]; then
  [ "$dns" = 127.0.0.1 ] || exit 1
  update=yes
else
  [ ! -e "$dir" ] && [ ! -L "$dir" ] && [ ! -e "$plist" ] && [ ! -L "$plist" ] || exit 1
  case "$dns" in *"aren't any DNS Servers"*) ;; *) echo "Expected automatic Wi-Fi DNS"; exit 1;; esac
  mkdir -m 755 "$dir"
fi
tmp=$(mktemp -d /private/tmp/focusdns.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
if [ "$update" = yes ]; then
  cp "$dir/focusdns" "$tmp/old"
  cp "$plist" "$tmp/old.plist"
  launchctl bootout "$job" || exit 1
fi
rollback(){
  trap - EXIT
  set +e
  echo 'Installation failed. Restoring DNS.'
  launchctl print "$job" | grep -E "state =|last exit code" || true
  networksetup -setdnsservers Wi-Fi Empty
  launchctl bootout "$job" 2>/dev/null
  if [ "$update" = yes ]; then
    install -o root -g wheel -m 755 "$tmp/old" "$dir/focusdns" &&
    install -o root -g wheel -m 644 "$tmp/old.plist" "$plist" &&
    launchctl bootstrap system "$plist" && sleep 2 &&
    healthy && networksetup -setdnsservers Wi-Fi 127.0.0.1
  else
    rm -f "$plist" "$dir/focusdns"
    rmdir "$dir"
  fi
  rm -rf "$tmp"
  exit 1
}
healthy(){
  launchctl print "$job" | grep -q 'state = running' &&
  dig +tries=1 +time=6 @127.0.0.1 example.com A | grep -q 'status: NOERROR' &&
  dig +tcp +tries=1 +time=6 @127.0.0.1 example.org AAAA | grep -q 'status: NOERROR'
}
trap rollback EXIT
install -o root -g wheel -m 755 focusdns "$dir/focusdns"
install -o root -g wheel -m 644 local.focusdns.plist "$plist"
launchctl bootstrap system "$plist"
sleep 2
healthy
networksetup -setdnsservers Wi-Fi 127.0.0.1
dscacheutil -flushcache
killall -HUP mDNSResponder
sleep 3
launchctl kickstart -k "$job"
sleep 2
healthy
[ "$(networksetup -getdnsservers Wi-Fi)" = 127.0.0.1 ]
dscacheutil -q host -a name example.com | grep -q 'ip_address:'
trap - EXIT
rm -rf "$tmp"
echo 'FocusDNS is running on Wi-Fi.'
