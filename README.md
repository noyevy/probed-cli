# probed

**probed** — честная утилита проверки VPS и **dual-stack IP Region (IPv4 + IPv6)** в одном статическом Go-бинарнике. Без установки `fio`, `sysbench`, `jq`, `curl` или `speedtest-cli`.

Объединяет в себе:
- **Комплексный бенчмарк VPS** (вдохновлённый [tested-cli](https://github.com/PalMeany/tested-cli)): CPU и оверселл (`steal%`), честный диск `O_DIRECT` (IOPS, p50/p95/p99, write cache cliff), сеть и bufferbloat до 19 зеркал, длительный мониторинг (`--long`).
- **Полноценный IP Region** (вдохновлённый [vernette/ipregion](https://github.com/vernette/ipregion) и [ipregion.xyz](https://github.com/Davoyan/ipregion)): проверка **IPv4 и IPv6** одновременно по 11 базам GeoIP, 16 платформам, 12 AI API, 6 проверкам доступности/капчи, 3 CDN PoP, DNSBL, Kinetio DTIH и DPI — с автоматическим блоком **Attention** для любых расхождений и блокировок.

## Быстрый запуск (без установки)

```sh
curl -sL probed.noyevy.com | sh          # quick: VPS + базовый IP Region (~30 с)
curl -sL ip.probed.noyevy.com | sh       # ip: полный dual-stack IP Region + репутация (~8 с)
curl -sL full.probed.noyevy.com | sh     # full: глубокий тест VPS + полный IP Region (~3–5 мин)
curl -sL long.probed.noyevy.com | sh     # long: full + 2 ч мониторинга CPU/smokeping
```

Также доступен алиас `region.probed.noyevy.com` (= `ip.probed.noyevy.com`).

Аргументы пробрасываются напрямую в бинарник:

```sh
# Проверка IP Region через прокси (SOCKS5 / HTTP / HTTPS)
curl -sL ip.probed.noyevy.com | sh -s -- --proxy socks5://127.0.0.1:1080

# Только IPv4 или только IPv6
curl -sL ip.probed.noyevy.com | sh -s -- -4
curl -sL ip.probed.noyevy.com | sh -s -- -6

# Только сеть и IP + сохранить отчёт в JSON и Markdown
curl -sL probed.noyevy.com | sh -s -- --only net,ip --json result.json --md report.md

# Показать полный IP (по умолчанию маскируется до /24 и /48)
curl -sL ip.probed.noyevy.com | sh -s -- --show-ip

# Установить в /usr/local/bin (или ~/.local/bin)
curl -sL probed.noyevy.com | sh -s -- --install

# Зафиксировать версию релиза
PROBED_VERSION=v1.0.0 sh -c 'curl -sL probed.noyevy.com | sh'
```

## Что проверяется

| Секция | `--quick` | `--ip` / `--region` | `--full` |
|---|---|---|---|
| **system** | CPU, ядра, частоты, RAM/swap, виртуализация, ядро, ОС, TCP CC, IPv4/IPv6 | то же | то же |
| **cpu** | sha256, AES-GCM, prime sieve (1 и N потоков), `steal%`, частоты | — | + 75 с sustained нагрузка, троттлинг |
| **disk** | 256 MiB, `O_DIRECT`, seq 1M, 4K rand QD1/QD16 (IOPS, p50/p95/p99) | — | файл больше RAM, кривая записи burst → sustained |
| **net** | TCP RTT/jitter/loss до 19 зеркал, download/upload + **bufferbloat** | — | все локации в обе стороны, больше потоков |
| **ip & region** | 8 GeoIP баз, ключевые платформы/AI/CDN, 12 DNSBL, Kinetio DTIH | **Полный dual-stack IPv4+IPv6**: 11 GeoIP баз, 16 платформ, 12 AI API, 6 проверок доступности, 3 CDN PoP, 24 DNSBL, DTIH, Attention-сводка | то же + все сервисы |
| **dpi** | авто для RU IP (`--dpi` принудительно) | авто для RU IP (`--dpi` принудительно) | то же, больше целей |
| **long** | — | — | с `--long` / `--duration`: сэмплы CPU/steal каждые 30 с + 1 Hz TCP smokeping |

### Какие сервисы проверяет IP Region

- **GeoIP (11 баз)**: `ipinfo.io`, `ip-api.com`, `ipwho.is`, `ipquery.io`, `MaxMind (ifconfig.co)`, `Cloudflare`, `ip2location.io`, `geojs.io`, `country.is`, `RIPE RDAP`, `ipapi.is`
- **Платформы (16)**: Google, YouTube, ChatGPT, Claude, Netflix (fast.com + проверка licensed title), Spotify, Reddit, Twitch, Disney+, TikTok, Apple, Steam, Microsoft, Ookla, JetBrains, PlayStation
- **AI сервисы и API (12)**: Gemini, OpenAI API, Anthropic API, Grok API, DeepSeek API, Qwen Intl, Qwen CN, Kimi Intl, Kimi CN, GLM Intl, MiniMax Intl, SiliconFlow
- **Доступность (6)**: Google Search (капча `/sorry/`), YouTube Premium, Spotify Signup, Disney+ Access, Reddit Guest, Instagram
- **CDN / Edge PoP (3)**: Cloudflare PoP (IATA), YouTube CDN (GGC edge + IATA), Netflix CDN (OCA edge + IATA)

## Все флаги

```
--quick | -q                  быстрый тест VPS + базовый IP (по умолчанию)
--ip | --region | -i          быстрый полный dual-stack IP Region + чистота IP
--full | -f                   глубокий тест VPS + полный IP Region
--long | -l                   full + мониторинг (по умолчанию 2h)
--duration 30m                длительность --long (implies --long)
--only cpu,disk,net,ip        выбрать конкретные секции
-4, --ipv4                    проверять только IPv4 в секции IP Region
-6, --ipv6                    проверять только IPv6 в секции IP Region
-p, --proxy URL               прокси для IP Region (http://, https://, socks5://)
--json [FILE|-]               отчёт в JSON (schema_version 2)
--md [FILE|-]                 отчёт в Markdown
--plain                       простой текст без рамок/цветов (авто при пайпе)
--color auto|always|never     управление цветами (поддерживает NO_COLOR=1)
--theme auto|dark|light       тема оформления (или PROBED_THEME)
--render FILE                 перерендерить сохранённый JSON-отчёт
--dir PATH                    папка для дискового теста (не tmpfs)
--dpi / --no-dpi              принудительно включить / выключить DPI-проверку
--show-ip / --hide-ip         показывать полный IP или маскировать (/24, /48)
-v, --verbose                 подробная расшифровка оценок и частот по ядрам
--version                     версия утилиты
```

## Сборка из исходников

Требуется Go 1.24+, `CGO_ENABLED=0`.

```sh
make build        # сборка ./probed под текущую ОС
make test vet     # юнит-тесты и кросс-платформенный go vet
make sums         # dist/probed-{linux,darwin}-{amd64,arm64} + dist/SHA256SUMS
make site         # генерация site/{run,ip,region,full,long}.sh из run.sh
```

При пуше git-тега `v*` (например, `git tag v1.0.0 && git push --tags`) GitHub Actions автоматически собирает статические бинарники для Linux/macOS (`amd64`, `arm64`), считает `SHA256SUMS` и публикует GitHub Release.

## Деплой поддоменов на VPS с Nginx

1. Соберите/скопируйте папку `site/` на сервер в `/var/www/probed`:
   ```sh
   sudo mkdir -p /var/www/probed
   sudo cp site/* /var/www/probed/
   ```
2. Добавьте DNS A/AAAA-записи (или wildcard `*.probed.noyevy.com` и `probed.noyevy.com`) на IP вашего VPS.
3. Установите конфиг [`deploy/nginx.conf`](deploy/nginx.conf) в `/etc/nginx/sites-available/probed.noyevy.com.conf`, подключите сертификат (Let's Encrypt / wildcard) и перезагрузите Nginx:
   ```sh
   sudo ln -s /etc/nginx/sites-available/probed.noyevy.com.conf /etc/nginx/sites-enabled/
   sudo nginx -t && sudo systemctl reload nginx
   ```

При обращении через `curl` / `wget` / `httpie` Nginx отдаёт соответствующий shell-скрипт (`run.sh`, `ip.sh`, `region.sh`, `full.sh`, `long.sh`), а в браузере открывается веб-страница `index.html`.

## Благодарности и лицензия

Основано на идеях и открытом коде [PalMeany/tested-cli](https://github.com/PalMeany/tested-cli), [vernette/ipregion](https://github.com/vernette/ipregion) и [Davoyan/ipregion](https://github.com/Davoyan/ipregion) (`ipregion.xyz`).

Распространяется под лицензией [MIT](LICENSE).
