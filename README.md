# probed

English · **[Русский](README.ru.md)**

**probed** is a single static Go binary for Linux server benchmarking (VPS & bare metal) and **dual-stack IP Region (IPv4 + IPv6)** inspection — no `fio`, `sysbench`, `jq`, `curl`, or `speedtest-cli` packages required.

Website: **[probed.noyevy.com](https://probed.noyevy.com)**

```sh
curl -sL probed.noyevy.com | sh          # quick server benchmark + basic IP (~30s)
curl -sL ip.probed.noyevy.com | sh       # full dual-stack IP Region + reputation (~8s)
curl -sL full.probed.noyevy.com | sh     # deep server benchmark + full IP Region (~3–5m)
curl -sL long.probed.noyevy.com | sh     # full + 2h CPU/smokeping monitoring
```

`region.probed.noyevy.com` is an alias for `ip.probed.noyevy.com`; `wget -qO-` works identically.

The loader downloads the release binary for your platform (`linux`/`darwin`, `amd64`/`arm64`), verifies it against `SHA256SUMS`, runs it from a temporary directory, and cleans up on exit. Extra flags are forwarded directly:

```sh
# Check IP Region through a SOCKS5 or HTTP proxy (credentials are stripped from all reports)
curl -sL ip.probed.noyevy.com | sh -s -- --proxy socks5://127.0.0.1:1080

# IPv4-only or IPv6-only, without masking the IP address
curl -sL ip.probed.noyevy.com | sh -s -- -4 --show-ip

# Run only network + IP checks and export JSON & Markdown reports
curl -sL probed.noyevy.com | sh -s -- --only net,ip --json result.json --md report.md

# Monitor for 30 minutes instead of 2 hours
curl -sL long.probed.noyevy.com | sh -s -- --duration 30m

# Install the binary to /usr/local/bin (or ~/.local/bin)
curl -sL probed.noyevy.com | sh -s -- --install

# Pin a specific release version
PROBED_VERSION=v1.1.6 sh -c 'curl -sL probed.noyevy.com | sh'
```

## Example output

![probed server benchmark and dual-stack IP Region](docs/preview.png)

## What gets measured

| Section | `--quick` | `--ip` / `--region` | `--full` |
|---|---|---|---|
| **system** | CPU model, cores/threads, clocks, RAM/swap, virtualization (KVM, LXC, OpenVZ, Xen, VMware, bare metal), kernel, OS, TCP CC + qdisc, IPv4/IPv6 | same | same |
| **cpu** | deterministic pure-Go kernels (`sha256`, `AES-GCM`, prime sieve) on 1 and N threads, **`steal%`** from `/proc/stat`, per-core clocks, bare-metal SMT-aware scaling | — | + 75s sustained load (detects post-burst throttling) |
| **mem** | STREAM-style read/write/copy bandwidth (1..N pinned threads), L1/L2/L3/RAM latency, RAM oversell check (25% RAM touch, balloon/KSM) | — | 1 GiB buffer, loaded latency (0–100%), random 64B MLP 1/4/16, NUMA matrix, 75% RAM oversell check |
| **disk** | 1 GiB file, `io_uring` QD16/QD8 (auto fallback to sync threads), `O_DIRECT` (fallback `O_DSYNC`), seq 1M, 4K rand QD1/QD16 (IOPS, p50/p95/p99) | — | file larger than RAM, burst → sustained write curve (cache cliff) |
| **net** | TCP RTT/jitter/loss to 18 mirrors, download/upload (adaptive chunks for 100M–10G) and **bufferbloat** under load | — | all reachable mirrors in both directions, more streams |
| **ip & region** | 8 GeoIP databases, key platforms/AI/CDN, 12 DNSBLs, Kinetio DTIH | **Full dual-stack IPv4 + IPv6**: 11 GeoIP DBs, 16 platforms, 12 AI APIs, 6 availability checks, 3 CDN PoPs, 24 DNSBLs, DTIH, Attention findings & `Coverage` | same + all services |
| **dpi** | auto for RU IPs (or `--dpi`): SNI filtering, 16 KB TCP freeze, MTProto | auto for RU IPs (or `--dpi`) | same, more targets |
| **long** | — | — | with `--long` / `--duration`: CPU/steal samples every 30s + 1 Hz TCP smokeping with spikes and packet loss |

The disk test file is always removed — on normal exit, error, or `Ctrl-C`/`SIGTERM`. A first `Ctrl-C` stops the current phase and prints the results collected so far.

### Services checked by IP Region

- **GeoIP (11 databases)**: `ipinfo.io`, `ip-api.com`, `ipwho.is`, `ipquery.io`, `MaxMind (ifconfig.co)`, `Cloudflare`, `ip2location.io`, `geojs.io`, `country.is`, `RIPE RDAP`, `ipapi.is`
- **Platforms (16)**: Google, YouTube, ChatGPT, Claude, Netflix (`fast.com` + licensed title check), Spotify, Reddit, Twitch, Disney+, TikTok, Apple, Steam, Microsoft, Ookla, JetBrains, PlayStation
- **AI services & APIs (12)**: Gemini, OpenAI API, Anthropic API, Grok API, DeepSeek API, Qwen Intl, Qwen CN, Kimi Intl, Kimi CN, GLM Intl, MiniMax Intl, SiliconFlow
- **Availability (6)**: Google Search (`/sorry/` captcha), YouTube Premium, Spotify Signup, Disney+ Access, Reddit Guest, Instagram
- **CDN / Edge PoP (3)**: Cloudflare PoP (IATA), YouTube CDN (GGC edge + IATA), Netflix CDN (OCA edge + IATA)

When checks time out en masse, `probed` refuses to report a fake `100/100`: it tracks response ratio (`Coverage`), outputs `?` (`N/A`) when data is insufficient, and caps the IP grade at `C` on partial coverage.

## Flags

```
--quick | -q                  quick server benchmark + basic IP (default)
--ip | --region | -i          full dual-stack IP Region + IP reputation
--full | -f                   deep server benchmark + full IP Region
--long | -l                   full + monitoring (default 2h)
--duration 30m                duration for --long (implies --long)
--only cpu,mem,disk,net,ip    run only selected sections
-4, --ipv4                    check IPv4 only in IP Region
-6, --ipv6                    check IPv6 only in IP Region
-p, --proxy URL               proxy for IP Region (http://, https://, socks5://)
--json [FILE|-]               JSON report (schema_version 2)
--md [FILE|-]                 Markdown report
--plain                       plain text without boxes/colors (auto when piped)
--color auto|always|never     color control (respects NO_COLOR=1)
--theme auto|dark|light       color theme (or PROBED_THEME)
--render FILE                 re-render a saved JSON report
--dir PATH                    directory for the disk test (non-tmpfs)
--mem-max-pct N               RAM oversell touch cap in % of free RAM (default 25/75; 0 = skip)
--dpi / --no-dpi              force enable / disable DPI checks
--show-ip / --hide-ip         show full IP or mask to /24 and /48 (default)
-v, --verbose                 detailed grade breakdown and per-core clocks
--version                     print version
```

## Building from source

Requires Go 1.24+, `CGO_ENABLED=0`.

```sh
make build        # build ./probed for the current OS
make test vet     # run unit tests and cross-platform go vet
make sums         # build dist/probed-{linux,darwin}-{amd64,arm64} + dist/SHA256SUMS
make site         # generate site/{run,ip,region,full,long}.sh from run.sh
```

Pushing a `v*` tag (e.g. `git tag v1.1.6 && git push --tags`) triggers GitHub Actions to build static Linux and macOS (`amd64`/`arm64`) binaries, generate `SHA256SUMS`, and publish a GitHub Release.

## Subdomain deployment (Nginx)

An example Nginx config serving shell loaders to CLI clients (`curl`/`wget`) and `site/index.html` to browsers is in [`deploy/nginx.conf`](deploy/nginx.conf):

```sh
sudo mkdir -p /var/www/probed
sudo cp site/* /var/www/probed/
sudo cp deploy/nginx.conf /etc/nginx/sites-available/probed.noyevy.com.conf
sudo ln -s /etc/nginx/sites-available/probed.noyevy.com.conf /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

## Credits & License

Built on ideas and open-source work from [PalMeany/tested-cli](https://github.com/PalMeany/tested-cli), [vernette/ipregion](https://github.com/vernette/ipregion), and [Davoyan/ipregion](https://github.com/Davoyan/ipregion) (`ipregion.xyz`).

Licensed under the [MIT License](LICENSE).
