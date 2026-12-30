#!/bin/sh
set -eu
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
[ "$(id -u)" = 0 ]
plist=/Library/LaunchDaemons/local.focusdns.plist
dir='/Library/Application Support/FocusDNS'
[ -f "$plist" ] && [ -f "$dir/focusdns" ] || exit 1
if [ "$(networksetup -getdnsservers Wi-Fi)" = 127.0.0.1 ]; then
  networksetup -setdnsservers Wi-Fi Empty
fi
if launchctl print system/local.focusdns >/dev/null 2>&1; then
  launchctl bootout system/local.focusdns
fi
rm -f "$plist" "$dir/focusdns"
rmdir "$dir"
dscacheutil -flushcache
killall -HUP mDNSResponder
