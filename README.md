# FocusDNS

A small macOS DNS forwarder for reducing distractions on Wi-Fi. It listens on
127.0.0.1 port 53 over UDP and TCP. Blocked questions receive NXDOMAIN locally.
The program keeps no browsing history and has no dashboard or update service.

## Rules

The public blocklist is compiled into the binary. A line like `example.com`
covers that domain and its subdomains. A line like `example.*` matches the
registrable label using Go's bundled Public Suffix List, including private
suffixes. It covers `www.example.co.uk` and `example.org` but leaves
`anotherexample.org` alone. Unrelated sites using the same label can be blocked.
Use ASCII or punycode. Lines beginning with # are comments.

## Build and install

On an Apple Silicon Mac with automatic Wi-Fi DNS and port 53 free, review the
rules and scripts first. Run these commands in the repository.

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o focusdns .
./focusdns --list
./focusdns --check example.org
sudo ./install.sh
```

Alternatively, download focusdns and SHA256SUMS from a tagged release into
the corresponding checkout. Verify with `shasum -a 256 -c SHA256SUMS`.
The executable is ad hoc signed, without Apple notarization. Building locally
avoids relying on a downloaded executable.

The installer places the executable in /Library/Application Support/FocusDNS
and local.focusdns.plist in /Library/LaunchDaemons. FocusDNS opens the sockets, drops privileges to
nobody and serves requests. launchd restarts it on exit. It tests forwarding before and after changing
Wi-Fi DNS. The install needs internet access. It leaves /etc/hosts unchanged.

Edit blocklist.txt, rebuild and rerun the installer to update. Push a version
tag such as v1.0.1 to publish an arm64 build and checksum via GitHub Actions.
Publishing alone does not change installed copies. A previous release can be
reinstalled with the same procedure.

## Recovery and removal

If name resolution stops, restore automatic Wi-Fi DNS from Terminal immediately.

```sh
sudo networksetup -setdnsservers Wi-Fi Empty
```

Run `sudo ./uninstall.sh` from the checkout to remove the service and files.
It also restores automatic DNS if Wi-Fi still points at 127.0.0.1.

## Scope

The daemon reads dynamic DNS addresses for the primary service via scutil
on demand, refreshing every ten seconds. It uses conventional DNS with no
external fallback. Networks without usable automatically assigned resolvers
can fail. A service outage interrupts lookups until restart or recovery.
Other interfaces, VPNs, split DNS, browser-specific DNS, cached results and
direct IP connections can bypass filtering. DNS cannot distinguish URL paths.
